// Package releaseconfig checks the files which a release is built from. A mistake
// in them only shows up when a tag is pushed, so the unit tests read them.
package releaseconfig

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func readFile(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", name))
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(data), "\r\n", "\n")
}

// atLeast reports if the dotted version is the minimum version or newer
func atLeast(version, minimum string) bool {
	a := strings.Split(version, ".")
	b := strings.Split(minimum, ".")
	for i := range b {
		var x, y int
		if i < len(a) {
			x, _ = strconv.Atoi(a[i])
		}
		y, _ = strconv.Atoi(b[i])
		if x != y {
			return x > y
		}
	}
	return true
}

// With --auto-snapshot a dirty tree turns the release into a snapshot, which
// publishes nothing while the job succeeds
func Test_ReleaseTaskFailsOnADirtyTree(t *testing.T) {
	taskfile := readFile(t, "Taskfile.yml")

	command := regexp.MustCompile(`(?m)^ +- (goreleaser release --clean .*--timeout.*)$`).FindString(taskfile)
	if strings.Contains(taskfile, "--auto-snapshot") {
		t.Error("Taskfile.yml must not use --auto-snapshot")
	}
	// the default timeout of goreleaser is 1h
	if !strings.Contains(command, "--timeout 2h") {
		t.Error("the release task needs --timeout 2h")
	}
}

func Test_CIChecksThatGenerateLeavesACleanTree(t *testing.T) {
	workflow := readFile(t, ".github/workflows/main.yml")

	generate := strings.Index(workflow, "run: task generate\n")
	check := strings.Index(workflow, "git status --porcelain")
	if generate < 0 || check < generate {
		t.Error("main.yml must run 'task generate' and then check 'git status --porcelain'")
	}
}

// An action which is used from a branch can change at any time
func Test_ActionsAreNotUsedFromABranch(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "..", ".github", "workflows", "*.yml"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no workflows found: %v", err)
	}
	branch := regexp.MustCompile(`(?m)uses: *\S+@(main|master)\s*$`)
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range branch.FindAllString(string(data), -1) {
			t.Errorf("%s: %s", filepath.Base(file), strings.TrimSpace(match))
		}
	}
}

// The release is built with the Go version of go.mod
func Test_BuildVersionsHaveNoKnownVulnerabilities(t *testing.T) {
	goMod := readFile(t, "go.mod")

	for name, check := range map[string]struct{ pattern, minimum string }{
		"toolchain":        {`(?m)^toolchain go([0-9.]+)$`, "1.27.5"},
		"golang.org/x/net": {`(?m)^\s+golang\.org/x/net v([0-9.]+)`, "0.64.0"},
	} {
		match := regexp.MustCompile(check.pattern).FindStringSubmatch(goMod)
		if match == nil {
			t.Errorf("go.mod: no version of %s found", name)
		} else if !atLeast(match[1], check.minimum) {
			t.Errorf("go.mod: %s is %s, at least %s is needed", name, match[1], check.minimum)
		}
	}
}

// The Go extension template uses the extension SDK v0.0.1, which has the v1 client,
// until a newer SDK is tagged. The tutorial uses the v2 client, so it has to say how
// to get it
func Test_ExtensionTutorialWorksWithTheTemplateSDK(t *testing.T) {
	if !strings.Contains(readFile(t, "pkg/cmd/extension/manager.go"), `defaultExtSDKVersion = "v0.0.1"`) {
		return
	}
	tutorial := readFile(t, "docs/go-c8y-cli/docs/tutorials/extensions/creating-a-binary-extension.md")
	if !strings.Contains(tutorial, "go get github.com/reubenmiller/go-c8y-cli/pkg/extsdk@") {
		t.Error("the tutorial must say how to get the SDK with the go-c8y v2 client")
	}
}
