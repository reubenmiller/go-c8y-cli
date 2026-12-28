package c8ystream_test

// A flag which is given must be visible in the request which is sent, or
// nothing is sent. A value which is dropped makes a request wider: a delete
// of the events of one device deletes the events of all devices.
//
// The test walks the command tree. Each command gets the values of its
// required parameters (from api/spec/yaml, or from manualCommands), and then
// each of its own flags gets a test value, one at a time.

import (
	"archive/zip"
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"runtime/debug"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/root"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"gopkg.in/yaml.v3"
)

type specParam struct {
	Name     string   `yaml:"name"`
	Type     string   `yaml:"type"`
	Required bool     `yaml:"required"`
	Set      []string `yaml:"validationSet"`
	Skip     bool     `yaml:"skip"`
}

type specEndpoint struct {
	Alias struct {
		Go string `yaml:"go"`
	} `yaml:"alias"`
	Method string      `yaml:"method"`
	Path   []specParam `yaml:"pathParameters"`
	Query  []specParam `yaml:"queryParameters"`
	Body   []specParam `yaml:"body"`
	Header []specParam `yaml:"headerParameters"`
}

func loadSpecs(t *testing.T) map[string]specEndpoint {
	t.Helper()
	files, err := filepath.Glob("../../api/spec/yaml/*.yaml")
	if err != nil || len(files) == 0 {
		t.Fatalf("no specs: %v", err)
	}
	out := map[string]specEndpoint{}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		spec := struct {
			Group struct {
				Name string `yaml:"name"`
			} `yaml:"group"`
			Endpoints []specEndpoint `yaml:"commands"`
		}{}
		if err := yaml.Unmarshal(raw, &spec); err != nil {
			t.Fatalf("%s: %s", file, err)
		}
		group := strings.ReplaceAll(spec.Group.Name, "/", " ")
		for _, e := range spec.Endpoints {
			out[strings.ToLower(group+" "+e.Alias.Go)] = e
		}
	}
	return out
}

// hasParam reports if an endpoint has the parameter, and does not skip it.
func hasParam(e specEndpoint, name string) bool {
	return slices.ContainsFunc(slices.Concat(e.Path, e.Query, e.Body, e.Header), func(p specParam) bool {
		return !p.Skip && strings.EqualFold(p.Name, name)
	})
}

// baseArgs returns the flags of the required parameters of an endpoint.
func baseArgs(e specEndpoint, file string) []string {
	var args []string
	add := func(params []specParam, all bool) {
		for _, p := range params {
			if p.Name == "" || !(all || p.Required) || slices.Contains(args, "--"+p.Name) {
				continue
			}
			value := "11"
			switch {
			case len(p.Set) > 0:
				value = p.Set[0]
			case strings.HasPrefix(p.Type, "bool"):
				args = append(args, "--"+p.Name)
				continue
			case strings.Contains(p.Type, "date"):
				value = "2026-01-01T00:00:00Z"
			case strings.HasPrefix(p.Type, "json"):
				value = "a=1"
			case strings.Contains(strings.ToLower(p.Type), "file") || p.Type == "attachment":
				value = file
			case p.Type == "inventoryChildType":
				value = "addition"
			}
			args = append(args, "--"+p.Name, value)
		}
	}
	add(e.Path, true)
	add(e.Query, false)
	add(e.Body, false)
	add(e.Header, false)
	return args
}

// wire is one request as the values which it carries.
type wire struct {
	method, line string
	atoms        []string
}

type wireRecorder struct {
	mu       sync.Mutex
	requests []wire
}

