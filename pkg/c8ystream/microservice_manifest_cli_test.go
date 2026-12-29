package c8ystream_test

import (
	"archive/zip"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/microservices"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const manifestOfZip = `{"name":"my-svc","version":"1.0.0","requiredRoles":["ROLE_A"],"resources":{"cpu":"1","memory":"1G"},"livenessProbe":{"a":1},"settingsCategory":null}`

func writeMicroservice(t *testing.T, manifest string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "my-svc.zip")
	file, err := os.Create(path)
	require.NoError(t, err)
	defer file.Close()
	w := zip.NewWriter(file)
	for _, entry := range [][2]string{{"cumulocity.json", manifest}, {"image.tar", "image"}} {
		content, err := w.Create(entry[0])
		require.NoError(t, err)
		_, err = io.WriteString(content, entry[1])
		require.NoError(t, err)
	}
	require.NoError(t, w.Close())
	return path
}

// serveDeploy has no microservice yet. It returns the manifest of the uploaded
// file and the body of the update of the roles.
func serveDeploy(t *testing.T, c *cli) (manifest, roles *string) {
	t.Helper()
	manifest, roles = new(string), new(string)
	c.serve(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"applications":[]}`)
		case strings.HasSuffix(r.URL.Path, "/binaries"):
			file, _, err := r.FormFile("file")
			if !assert.NoError(t, err) {
				return
			}
			raw, _ := io.ReadAll(file)
			path := filepath.Join(t.TempDir(), "uploaded.zip")
			assert.NoError(t, os.WriteFile(path, raw, 0o600))
			content, err := microservices.ReadManifest(path)
			assert.NoError(t, err)
			*manifest = string(content)
			_, _ = io.WriteString(w, `{"id":"5"}`)
		case r.Method == http.MethodPut:
			raw, _ := io.ReadAll(r.Body)
			*roles = string(raw)
			_, _ = io.WriteString(w, `{"id":"77"}`)
		default:
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":"77","name":"my-svc","self":"https://x/application/applications/77"}`)
		}
	})
	return manifest, roles
}

// The flags and --manifest change the manifest of the uploaded file (CLI#546).
func TestMicroserviceManifestFlags(t *testing.T) {
	c := newCLI(t)
	manifest, _ := serveDeploy(t, c)
	path := writeMicroservice(t, manifestOfZip)
	template := filepath.Join(t.TempDir(), "prod.jsonnet")
	require.NoError(t, os.WriteFile(template, []byte("local size = var('size', '3');\n{resources: {cpu: size}}"), 0o600))

	cases := map[string]struct {
		args []string
		want map[string]string // changed values, "" is a removed one
	}{
		"no flag":                   {nil, nil},
		"limits":                    {[]string{"--cpu", "0.5", "--memory", "2Gi"}, map[string]string{"resources": `{"cpu":"0.5","memory":"2Gi"}`}},
		"one limit keeps the other": {[]string{"--cpu", "500m"}, map[string]string{"resources": `{"cpu":"500m","memory":"1G"}`}},
		"requested":                 {[]string{"--requestedCpu", "100m", "--requestedMemory", "1048576"}, map[string]string{"requestedResources": `{"cpu":"100m","memory":"1048576"}`}},
		"instances":                 {[]string{"--replicas", "2", "--scale", "AUTO", "--isolation", "PER_TENANT"}, map[string]string{"replicas": `2`, "scale": `"AUTO"`, "isolation": `"PER_TENANT"`}},
		"nested objects are merged": {[]string{"--manifest", "{resources: {cpu: '2'}}"}, map[string]string{"resources": `{"cpu":"2","memory":"1G"}`}},
		"jsonnet plus is the same":  {[]string{"--manifest", "{resources+: {cpu: '2'}}"}, map[string]string{"resources": `{"cpu":"2","memory":"1G"}`}},
		"add to a list":             {[]string{"--manifest", "{requiredRoles+: ['ROLE_B']}"}, map[string]string{"requiredRoles": `["ROLE_A","ROLE_B"]`}},
		"replace a list":            {[]string{"--manifest", `{"requiredRoles": ["ROLE_B"]}`}, map[string]string{"requiredRoles": `["ROLE_B"]`}},
		"null removes":              {[]string{"--manifest", "{livenessProbe: null, resources: {memory: null}}"}, map[string]string{"livenessProbe": "", "resources": `{"cpu":"1"}`}},
		"the manifest as variable":  {[]string{"--manifest", "{version: manifest.version + '-large'}"}, map[string]string{"version": `"1.0.0-large"`}},
		"a flag wins":               {[]string{"--manifest", "{resources: {cpu: '2', memory: '3G'}}", "--cpu", "4"}, map[string]string{"resources": `{"cpu":"4","memory":"3G"}`}},
		"a file":                    {[]string{"--manifest", template}, map[string]string{"resources": `{"cpu":"3","memory":"1G"}`}},
		"a file with a variable":    {[]string{"--manifest", template, "--templateVars", "size=7m"}, map[string]string{"resources": `{"cpu":"7m","memory":"1G"}`}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			*manifest = ""
			_, code, message, _ := c.run(t, noPipe, append([]string{"microservices", "create", "--file", path}, tc.args...)...)
			require.Equal(t, cmderrors.ExitOK, code, message)

			var want map[string]any
			require.NoError(t, json.Unmarshal([]byte(manifestOfZip), &want))
			for key, value := range tc.want {
				if value == "" {
					delete(want, key)
					continue
				}
				var v any
				require.NoError(t, json.Unmarshal([]byte(value), &v))
				want[key] = v
			}
			expected, _ := json.Marshal(want)
			assert.JSONEq(t, string(expected), *manifest)
		})
	}
	assert.Equal(t, manifestOfZip, func() string { raw, _ := microservices.ReadManifest(path); return string(raw) }(), "the given file is not changed")
}

