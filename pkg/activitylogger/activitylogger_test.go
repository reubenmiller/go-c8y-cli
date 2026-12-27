package activitylogger

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/tidwall/gjson"
)

func newTestLogger(t *testing.T) *ActivityLogger {
	t.Helper()
	l, err := NewActivityLogger(Options{OutputFolder: t.TempDir(), Methods: "GET POST"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.w.(*os.File).Close() })
	return l
}

func entries(t *testing.T, l *ActivityLogger, filter Filter) (lines []string, skipped int) {
	t.Helper()
	skipped, err := l.GetLogEntries(filter, func(line []byte) error {
		lines = append(lines, string(line))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return lines, skipped
}

func response(rawURL string, status int, header http.Header) *http.Response {
	u, err := url.Parse(rawURL)
	if err != nil {
		panic(err)
	}
	return &http.Response{StatusCode: status, Header: header, Request: &http.Request{Method: "GET", URL: u, Header: http.Header{}}}
}

// Every value is escaped: an entry is always one line of valid JSON.
func TestEntriesAreValidJSON(t *testing.T) {
	const value = `$filter=(name eq '{"zzother":"zz\val"}') & <a> $orderby=name`
	l := newTestLogger(t)
	path := "http://localhost:8111/inventory/managedObjects/%22a%22?query=" + url.QueryEscape(value)
	bodies := []string{`{"error":"a",` + "\n" + `"message":"b \"c\""}`, `{"error": broken`, `"text with \"quotes\""`, ""}

	l.LogRequest(response(path, 200, http.Header{"Etag": {`"abc"`}}), gjson.Parse(`{"self":"s"}`), 12)
	for _, body := range bodies {
		l.LogRequest(response(path, 500, nil), gjson.Parse(body), 12)
	}
	l.LogCustom(`user said "no"` + "\n")
	l.LogCommand(nil, nil, "", `a "message"`, "b")

	lines, skipped := entries(t, l, Filter{})
	if want := len(bodies) + 3; skipped != 0 || len(lines) != want {
		t.Fatalf("%d entries, %d skipped; want %d and 0:\n%s", len(lines), skipped, want, strings.Join(lines, "\n"))
	}
	for _, line := range lines[:len(bodies)+1] {
		if got := gjson.Get(line, "query").String(); got != "query="+value {
			t.Errorf("query %q in %s", got, line)
		}
		if got := gjson.Get(line, "path").String(); got != `/inventory/managedObjects/"a"` {
			t.Errorf("path %q", got)
		}
	}
	if strings.Contains(lines[0], `\u0026`) || gjson.Get(lines[0], "etag").String() != `"abc"` || !gjson.Get(lines[0], "cached").Bool() {
		t.Errorf("successful request: %s", lines[0])
	}
	if got := gjson.Get(lines[1], "responseError.message").String(); got != `b "c"` {
		t.Errorf("error of the response %q", got)
	}
	if got := gjson.Get(lines[len(lines)-2], "message").String(); got != `user said "no"`+"\n" {
		t.Errorf("custom message %q", got)
	}
	if got := gjson.Get(lines[len(lines)-1], "message").String(); got != `a "message". b` {
		t.Errorf("command message %q", got)
	}
}

// The names and the order of the properties are the ones of v2.60.0.
func TestRequestEntryProperties(t *testing.T) {
	l := newTestLogger(t)
	l.LogRequest(response("http://localhost/a", 200, http.Header{}), gjson.Result{}, 0)
	l.LogRequest(response("http://localhost/a", 404, http.Header{}), gjson.Result{}, 0)
	lines, _ := entries(t, l, Filter{})
	common := []string{"time", "ctx", "type", "method", "host", "path", "query", "accept", "processingMode", "statusCode", "responseTimeMS", "responseSelf"}
	for i, want := range [][]string{append(slices.Clone(common), "etag", "cached"), append(slices.Clone(common), "responseError")} {
		var got []string
		gjson.Parse(lines[i]).ForEach(func(key, _ gjson.Result) bool {
			got = append(got, key.String())
			return true
		})
		if !slices.Equal(got, want) {
			t.Errorf("properties %v, want %v", got, want)
		}
	}
}

func TestGetLogEntriesSkipsInvalidLines(t *testing.T) {
	l := newTestLogger(t)
	long, _ := json.Marshal(map[string]string{"type": "request", "host": "a", "time": "2026-01-02", "query": strings.Repeat("x", 200_000)})
	lines := []string{
		`{"time":"2026-01-01","type":"request","host":"a"}`,
		`{"time":"2026-01-01","type":"request","host":"a","query":"name eq '{"zzother":"zzval"}'"}`, // written by v2.60.0
		`{"time":"2026-01-01","type":"command","arguments":[]}`,
		string(long),
		``,
		`{"time":"2026-01-03","type":"request","host":"b"}`,
		`{"time":"2026-01-04","type":"request"`,
	}
	if err := os.WriteFile(l.GetPath(), []byte(strings.Join(lines, "\n")), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		filter Filter
		want   []string
	}{
		{Filter{}, []string{lines[0], lines[2], lines[3], lines[5]}},
		{Filter{Type: "request", Host: "a"}, []string{lines[0], lines[3]}},
		{Filter{Type: "command", Host: "b"}, []string{lines[2]}},
		{Filter{Type: "request", DateFrom: "2026-01-02", DateTo: "2026-01-02"}, []string{lines[3]}},
	}
	for _, tc := range cases {
		got, skipped := entries(t, l, tc.filter)
		if skipped != 2 || !slices.Equal(got, tc.want) {
			t.Errorf("%+v: %d skipped, %d entries, want 2 and %d", tc.filter, skipped, len(got), len(tc.want))
		}
	}
}