func (r *wireRecorder) handle(w http.ResponseWriter, req *http.Request) {
	// an idle connection keeps the client of a finished command alive
	w.Header().Set("Connection", "close")
	body, _ := io.ReadAll(req.Body)
	request := wire{method: req.Method, line: req.Method + " " + req.URL.RequestURI() + " " + string(body)}
	request.atoms = append(request.atoms, strings.Split(req.URL.Path, "/")...)
	for name, values := range req.URL.Query() {
		for _, v := range values {
			request.atoms = append(request.atoms, name+"="+v, v)
		}
	}
	// the client writes the processing mode in upper case
	mode := req.Header.Get("X-Cumulocity-Processing-Mode")
	request.atoms = append(request.atoms, mode, strings.ToLower(mode), req.Header.Get("X-Cumulocity-System-Of-Units"))
	contentType, params, _ := mime.ParseMediaType(req.Header.Get("Content-Type"))
	var document any
	switch {
	case strings.HasPrefix(contentType, "multipart/"):
		parts := multipart.NewReader(bytes.NewReader(body), params["boundary"])
		for {
			part, err := parts.NextPart()
			if err != nil {
				break
			}
			data, _ := io.ReadAll(part)
			request.atoms = append(request.atoms, part.FileName(), part.Header.Get("Content-Type"), string(data))
			// the fields of the rows of a CSV file
			request.atoms = append(request.atoms, strings.FieldsFunc(string(data), func(c rune) bool {
				return c == '\t' || c == '\n' || c == '\r' || c == '"'
			})...)
			var object any
			if json.Unmarshal(data, &object) == nil {
				request.atoms = append(request.atoms, leaves(object)...)
			}
		}
	case json.Unmarshal(body, &document) == nil:
		request.atoms = append(request.atoms, leaves(document)...)
	default:
		request.atoms = append(request.atoms, string(body))
	}
	r.mu.Lock()
	r.requests = append(r.requests, request)
	r.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	switch {
	case req.Method == http.MethodDelete:
		w.WriteHeader(http.StatusNoContent)
	case req.Method == http.MethodGet && req.URL.Path == "/inventory/managedObjects":
		_, _ = io.WriteString(w, `{"managedObjects":[]}`)
	case req.Method == http.MethodGet && strings.Contains(req.URL.Path, "/trusted-certificates/") && len(path.Base(req.URL.Path)) == 40:
		// the certificate of an upsert is not trusted yet
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"error":"certificate/Not Found","message":"gone"}`)
	case req.Method == http.MethodGet && strings.HasPrefix(req.URL.Path, "/identity/externalIds/"):
		// the external id of an upsert does not exist yet
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"error":"identity/Not Found","message":"gone"}`)
	case req.Method == http.MethodGet && strings.HasSuffix(req.URL.Path, "/"+missingName):
		// the user or group of an upsert does not exist yet
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"error":"user/Not Found","message":"gone"}`)
	case strings.HasSuffix(req.URL.Path, "/trusted-certificates") && req.URL.Query().Get("certificateAuthority") == "true":
		_, _ = io.WriteString(w, `{"certificates":[{"fingerprint":"11","manifest":{"version":"1.0.0","package":"plugin","exports":[{"name":"a","module":"a"}]},"applicationVersions":[{"version":"1.0.0","tags":["latest"]}],"contextPath":"obj","name":"ca","certificateAuthority":true}]}`)
	case req.URL.Path == "/tenant/currentTenant":
		_, _ = io.WriteString(w, `{"name":"t12345","domainName":"localhost"}`)
	default:
		_, _ = io.WriteString(w, `{"id":"11","name":"obj","type":"x","fingerprint":"11","contextPath":"obj","manifest":{"version":"1.0.0","package":"plugin","exports":[{"name":"a","module":"a"}]},"applicationVersions":[{"version":"1.0.0","tags":["latest"]}],"owner":{"tenant":{"id":"t12345"}}}`)
	}
}

func leaves(v any) (out []string) {
	switch value := v.(type) {
	case map[string]any:
		for key, item := range value {
			out = append(out, key)
			out = append(out, leaves(item)...)
		}
	case []any:
		for _, item := range value {
			out = append(out, leaves(item)...)
		}
	case string:
		out = append(out, value)
	default:
		raw, _ := json.Marshal(value)
		out = append(out, string(raw))
	}
	return out
}

// same reports if two lists of requests have the same values.
func same(a, b []wire) bool {
	values := func(requests []wire) (out []string) {
		for _, r := range requests {
			atoms := slices.Clone(r.atoms)
			sort.Strings(atoms)
			out = append(out, r.method+" "+strings.Join(atoms, "\x00"))
		}
		return out
	}
	return slices.Equal(values(a), values(b))
}

// carries reports if a request has the value of a flag.
func carries(requests []wire, value string) bool {
	for _, r := range requests {
		for _, atom := range r.atoms {
			switch value {
			case " ", ",":
				// as a whole value, or as a part of the query language
				if atom == value || strings.Contains(atom, "'"+value+"'") || strings.Contains(atom, "("+value+")") ||
					strings.HasSuffix(atom, "="+value) || strings.Contains(atom, "$filter="+value+" ") ||
					strings.Contains(atom, "$orderby="+value) || strings.Contains(atom, " and "+value) {
					return true
				}
			case "false":
				if atom == value || strings.HasSuffix(atom, "=false") || strings.Contains(atom, "eq false") {
					return true
				}
			default:
				if strings.Contains(atom, value) {
					return true
				}
			}
		}
	}
	return false
}

type testValue struct {
	arg   string // the argument, e.g. --device= or --cascade=false
	value string // what the request has to carry
	input string // the piped input, or empty
	each  bool   // each request has to carry the value, and not only one
}

func testValues(f *pflag.Flag, file string, reads bool) []testValue {
	name := "--" + f.Name + "="
	switch f.Value.Type() {
	case "bool":
		if f.DefValue == "true" {
			return []testValue{{arg: name + "false", value: "false"}}
		}
		return []testValue{{arg: name + "false", value: "false"}, {arg: name + "true", value: "true"}}
	case "int", "int64", "float32", "float64":
		return []testValue{{arg: name + "4242", value: "4242"}}
	}
	if f.Name == "file" {
		return []testValue{{arg: name + " ", value: " "}, {arg: name + file + ".missing", value: "zzfile"}}
	}
	values := []testValue{{arg: name + " ", value: " "}, {arg: name + "zzval", value: "zzval"}}
	_, list := f.Value.(pflag.SliceValue)
	if list {
		values = append(values, testValue{arg: name + ",", value: ","})
	}
	if reads {
		return values
	}
	// a list with an empty part never sends a request without the value
	if list {
		values = append(values, testValue{arg: name + "zzval,", value: "zzval", each: true}, testValue{arg: name + ",zzval", value: "zzval", each: true})
	}
	if slices.Contains(sharedFlags, f.Name) {
		return values
	}
	// a reference to a property of the piped item, which has it or not
	return append(values,
		testValue{arg: name + "-.zzpath", value: "zzval", input: `{"zzpath":"zzval"}`},
		testValue{arg: name + "-.zzpath", value: "-.zzpath", input: `{"zzother":"zzval"}`})
}

func writes(requests []wire) []wire {
	return slices.DeleteFunc(slices.Clone(requests), func(r wire) bool { return r.method == http.MethodGet })
}

func commands(t *testing.T) []*cobra.Command {
	t.Helper()
	rootCmd, err := root.NewCommand("", "")
	if err != nil {
		t.Fatal(err)
	}
	var out []*cobra.Command
	var walk func(*cobra.Command)
	walk = func(c *cobra.Command) {
		if c.Runnable() && !c.HasSubCommands() {
			out = append(out, c)
		}
		for _, sub := range c.Commands() {
			walk(sub)
		}
	}
	walk(rootCmd.Command)
	return out
}

// writeZip writes a zip file with one file in it.
func writeZip(t *testing.T, path, name, content string) {
	t.Helper()
	out := &bytes.Buffer{}
	archive := zip.NewWriter(out)
	entry, err := archive.Create(name)
	if err == nil {
		_, err = io.WriteString(entry, content)
	}
	if err == nil {
		err = archive.Close()
	}
	if err == nil {
		err = os.WriteFile(path, out.Bytes(), 0o600)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// missingName is the name of a user or group which the fake server does not have.
const missingName = "upsert-missing"

// sharedFlags are the flags which every command reads with the same code.
var sharedFlags = []string{"data", "processingMode", "template", "templateVars"}

// testCertificate returns a self-signed certificate in PEM format.
func testCertificate(t *testing.T) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "test"},
		NotAfter:     time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

// commandWalk runs the commands of the command tree against a server which
// records what they send.
type commandWalk struct {
	c            *cli
	rec          *wireRecorder
	specs        map[string]specEndpoint
	file         string // a file for the flags which upload one
	placeholders *strings.Replacer
	code         cmderrors.ExitCode // of the last command
}

func newCommandWalk(t *testing.T) *commandWalk {
	t.Helper()
	w := &commandWalk{specs: loadSpecs(t), c: newCLI(t), rec: &wireRecorder{}}
	// each run builds the command tree again: without the SmartREST templates,
	// and with fewer garbage collections, as that is where the time goes
	w.c.options = []root.Option{root.DeferTemplateCommands()}
	gcPercent, memoryLimit := debug.SetGCPercent(400), debug.SetMemoryLimit(3<<30) // of a CI runner
	t.Cleanup(func() {
		debug.SetGCPercent(gcPercent)
		debug.SetMemoryLimit(memoryLimit)
	})
	server := httptest.NewServer(http.HandlerFunc(w.rec.handle))
	t.Cleanup(server.Close)
	t.Setenv("C8Y_HOST", server.URL)

	dir := t.TempDir()
	w.file = filepath.Join(dir, "zzfile.txt")
	cert := filepath.Join(dir, "zzcert.pem")
	manifest := filepath.Join(dir, "cumulocity.json")
	for name, content := range map[string][]byte{
		w.file:   []byte("zzfilecontent"),
		cert:     testCertificate(t),
		manifest: []byte(`{"name":"a","key":"a","contextPath":"a","version":"1.0.0","apiVersion":"2","type":"MICROSERVICE"}`),
	} {
		if err := os.WriteFile(name, content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	plugin := filepath.Join(dir, "plugin.zip")
	writeZip(t, plugin, "cumulocity.json", `{"name":"a","key":"a","contextPath":"a","version":"1.0.0","package":"plugin"}`)
	w.placeholders = strings.NewReplacer("{file}", w.file, "{cert}", cert, "{manifest}", manifest, "{plugin}", plugin)
	return w
}

// args returns the arguments of a command with the values of its required
// parameters, and false for a command for which the test has none.
func (w *commandWalk) args(path string) ([]string, bool) {
	base, manual := manualCommands[path]
	if !manual {
		spec, inSpec := w.specs[strings.ToLower(path)]
		if !inSpec {
			return nil, false
		}
		base = baseArgs(spec, w.file)
	}
	args := strings.Fields(path)
	for _, arg := range base {
		args = append(args, w.placeholders.Replace(arg))
	}
	return append(args, "--force"), true
}

// send runs a command, and returns the requests which it sent.
func (w *commandWalk) send(t *testing.T, input string, args []string) []wire {
	t.Helper()
	w.rec.mu.Lock()
	w.rec.requests = nil
	w.rec.mu.Unlock()
	_, w.code, _, _ = w.c.run(t, input, args...)
	w.rec.mu.Lock()
	defer w.rec.mu.Unlock()
	return slices.Clone(w.rec.requests)
}

// withoutFlags returns the arguments without the given flags.
func withoutFlags(args []string, names ...string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		if name, ok := strings.CutPrefix(args[i], "--"); ok && slices.Contains(names, name) {
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "--") {
				i++
			}
			continue
		}
		out = append(out, args[i])
	}
	return out
}

func TestGivenValuesAreSent(t *testing.T) {
	w := newCommandWalk(t)
	specs, file := w.specs, w.file
	send := func(input string, args []string) []wire { return w.send(t, input, args) }

	var noBase, notInSpec, violations []string
	checked := map[string]bool{}
	for _, command := range commands(t) {
		path := strings.TrimPrefix(command.CommandPath(), "c8y ")
		spec, inSpec := specs[strings.ToLower(path)]
		args, ok := w.args(path)
		if !ok || strings.HasPrefix(path, "smartrest encode ") || strings.HasPrefix(path, "smartrest send ") {
			// the SmartREST commands are generated from the templates
			if strings.HasPrefix(path, "smartrest encode ") || strings.HasPrefix(path, "smartrest send ") {
				continue
			}
			if _, ok := noRequest[path]; !ok {
				notInSpec = append(notInSpec, path)
			}
			continue
		}

		// The platform may ignore a filter which it does not document for
		// DELETE, and delete everything: a delete has the flags of the spec only.
		if inSpec && spec.Method == http.MethodDelete {
			command.NonInheritedFlags().VisitAll(func(f *pflag.Flag) {
				if f.Name != "help" && f.Name != "processingMode" && !hasParam(spec, f.Name) && !allowed(path, f.Name, "not in the spec") {
					violations = append(violations, path+" --"+f.Name+"  =>  a delete must only have parameters of api/spec/yaml")
				}
			})
		}

		reads := inSpec && spec.Method == http.MethodGet
		relevant := writes
		if reads {
			// the filters of the list and count commands
			if !strings.HasSuffix(path, " list") && !strings.HasSuffix(path, " count") && !strings.HasSuffix(path, " find") {
				continue
			}
			relevant = func(r []wire) []wire { return r }
		}
		baseRequests := relevant(send(noPipe, args))
		if len(baseRequests) == 0 {
			if _, ok := noRequest[path]; !ok {
				noBase = append(noBase, path)
			}
			continue
		}
		command.NonInheritedFlags().VisitAll(func(f *pflag.Flag) {
			if f.Name == "help" {
				return
			}
			// these are read by shared code: one command is enough
			if slices.Contains(sharedFlags, f.Name) {
				if checked[f.Name] {
					return
				}
				checked[f.Name] = true
			}
			for _, tv := range testValues(f, file, reads) {
				// the flag under test replaces the one of the base
				run := withoutFlags(args, f.Name, flagAliases[f.Name])
				input := noPipe
				if tv.input != "" {
					input = tv.input
				}
				sent := relevant(send(input, append(run, tv.arg)))
				// a read which fails has only sent lookups
				if reads && w.code != cmderrors.ExitOK {
					continue
				}
				// true is often sent as something else (a fragment, a part of a
				// query), so a request which it changes is good too
				changed := tv.value == "true" && !same(sent, baseRequests)
				sentWithout := !carries(sent, tv.value)
				// these two send several requests for one list
				if tv.each && path != "ui plugins create" && path != "microservices serviceusers create" {
					sentWithout = slices.ContainsFunc(sent, func(r wire) bool { return !carries([]wire{r}, tv.value) })
				}
				// a list of ids takes an item without the property as the id, as v2.60.0
				if tv.input != "" && carries(sent, "zzother") {
					sentWithout = false
				}
				if len(sent) > 0 && !changed && sentWithout {
					key := path + " --" + f.Name + " " + strings.TrimPrefix(tv.arg, "--"+f.Name+"=") + " " + tv.input
					if allowed(path, f.Name, tv.value) {
						continue
					}
					line, _, _ := strings.Cut(sent[len(sent)-1].line, "\n")
					violations = append(violations, key+"  =>  "+line[:min(len(line), 160)])
				}
			}
		})
	}
	sort.Strings(noBase)
	if len(notInSpec) > 0 {
		t.Errorf("commands which are not in api/spec/yaml, add them to manualCommands or noRequest:\n%s", strings.Join(notInSpec, "\n"))
	}
	if len(noBase) > 0 {
		t.Errorf("commands without a request for their required flags, add them to manualCommands:\n%s", strings.Join(noBase, "\n"))
	}
	if len(violations) > 0 {
		t.Errorf("%d given values are not in the request:\n%s", len(violations), strings.Join(violations, "\n"))
	}
}
