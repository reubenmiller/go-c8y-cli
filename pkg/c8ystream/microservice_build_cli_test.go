package c8ystream_test

import (
	"archive/zip"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/microservices"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const manifestOfSource = `{"name":"my-svc","version":"1.0.0","requiredRoles":["ROLE_A"],"resources":{"cpu":"1","memory":"1G"},"c8y_Unknown":{"kept":true}}`

// writeSource writes the folder of a microservice with docker/Dockerfile
func writeSource(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "source")
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "docker"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "cumulocity.json"), []byte(manifestOfSource), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "docker", "Dockerfile"), []byte("FROM scratch\n"), 0o600))
	return dir
}

func readZip(t *testing.T, file string) (manifest string, entries []string) {
	t.Helper()
	reader, err := zip.OpenReader(file)
	require.NoError(t, err)
	defer reader.Close()
	for _, f := range reader.File {
		entries = append(entries, f.Name)
	}
	content, err := microservices.ReadManifest(file)
	require.NoError(t, err)
	return string(content), entries
}

// noSession removes the session of the test CLI
func noSession(t *testing.T) {
	t.Helper()
	for _, name := range []string{"C8Y_HOST", "C8Y_TENANT", "C8Y_USER", "C8Y_PASSWORD", "C8Y_SETTINGS_CI"} {
		t.Setenv(name, "")
		os.Unsetenv(name)
	}
}

// tempIn makes dir the temporary folder, so that a test can see what is left
func tempIn(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	t.Setenv("TMP", dir)
	t.Setenv("TEMP", dir)
	return dir
}

func assertNoTempFiles(t *testing.T, dir string) {
	t.Helper()
	left, err := filepath.Glob(filepath.Join(dir, "c8y-microservice-*"))
	require.NoError(t, err)
	assert.Empty(t, left)
}

func TestMicroserviceBuild(t *testing.T) {
	c := newCLI(t)
	noSession(t)
	docker := newStandIns(t, "docker")
	dir := writeSource(t)

	out, code, message, requests, log := c.runLog(t, "microservices", "build", "--dir", dir, "--output", "json")
	require.Equal(t, cmderrors.ExitOK, code, message+log)
	assert.Empty(t, requests, "nothing is sent")
	assert.Contains(t, log, "output of the build")

	var result map[string]any
	require.NoError(t, json.Unmarshal([]byte(out), &result), "stdout is only the result: %s", out)
	file := filepath.Join(dir, "my-svc.zip")
	info, err := os.Stat(file)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{
		"file": file, "name": "my-svc", "version": "1.0.0", "image": "my-svc:1.0.0",
		"platform": "linux/amd64", "engine": "docker", "builder": "native", "size": float64(info.Size()),
	}, result)
	manifest, entries := readZip(t, file)
	assert.JSONEq(t, manifestOfSource, manifest)
	assert.Equal(t, []string{"cumulocity.json", "image.tar"}, entries)
	calls := docker.calls()
	assert.Contains(t, strings.Join(calls, "\n"), "docker buildx build --load -f "+filepath.Join(dir, "docker", "Dockerfile")+" --platform linux/amd64 -t my-svc:1.0.0 "+filepath.Join(dir, "docker"))

	out, code, message, _ = c.run(t, noPipe, "microservices", "build", "--dir", dir, "--select", "name,version", "--output", "csv")
	require.Equal(t, cmderrors.ExitOK, code, message)
	assert.Equal(t, "my-svc,1.0.0", strings.TrimSpace(out))
}

