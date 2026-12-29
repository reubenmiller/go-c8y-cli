package c8ystream_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/spf13/pflag"
)

// referencesNotRead are the flags which do not read a reference like the value
// itself on purpose. The key is "<command> --<flag>" or "--<flag>" for all
// commands, and the value is the reason.
var referencesNotRead = map[string]string{
	"--data":         "a body is made from the piped object with --template: a reference is an error, as v2.60.0",
	"--template":     "a template reads the piped object as input.value: a reference is an error, as v2.60.0",
	"--templateVars": "a template reads the piped object as input.value: a reference is an error, as v2.60.0",

	"usergroups applications set --application": "each piped application would replace the one before: a reference is an error",

	"--duration": "a setting of the command, and not of an item: a reference is an error",
	"--interval": "a setting of the command, and not of an item: a reference is an error",

	"measurements createBulk --device": "the whole piped object is a part of the measurement, as v2.60.0",
	"measurements createBulk --time":   "the whole piped object is a part of the measurement, as v2.60.0",
	"measurements createBulk --type":   "the whole piped object is a part of the measurement, as v2.60.0",
}

// readCommands are the arguments of the commands which only read, and which
// manualCommands does not have.
var readCommands = map[string][]string{
	"alarms assert count":            {"--device", "11", "--attempts", "1", "--interval", "1ms"},
	"devices assert exists":          {"--device", "11", "--attempts", "1", "--interval", "1ms"},
	"events assert count":            {"--device", "11", "--attempts", "1", "--interval", "1ms"},
	"identity find":                  {"--name", "a", "--type", "b"},
	"inventory assert exists":        {"--id", "11", "--attempts", "1", "--interval", "1ms"},
	"inventory parents get":          {"--id", "11", "--type", "device"},
	"measurements assert count":      {"--device", "11", "--attempts", "1", "--interval", "1ms"},
	"measurements series list":       {"--device", "11"},
	"microservices serviceusers get": {"--id", "11"},
	"operations assert count":        {"--device", "11", "--attempts", "1", "--interval", "1ms"},
	"tenants assert exists":          {"--tenant", "t1", "--attempts", "1", "--interval", "1ms"},
	"ui applications plugins list":   {"--application", "11"},
}

// flagAliases are flags for the same property of the body, of which only one is
// given in the tests.
var flagAliases = map[string]string{"tag": "tags", "tags": "tag", "name": "company", "company": "name"}

// sentValues returns the requests without the times which a command adds itself
// (now, or a date range which ends now), as they are different in each run.
func sentValues(requests []wire) []wire {
	for i := range requests {
		requests[i].atoms = slices.DeleteFunc(slices.Clone(requests[i].atoms), func(atom string) bool {
			_, value, ok := strings.Cut(atom, "=")
			if !ok {
				value = atom
			}
			at, err := time.Parse(time.RFC3339Nano, value)
			return err == nil && time.Since(at) < 30*24*time.Hour
		})
	}
	return requests
}

