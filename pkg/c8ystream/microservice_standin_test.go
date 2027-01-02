package c8ystream_test

// The tests of "microservices build" and "deploy" do not need docker or podman:
// the test binary is linked into a temporary PATH folder under these names,
// records its arguments and writes a prepared image file. A shell script would
// not work on Windows.

import (
	"archive/tar"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	standInLogEnv   = "C8Y_CLI_STANDIN_LOG" // file with one call per line
	standInFailEnv  = "C8Y_CLI_STANDIN_FAIL"
	standInBlockEnv = "C8Y_CLI_STANDIN_BLOCK"
)

func TestMain(m *testing.M) {
	name := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
	if log := os.Getenv(standInLogEnv); log != "" && (name == "docker" || name == "podman") {
		os.Exit(runStandIn(log, name, os.Args[1:]))
	}
	os.Exit(m.Run())
}

func runStandIn(logFile, name string, args []string) int {
	line, _ := json.Marshal(append([]string{name}, args...))
	log, err := os.OpenFile(logFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return 99
	}
	_, _ = log.Write(append(line, '\n'))
	_ = log.Close()
	if len(args) == 0 {
		return 99
	}

	command := args[0]
	if command == "buildx" && len(args) > 1 {
		command += " " + args[1]
	}
	switch command {
	case "--version":
		fmt.Println(name + " version 29.9.0")
	case "info":
		if name == "podman" {
			fmt.Println(`{"host":{"arch":"amd64"}}`)
		} else {
			fmt.Println(`{"Architecture":"x86_64","OSType":"linux","ServerVersion":"29.9.0"}`)
		}
	case "version":
		fmt.Println("29.9.0")
	case "buildx version":
	case "buildx build", "build":
		// on stdout, as a build can print there
		fmt.Println("output of the build")
		if os.Getenv(standInBlockEnv) != "" {
			_ = os.WriteFile(logFile+".blocked", nil, 0o644)
			time.Sleep(time.Minute)
			return 98
		}
		if os.Getenv(standInFailEnv) != "" {
			fmt.Fprintln(os.Stderr, "failed to solve")
			return 1
		}
	case "save":
		i := slices.Index(args, "-o")
		if err := writeImage(args[i+1]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 99
		}
	default:
		fmt.Fprintln(os.Stderr, "unexpected command", args)
		return 99
	}
	return 0
}

// writeImage writes the file of a complete amd64 image
func writeImage(file string) (err error) {
	out, err := os.Create(file)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := out.Close(); err == nil {
			err = closeErr
		}
	}()
	w := tar.NewWriter(out)
	for _, entry := range [][2]string{
		{"blobs/sha256/cfg", `{"os":"linux","architecture":"amd64"}`},
		{"blobs/sha256/l1", "layer one"},
		{"manifest.json", `[{"Config":"blobs/sha256/cfg","Layers":["blobs/sha256/l1"]}]`},
	} {
		if err := w.WriteHeader(&tar.Header{Name: entry[0], Mode: 0o644, Size: int64(len(entry[1])), Typeflag: tar.TypeReg}); err != nil {
			return err
		}
		if _, err := io.WriteString(w, entry[1]); err != nil {
			return err
		}
	}
	return w.Close()
}

// standIns is a PATH with stand-ins of the programs which build images
type standIns struct {
	t   *testing.T
	log string
}

func newStandIns(t *testing.T, names ...string) *standIns {
	t.Helper()
	dir := t.TempDir()
	source, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		target := filepath.Join(dir, name)
		if os.Link(source, target) == nil {
			continue
		}
		raw, err := os.ReadFile(source)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, raw, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	s := &standIns{t: t, log: filepath.Join(t.TempDir(), "calls")}
	t.Setenv("PATH", dir)
	t.Setenv(standInLogEnv, s.log)
	// they would become build arguments
	for _, name := range []string{"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "no_proxy"} {
		t.Setenv(name, "")
	}
	return s
}

// calls returns the calls of the programs and forgets them
func (s *standIns) calls() []string {
	s.t.Helper()
	data, _ := os.ReadFile(s.log)
	_ = os.Remove(s.log)
	var calls []string
	for line := range strings.Lines(string(data)) {
		var call []string
		if err := json.Unmarshal([]byte(line), &call); err != nil {
			s.t.Fatal(err)
		}
		calls = append(calls, strings.Join(call, " "))
	}
	return calls
}