func TestMicroserviceBuildArguments(t *testing.T) {
	c := newCLI(t)
	noSession(t)
	docker := newStandIns(t, "docker", "podman")
	dir := writeSource(t)
	zipFile := filepath.Join(t.TempDir(), "other.zip")

	_, code, message, _ := c.run(t, noPipe, "microservices", "build", "--dir", dir,
		"--name", "other", "--version", "2.0.0-rc.1", "--zipFile", zipFile, "--image", "reg/other:dev", "--platform", "linux/amd64",
		"--buildArg", "A=1,2", "--buildArg", "B=x y", "--cpu", "0.5", "--replicas", "2", "--manifest", "{requiredRoles+: [var('role')]}", "--templateVars", "role=ROLE_B",
		"--", "--target", "prod", "--no-cache")
	require.Equal(t, cmderrors.ExitOK, code, message)
	assert.Contains(t, strings.Join(docker.calls(), "\n"),
		"--platform linux/amd64 --build-arg A=1,2 --build-arg B=x y --target prod --no-cache -t reg/other:dev "+filepath.Join(dir, "docker"))
	manifest, _ := readZip(t, zipFile)
	assert.JSONEq(t, `{"name":"my-svc","version":"2.0.0-rc.1","requiredRoles":["ROLE_A","ROLE_B"],"resources":{"cpu":"0.5","memory":"1G"},"replicas":2,"c8y_Unknown":{"kept":true}}`, manifest)
	raw, err := os.ReadFile(filepath.Join(dir, "cumulocity.json"))
	require.NoError(t, err)
	assert.Equal(t, manifestOfSource, string(raw), "the files of the project are not changed")

	// the flag wins over the environment variable
	cases := []struct {
		env  string
		args []string
		want string
	}{
		{"", nil, "docker"},
		{"podman", nil, "podman"},
		{"podman", []string{"--engine", "docker"}, "docker"},
		{"docker", []string{"--engine", "podman"}, "podman"},
		{"nerdctl", []string{"--engine", "podman"}, "podman"},
	}
	for _, tc := range cases {
		t.Setenv("C8Y_CONTAINER_ENGINE", tc.env)
		out, code, message, _ := c.run(t, noPipe, append([]string{"microservices", "build", "--dir", dir, "--select", "engine", "--output", "csv"}, tc.args...)...)
		require.Equal(t, cmderrors.ExitOK, code, message)
		assert.Equal(t, tc.want, strings.TrimSpace(out), "env=%s args=%v", tc.env, tc.args)
		for _, call := range docker.calls() {
			assert.True(t, strings.HasPrefix(call, tc.want+" ") || call == "docker --version", call)
		}
	}
}

func TestMicroserviceBuildInputErrors(t *testing.T) {
	c := newCLI(t)
	noSession(t)
	docker := newStandIns(t, "docker")
	dir := writeSource(t)
	empty := t.TempDir()

	cases := map[string]struct {
		args []string
		env  string
		want string
	}{
		"no manifest":      {[]string{"--dir", empty}, "", "cumulocity.json"},
		"no manifest+flag": {[]string{"--dir", empty, "--cpu", "1"}, "", "could not read manifest file"},
		"no Dockerfile":    {[]string{"--dir", dir, "--dockerfile", "missing"}, "", "the Dockerfile was not found"},
		"engine":           {[]string{"--dir", dir, "--engine", "nerdctl"}, "", "invalid value for --engine"},
		"engine env":       {[]string{"--dir", dir}, "nerdctl", "invalid value for C8Y_CONTAINER_ENGINE"},
		"builder":          {[]string{"--dir", dir, "--builder", "kaniko"}, "", "unknown strategy"},
		"platform":         {[]string{"--dir", dir, "--platform", "windows/amd64"}, "", "invalid platform"},
		"build argument":   {[]string{"--dir", dir, "--buildArg", "NOVALUE"}, "", "expected KEY=VALUE"},
		"manifest flag":    {[]string{"--dir", dir, "--memory", "1m"}, "", "invalid value for --memory"},
		"argument":         {[]string{"--dir", dir, "myapp"}, "", "unexpected argument"},
		"argument before":  {[]string{"--dir", dir, "myapp", "--", "--no-cache"}, "", "unexpected argument"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Setenv("C8Y_CONTAINER_ENGINE", tc.env)
			_, code, message, requests := c.run(t, noPipe, append([]string{"microservices", "build"}, tc.args...)...)
			assert.Equal(t, cmderrors.ExitUserError, code, message)
			assert.Contains(t, message, tc.want)
			assert.Empty(t, requests)
			for _, call := range docker.calls() {
				assert.NotContains(t, call, "build ")
			}
		})
	}
}