// A flag which refers to the piped object (`--name -.name` or `--name -`) sends
// the same requests as the flag with the value itself, also when a second flag
// refers to the same object. The test walks over all commands, so that no command
// can read a flag in a way which takes the reference as the value.
func TestInputReferencesAreResolved(t *testing.T) {
	w := newCommandWalk(t)
	violations := []string{}
	check := func(path string, base []string, want []wire, object map[string]string, args ...string) {
		input, err := json.Marshal(object)
		if err != nil {
			t.Fatal(err)
		}
		got := sentValues(w.send(t, string(input), append(slices.Clone(base), args...)))
		if w.code == cmderrors.ExitOK && same(got, want) {
			return
		}
		line := "nothing"
		if len(got) > 0 {
			line = strings.ReplaceAll(got[len(got)-1].line, "\n", " ")
		}
		violations = append(violations, fmt.Sprintf("%s %s with %s  =>  exit code %d, sent %s", path, strings.Join(args, " "), input, w.code, line[:min(len(line), 200)]))
	}

	type given struct{ name, value string }
	tested, shared := 0, map[string]bool{}
	for _, command := range commands(t) {
		path := strings.TrimPrefix(command.CommandPath(), "c8y ")
		args, ok := w.args(path)
		if read, isRead := readCommands[path]; isRead {
			args, ok = append(strings.Fields(path), read...), true
		}
		if !ok {
			continue
		}
		var usable []given
		command.NonInheritedFlags().VisitAll(func(f *pflag.Flag) {
			if f.Name == "help" || !strings.HasPrefix(f.Value.Type(), "string") {
				return
			}
			for _, key := range []string{"--" + f.Name, path + " --" + f.Name} {
				if _, ok := referencesNotRead[key]; ok {
					return
				}
			}
			if slices.Contains(sharedFlags, f.Name) {
				if shared[f.Name] {
					return
				}
				shared[f.Name] = true
			}
			base := withoutFlags(args, f.Name, flagAliases[f.Name])
			unset := sentValues(w.send(t, noPipe, base))
			for _, value := range []string{"zzval", "12", "2026-01-01T00:00:00Z", "a=1", "asset", w.file} {
				want := sentValues(w.send(t, noPipe, append(slices.Clone(base), "--"+f.Name+"="+value)))
				if w.code != cmderrors.ExitOK || len(want) == 0 || same(want, unset) {
					continue // not a value which this flag takes
				}
				tested++
				usable = append(usable, given{f.Name, value})
				if f.Name == "id" && strings.HasSuffix(path, " upsert") {
					// "--id -" is the name of the object, see Resolver.UpsertKey
					return
				}
				check(path, base, want, map[string]string{f.Name: value}, "--"+f.Name+"=-")
				return
			}
		})
		// "-.path", with two flags at once
		single := func(flag given) {
			base := withoutFlags(args, flag.name, flagAliases[flag.name])
			want := sentValues(w.send(t, noPipe, append(slices.Clone(base), "--"+flag.name+"="+flag.value)))
			check(path, base, want, map[string]string{"zzpath": flag.value}, "--"+flag.name+"=-.zzpath")
		}
		for i := 0; i < len(usable); i += 2 {
			if i+1 == len(usable) {
				single(usable[i])
				break
			}
			a, b := usable[i], usable[i+1]
			base := withoutFlags(args, a.name, b.name, flagAliases[a.name], flagAliases[b.name])
			want := sentValues(w.send(t, noPipe, append(slices.Clone(base), "--"+a.name+"="+a.value, "--"+b.name+"="+b.value)))
			if w.code != cmderrors.ExitOK || len(want) == 0 || flagAliases[a.name] == b.name {
				// flags which exclude each other
				single(a)
				single(b)
				continue
			}
			check(path, base, want, map[string]string{"zza": a.value, "zzb": b.value}, "--"+a.name+"=-.zza", "--"+b.name+"=-.zzb")
		}
	}
	if len(violations) > 0 {
		t.Errorf("%d references to the input are not read:\n%s", len(violations), strings.Join(violations, "\n"))
	}
	// the test must not become empty without notice
	t.Logf("%d flags tested", tested)
	if tested < 900 {
		t.Errorf("only %d flags were tested", tested)
	}
}