// Nothing is sent when the manifest can not be changed.
func TestMicroserviceManifestErrors(t *testing.T) {
	c := newCLI(t)
	serveDeploy(t, c)
	good, broken := writeMicroservice(t, manifestOfZip), writeMicroservice(t, "{ broken")
	plain := filepath.Join(t.TempDir(), "cumulocity.json")
	require.NoError(t, os.WriteFile(plain, []byte(manifestOfZip), 0o600))

	cases := map[string]struct {
		args []string
		want string
	}{
		"small m for memory": {[]string{good, "--memory", "1024m"}, "invalid value for --memory"},
		"empty cpu":          {[]string{good, "--cpu", ""}, "invalid value for --cpu"},
		"cpu with a unit":    {[]string{good, "--requestedCpu", "1Gi"}, "invalid value for --requestedCpu"},
		"replicas":           {[]string{good, "--replicas", "0"}, "invalid value for --replicas"},
		"scale":              {[]string{good, "--scale", "auto"}, "use one of AUTO, NONE"},
		"isolation":          {[]string{good, "--isolation", "TENANT"}, "use one of MULTI_TENANT, PER_TENANT"},
		"empty manifest":     {[]string{good, "--manifest", " "}, "the value is empty"},
		"invalid jsonnet":    {[]string{good, "--manifest", "{ this is not jsonnet"}, "flag: manifest"},
		"not an object":      {[]string{good, "--manifest", "'text'"}, "have to be an object"},
		"broken manifest":    {[]string{broken, "--cpu", "1"}, "invalid microservice manifest"},
		"missing file":       {[]string{"missing.zip", "--cpu", "1"}, "could not read manifest file"},
		"manifest file":      {[]string{plain, "--cpu", "1", "--replicas", "2"}, "--cpu, --replicas can only be used when a zip file is uploaded"},
		"without the upload": {[]string{good, "--skipUpload", "--memory", "1G"}, "--memory can only be used when a zip file is uploaded"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, code, message, requests := c.run(t, noPipe, append([]string{"microservices", "create", "--file"}, tc.args...)...)
			assert.Equal(t, cmderrors.ExitUserError, code)
			assert.Contains(t, message, tc.want)
			assert.Empty(t, requests)
		})
	}
}

func TestMicroserviceManifestWithoutUpload(t *testing.T) {
	c := newCLI(t)
	manifest, roles := serveDeploy(t, c)
	path := writeMicroservice(t, manifestOfZip)
	_, code, message, _ := c.run(t, noPipe, "microservices", "create", "--file", path, "--skipUpload", "--manifest", "{requiredRoles+: ['ROLE_B']}")
	require.Equal(t, cmderrors.ExitOK, code, message)
	assert.JSONEq(t, `{"requiredRoles":["ROLE_A","ROLE_B"]}`, *roles)
	assert.Empty(t, *manifest)
}

func TestMicroserviceManifestDryRunAndUnusedFlags(t *testing.T) {
	c := newCLI(t)
	manifest, _ := serveDeploy(t, c)
	path := writeMicroservice(t, manifestOfZip)

	out, code, message, requests, log := c.runLog(t, "microservices", "create", "--file", path, "--cpu", "0.5", "--dry", "--dryFormat", "json")
	require.Equal(t, cmderrors.ExitOK, code, message)
	assert.Contains(t, log, `"cpu": "0.5"`, "the changed manifest is shown")
	assert.NotContains(t, out, `"cpu"`, "stdout only has the requests")
	for _, request := range requests {
		assert.True(t, strings.HasPrefix(request, "GET "), request)
	}

	_, code, message, _, log = c.runLog(t, "microservices", "create", "--file", path, "--template", "{resources: {cpu: '2'}}")
	require.Equal(t, cmderrors.ExitOK, code, message)
	assert.Contains(t, log, "--template has no effect in this command. Use --manifest")
	assert.JSONEq(t, manifestOfZip, *manifest)
}