func TestMicroserviceBuildDryRun(t *testing.T) {
	c := newCLI(t)
	noSession(t)
	docker := newStandIns(t, "docker")
	t.Setenv("HTTP_PROXY", "http://user:secret@proxy:3128")
	t.Setenv("HTTPS_PROXY", "other:hidden@proxy:3128")
	temp := tempIn(t)
	dir := writeSource(t)

	out, code, message, requests, log := c.runLog(t, "microservices", "build", "--dir", dir, "--cpu", "0.5", "--buildArg", "TEXT=a b", "--dry")
	require.Equal(t, cmderrors.ExitOK, code, message+log)
	assert.Empty(t, requests)
	assert.Contains(t, out, "docker buildx build --load")
	assert.Contains(t, out, "docker save --platform linux/amd64")
	assert.Contains(t, out, `'TEXT=a b'`)
	assert.Contains(t, out, "HTTP_PROXY=http://xxxxx@proxy:3128")
	assert.NotContains(t, out, "secret")
	assert.NotContains(t, out, "hidden")
	assert.Contains(t, log, `"cpu": "0.5"`, "the changed manifest is on stderr")
	assert.NotContains(t, out, `"cpu"`)
	for _, call := range docker.calls() {
		assert.NotContains(t, call, "build ")
		assert.NotContains(t, call, "save ")
	}
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, 2, "nothing is written")
	assertNoTempFiles(t, temp)
}

func TestMicroserviceBuildFailure(t *testing.T) {
	c := newCLI(t)
	noSession(t)
	newStandIns(t, "docker")
	temp := tempIn(t)
	dir := writeSource(t)
	file := filepath.Join(dir, "my-svc.zip")
	require.NoError(t, os.WriteFile(file, []byte("the last build"), 0o600))
	t.Setenv(standInFailEnv, "1")

	out, code, message, _ := c.run(t, noPipe, "microservices", "build", "--dir", dir)
	assert.Equal(t, cmderrors.ExitError, code)
	assert.Contains(t, message, "docker buildx failed")
	assert.NotContains(t, out, "Usage:")
	raw, err := os.ReadFile(file)
	require.NoError(t, err)
	assert.Equal(t, "the last build", string(raw))
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, 3)
	assertNoTempFiles(t, temp)
}