// What a reference does when the input has no usable value. A filter is never
// left out of a request because of it.
func TestInputReferenceEdgeCases(t *testing.T) {
	const devices = "GET /inventory/managedObjects?q="
	const firmware = "GET /inventory/managedObjects?query="
	const filter = "$filter="
	c := newCLI(t)
	// else the settings of an installed c8y (e.g. from Homebrew) add a page size
	t.Setenv("C8Y_SETTINGS_DEFAULTS_PAGESIZE", "0")
	for name, tc := range map[string]struct {
		stdin string
		args  string
		want  []string // decoded requests
		code  cmderrors.ExitCode
	}{
		"paths":        {`{"name":"foo","type":"bar"}`, "devices list --name -.name --type -.type", []string{devices + filter + "(name eq 'foo') and (type eq 'bar') $orderby=name"}, 0},
		"dashes":       {`{"name":"foo","type":"bar"}`, "devices list --name - --type -", []string{devices + filter + "(name eq 'foo') and (type eq 'bar') $orderby=name"}, 0},
		"nested path":  {`{"c8y_Hardware":{"model":"rpi 4"}}`, "devices list --type -.c8y_Hardware.model", []string{devices + filter + "(type eq 'rpi 4') $orderby=name"}, 0},
		"several rows": {"{\"a\":\"x\"}\n{\"a\":\"y\"}\n", "devices list --name -.a --type -.a", []string{devices + filter + "(name eq 'x') and (type eq 'x') $orderby=name", devices + filter + "(name eq 'y') and (type eq 'y') $orderby=name"}, 0},
		"plain text":   {"x\ny\n", "devices list --name -", []string{devices + filter + "(name eq 'x') $orderby=name", devices + filter + "(name eq 'y') $orderby=name"}, 0},
		"characters":   {`{"a":"a,b*'c"}`, "devices list --name -.a", []string{devices + filter + "(name eq 'a,b*''c') $orderby=name"}, 0},
		"no pipe":      {noPipe, "devices list --name -", []string{devices + filter + "(name eq '-') $orderby=name"}, 0},
		"null":         {`{"a":null}`, "devices list --name -.a", []string{devices + filter + "(name eq 'null') $orderby=name"}, 0},
		"empty":        {`{"a":""}`, "devices list --name -.a", nil, cmderrors.ExitNotFound404},
		// the input ends at an item without the property, as v2.60.0
		"missing":          {"{\"b\":\"x\"}\n{\"a\":\"y\"}\n", "devices list --name -.a", nil, 0},
		"one of two":       {`{"a":"x"}`, "devices list --name -.a --type -.b", nil, 0},
		"missing in order": {`{"a":"x"}`, "devices list --orderBy -.b", nil, 0},

		"order":                      {`{"a":"_id desc"}`, "devices list --orderBy -.a", []string{devices + filter + " $orderby=_id desc"}, 0},
		"query template":             {`{"t":"type eq '%s'","q":"x"}`, "devices list --query -.q --queryTemplate -.t", []string{devices + filter + "type eq 'x' $orderby=name"}, 0},
		"query template of software": {`{"t":"type eq '%s'","q":"x"}`, "software list --query -.q --queryTemplate -.t", []string{firmware + filter + "(type eq 'c8y_Software') and type eq 'x' $orderby=name"}, 0},
		"empty query template":       {`{"t":"","q":"x"}`, "devices list --query -.q --queryTemplate -.t", nil, cmderrors.ExitNotFound404},

		// the input is for another flag than --firmware, which has no value
		"versions of all firmware": {`{"v":"1.0"}`, "firmware versions list --version -.v", []string{firmware + filter + "not(has(c8y_Patch)) and type eq 'c8y_FirmwareBinary' and (c8y_Firmware.version eq '1.0') $orderby=creationTime.date desc&withParents=true"}, 0},
		"no version":               {`{"v":""}`, "firmware versions list --version -.v", nil, cmderrors.ExitNotFound404},

		// a delete and a collection update keep their filter
		"delete":                  {`{"d":"11","t":"x"}`, "events deleteCollection --device -.d --type -.t", []string{"DELETE /event/events?source=11&type=x"}, 0},
		"delete, missing type":    {`{"d":"11"}`, "events deleteCollection --device -.d --type -.t", nil, 0},
		"delete, empty type":      {`{"d":"11","t":""}`, "events deleteCollection --device -.d --type -.t", nil, cmderrors.ExitNotFound404},
		"update, empty severity":  {`{"s":""}`, "alarms updateCollection --device 11 --newStatus CLEARED --severity -.s", nil, cmderrors.ExitNotFound404},
		"processing mode":         {`{"m":""}`, "events delete --id 11 --processingMode -.m", nil, cmderrors.ExitNotFound404},
		"missing processing mode": {`{"n":""}`, "events delete --id 11 --processingMode -.m", nil, 0},
	} {
		t.Run(name, func(t *testing.T) {
			_, code, message, _ := c.run(t, tc.stdin, append(strings.Fields(tc.args), "--force")...)
			var got []string
			for _, uri := range c.uris {
				decoded, err := url.QueryUnescape(uri)
				if err != nil {
					t.Fatal(err)
				}
				got = append(got, decoded)
			}
			if !slices.Equal(got, tc.want) || code != tc.code {
				t.Errorf("sent %q, exit code %d (%s), want %q, exit code %d", got, code, message, tc.want, tc.code)
			}
		})
	}
}

// Flags of the body which are not one text: a list and an object.
func TestInputReferenceOfListsAndObjects(t *testing.T) {
	w := newCommandWalk(t)
	const subscription = "notification2 subscriptions create --name a --context mo --device 11 "
	const serviceUser = "microservices serviceusers create --name a "
	for name, tc := range map[string]struct {
		stdin string
		args  string
		want  string // a part of the first request
		code  cmderrors.ExitCode
	}{
		"text":              {`{"a":"x"}`, subscription + "--fragmentsToCopy -.a", `"fragmentsToCopy":["x"]`, 0},
		"list":              {`{"a":["x","y"]}`, subscription + "--fragmentsToCopy -.a", `"fragmentsToCopy":["x","y"]`, 0},
		"list and a value":  {`{"a":["x","y"]}`, subscription + "--fragmentsToCopy z --fragmentsToCopy -.a", `"fragmentsToCopy":["z","x","y"]`, 0},
		"without a pipe":    {noPipe, subscription + "--fragmentsToCopy -", `"fragmentsToCopy":["-"]`, 0},
		"empty list":        {`{"a":[]}`, subscription + "--fragmentsToCopy -.a", "", cmderrors.ExitNotFound404},
		"missing":           {`{"b":"x"}`, subscription + "--fragmentsToCopy -.a", "", cmderrors.ExitNotFound404},
		"null":              {`{"a":null}`, subscription + "--fragmentsToCopy -.a", "", cmderrors.ExitNotFound404},
		"roles":             {`{"a":["x","y"]}`, serviceUser + "--roles -.a", `"requiredRoles":["x","y"]`, 0},
		"missing roles":     {`{"b":"x"}`, serviceUser + "--roles -.a", "", cmderrors.ExitNotFound404},
		"object":            {`{"a":{"x":{"y":1}}}`, "users update --id a --customProperties -.a", `{"customProperties":{"x":{"y":1}}}`, 0},
		"text of an object": {`{"a":"x=1"}`, "users update --id a --customProperties -.a", `{"customProperties":{"x":1}}`, 0},
		"no object":         {`{"a":"x"}`, "users update --id a --customProperties -.a", "", cmderrors.ExitUserError},
		"missing object":    {`{"b":"x"}`, "users update --id a --customProperties -.a", "", 0},
		// the item is the value itself for a list of references, which no object has
		"missing device":     {`{"t":"x"}`, "events deleteCollection --device -.d --type -.t", "", cmderrors.ExitNotFound404},
		"missing firmware":   {`{"v":"1.0"}`, "firmware versions delete --id 11 --firmware -.x", "", cmderrors.ExitNotFound404},
		"template and input": {`{"a":"x","b":"y"}`, "events create --device 11 --type -.a --text -.b --template {c:input.value.b}", `"c":"y"`, 0},
	} {
		t.Run(name, func(t *testing.T) {
			sent := writes(w.send(t, tc.stdin, append(strings.Fields(tc.args), "--force")))
			if tc.want == "" {
				if len(sent) != 0 || w.code != tc.code {
					t.Errorf("sent %q, exit code %d, want nothing and exit code %d", sent, w.code, tc.code)
				}
				return
			}
			if len(sent) == 0 || !strings.Contains(sent[0].line, tc.want) || w.code != tc.code {
				t.Errorf("sent %q, exit code %d, want %s", sent, w.code, tc.want)
			}
		})
	}
}

// The type only chooses a part of the response.
func TestInputReferenceOfTheParentsType(t *testing.T) {
	c := newCLI(t)
	c.serve(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"1","assetParents":{"references":[{"managedObject":{"id":"2"}}]}}`)
	})
	out, code, message, _ := c.run(t, `{"id":"1","t":"asset"}`, "inventory", "parents", "get", "--type", "-.t", "--id", "-.id")
	if code != cmderrors.ExitOK || !strings.Contains(out, `"2"`) {
		t.Errorf("got %q, exit code %d (%s), want the parent", out, code, message)
	}
}