func TestMicroserviceBuildInterrupt(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a process can not send itself an interrupt on Windows")
	}
	c := newCLI(t)
	noSession(t)
	docker := newStandIns(t, "docker")
	temp := tempIn(t)
	dir := writeSource(t)
	t.Setenv(standInBlockEnv, "1")

	go func() {
		for range 600 {
			if _, err := os.Stat(docker.log + ".blocked"); err == nil {
				process, err := os.FindProcess(os.Getpid())
				if err == nil {
					_ = process.Signal(os.Interrupt)
				}
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
	}()
	out, code, message, _ := c.run(t, noPipe, "microservices", "build", "--dir", dir)
	assert.Equal(t, cmderrors.ExitInterrupted, code, message)
	assert.Empty(t, out)
	_, err := os.Stat(filepath.Join(dir, "my-svc.zip"))
	assert.ErrorIs(t, err, os.ErrNotExist)
	assertNoTempFiles(t, temp)
}

// deployment is a fake tenant for "microservices deploy"
type deployment struct {
	manifest, created, subscribed string
	entries                       []string
}

func serveTenant(t *testing.T, c *cli, exists bool) *deployment {
	t.Helper()
	d := &deployment{}
	const app = `{"id":"77","name":"%s","type":"MICROSERVICE","self":"https://x/application/applications/77","owner":{"tenant":{"id":"t12345"}}}`
	c.serve(t, func(w http.ResponseWriter, r *http.Request) {
		one := strings.Replace(app, "%s", "my-svc", 1)
		switch {
		case r.URL.Path == "/tenant/currentTenant":
			_, _ = io.WriteString(w, `{"name":"t12345"}`)
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/77"):
			_, _ = io.WriteString(w, one)
		case r.Method == http.MethodGet:
			if exists {
				_, _ = io.WriteString(w, `{"applications":[`+one+`]}`)
				return
			}
			_, _ = io.WriteString(w, `{"applications":[]}`)
		case strings.HasSuffix(r.URL.Path, "/binaries"):
			file, _, err := r.FormFile("file")
			if !assert.NoError(t, err) {
				return
			}
			raw, _ := io.ReadAll(file)
			path := filepath.Join(t.TempDir(), "uploaded.zip")
			assert.NoError(t, os.WriteFile(path, raw, 0o600))
			d.manifest, d.entries = readZip(t, path)
			_, _ = io.WriteString(w, `{"id":"5"}`)
		case strings.HasPrefix(r.URL.Path, "/tenant/tenants/"):
			raw, _ := io.ReadAll(r.Body)
			d.subscribed = string(raw)
			if exists {
				w.WriteHeader(http.StatusConflict)
				_, _ = io.WriteString(w, `{"error":"tenant/Conflict","message":"already subscribed"}`)
				return
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{}`)
		default:
			raw, _ := io.ReadAll(r.Body)
			d.created = string(raw)
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, one)
		}
	})
	return d
}

func TestMicroserviceDeploy(t *testing.T) {
	for name, exists := range map[string]bool{"new": false, "existing": true} {
		t.Run(name, func(t *testing.T) {
			c := newCLI(t)
			newStandIns(t, "docker")
			temp := tempIn(t)
			dir := writeSource(t)
			tenant := serveTenant(t, c, exists)

			out, code, message, requests, log := c.runLog(t, "microservices", "deploy", "--dir", dir, "--cpu", "0.5", "--output", "json")
			require.Equal(t, cmderrors.ExitOK, code, message+log)
			require.NotEmpty(t, requests)
			assert.Equal(t, "GET /tenant/currentTenant", requests[0][:len("GET /tenant/currentTenant")], "the session is checked first")
			assert.Equal(t, !exists, tenant.created != "", "created")
			if !exists {
				assert.Contains(t, tenant.created, `"name":"my-svc"`)
				assert.Contains(t, tenant.created, `"key":"my-svc"`)
			}
			assert.JSONEq(t, strings.Replace(manifestOfSource, `"cpu":"1"`, `"cpu":"0.5"`, 1), tenant.manifest)
			assert.Equal(t, []string{"cumulocity.json", "image.tar"}, tenant.entries)
			assert.Contains(t, tenant.subscribed, "/application/applications/77")
			assert.Contains(t, out, `"id":"77"`)
			entries, err := os.ReadDir(dir)
			require.NoError(t, err)
			assert.Len(t, entries, 2, "the zip file is temporary")
			assertNoTempFiles(t, temp)
		})
	}
}

func TestMicroserviceDeployFlags(t *testing.T) {
	c := newCLI(t)
	newStandIns(t, "docker")
	dir := writeSource(t)
	tenant := serveTenant(t, c, false)
	zipFile := filepath.Join(t.TempDir(), "kept.zip")

	_, code, message, _ := c.run(t, noPipe, "microservices", "deploy", "--dir", dir, "--name", "other", "--key", "the-key", "--contextPath", "path", "--availability", "MARKET", "--skipSubscription", "--zipFile", zipFile)
	require.Equal(t, cmderrors.ExitOK, code, message)
	for _, want := range []string{`"name":"other"`, `"key":"the-key"`, `"contextPath":"path"`, `"availability":"MARKET"`} {
		assert.Contains(t, tenant.created, want)
	}
	assert.Empty(t, tenant.subscribed)
	_, entries := readZip(t, zipFile)
	assert.Equal(t, []string{"cumulocity.json", "image.tar"}, entries)
}

// No build is started when the deployment can not work.
func TestMicroserviceDeployRefused(t *testing.T) {
	c := newCLI(t)
	docker := newStandIns(t, "docker")
	dir := writeSource(t)
	temp := tempIn(t)

	t.Run("production mode", func(t *testing.T) {
		serveTenant(t, c, false)
		t.Setenv("C8Y_SETTINGS_CI", "false")
		// a CI system allows every mode
		for _, name := range []string{"CI", "BUILD_ID", "BUILD_NUMBER", "RUN_ID", "CI_APP_ID", "CI_BUILD_ID", "CI_BUILD_NUMBER", "CI_NAME", "CONTINUOUS_INTEGRATION"} {
			t.Setenv(name, "")
		}
		t.Setenv("C8Y_SETTINGS_SESSION_MODE", "prod")
		_, code, message, requests := c.run(t, noPipe, "microservices", "deploy", "--dir", dir)
		assert.NotEqual(t, cmderrors.ExitOK, code)
		assert.Contains(t, message, "mode")
		assert.Empty(t, requests)
		assert.Empty(t, docker.calls())
	})
	t.Run("invalid session", func(t *testing.T) {
		c.serve(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":"security/Unauthorized","message":"Bad credentials"}`)
		})
		_, code, message, requests := c.run(t, noPipe, "microservices", "deploy", "--dir", dir)
		assert.Equal(t, cmderrors.ExitUnauthorized401, code, message)
		assert.True(t, slices.ContainsFunc(requests, func(r string) bool { return strings.HasPrefix(r, "GET /tenant/currentTenant") }), "%v", requests)
		assert.Empty(t, docker.calls())
	})
	t.Run("zip file name", func(t *testing.T) {
		serveTenant(t, c, false)
		_, code, message, requests := c.run(t, noPipe, "microservices", "deploy", "--dir", dir, "--zipFile", "app.bin")
		assert.Equal(t, cmderrors.ExitUserError, code, message)
		assert.Empty(t, requests)
		assert.Empty(t, docker.calls())
	})
	t.Run("failed build", func(t *testing.T) {
		tenant := serveTenant(t, c, false)
		t.Setenv(standInFailEnv, "1")
		_, code, message, requests := c.run(t, noPipe, "microservices", "deploy", "--dir", dir)
		assert.Equal(t, cmderrors.ExitError, code, message)
		assert.Len(t, requests, 1, "only the session check")
		assert.Empty(t, tenant.created)
		assertNoTempFiles(t, temp)
	})
}

func TestMicroserviceDeployDryRun(t *testing.T) {
	c := newCLI(t)
	docker := newStandIns(t, "docker")
	temp := tempIn(t)
	dir := writeSource(t)
	tenant := serveTenant(t, c, false)

	out, code, message, requests, log := c.runLog(t, "microservices", "deploy", "--dir", dir, "--cpu", "0.5", "--dry", "--dryFormat", "json")
	require.Equal(t, cmderrors.ExitOK, code, message+log)
	assert.Contains(t, log, "docker buildx build --load")
	assert.Contains(t, log, `"cpu": "0.5"`)
	assert.Contains(t, out, "/application/applications/{id}/binaries")
	assert.NotContains(t, out, "buildx")
	for _, request := range requests {
		assert.True(t, strings.HasPrefix(request, "GET /application/"), request)
	}
	assert.Empty(t, tenant.created)
	for _, call := range docker.calls() {
		assert.NotContains(t, call, "build ")
	}
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, 2)
	assertNoTempFiles(t, temp)
}
