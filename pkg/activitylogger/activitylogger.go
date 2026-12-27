package activitylogger

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math/rand"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/fileutilities"
	"github.com/spf13/cobra"
	"github.com/tidwall/gjson"
)

// Options activity log options to control path, filters etc.
type Options struct {
	Methods      string
	Disabled     bool
	OutputFolder string
}

// ActivityLogger write command and request information to file for auditing purposes. Safe to call concurrently
type ActivityLogger struct {
	mu        sync.Mutex
	w         io.Writer
	contextID string
	options   Options
	fullName  string
}

var letterRunes = []rune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ")

// createContextID return new random context id
func createContextID(n int) string {
	b := make([]rune, n)
	for i := range b {
		b[i] = letterRunes[rand.Intn(len(letterRunes))]
	}
	return string(b)
}

// NewActivityLogger creates a new activity logger using given options
func NewActivityLogger(options Options) (*ActivityLogger, error) {
	var f *os.File
	var err error

	if options.OutputFolder != "" {
		if err := fileutilities.CreateDirs(options.OutputFolder); err != nil {
			return nil, err
		}
	}
	logPath := path.Join(options.OutputFolder, "c8y.activitylog."+time.Now().Format("2006-01-02")+".json")
	if !options.Disabled {
		f, err = os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	}

	if err != nil {
		return nil, err
	}
	return &ActivityLogger{
		w:         f,
		options:   options,
		fullName:  logPath,
		contextID: createContextID(8),
	}, nil
}

// GetPath returns the path to the activity log
func (l *ActivityLogger) GetPath() string {
	return l.fullName
}

// commandEntry is a c8y command which was started
type commandEntry struct {
	Time      string   `json:"time"`
	Context   string   `json:"ctx"`
	Type      string   `json:"type"`
	Arguments []string `json:"arguments"`
	Message   string   `json:"message,omitempty"`
}

// customEntry is a message about something else than a command or a request
type customEntry struct {
	Time    string `json:"time"`
	Context string `json:"ctx"`
	Type    string `json:"type"`
	Message string `json:"message"`
}

// requestEntry is a request, and the response to it
type requestEntry struct {
	Time           string `json:"time"`
	Context        string `json:"ctx"`
	Type           string `json:"type"`
	Method         string `json:"method"`
	Host           string `json:"host"`
	Path           string `json:"path"`
	Query          string `json:"query"`
	Accept         string `json:"accept"`
	ProcessingMode string `json:"processingMode"`
	StatusCode     int    `json:"statusCode"`
	ResponseTimeMS int64  `json:"responseTimeMS"`
	ResponseSelf   string `json:"responseSelf"`

	// only of a successful response
	ETag   *string `json:"etag,omitempty"`
	Cached *bool   `json:"cached,omitempty"`

	// only of a failed one: an object, or the text of the response
	ResponseError any `json:"responseError,omitempty"`
}

// write appends an entry to the log as one line of JSON.
func (l *ActivityLogger) write(entry any) {
	line := &bytes.Buffer{}
	enc := json.NewEncoder(line)
	enc.SetEscapeHTML(false) // keep "&" and ">" readable, e.g. in a query
	if err := enc.Encode(entry); err != nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	// one write for the whole line, as other processes write to the same file
	_, _ = l.w.Write(line.Bytes())
}

// LogCommand writes the c8y cli command used to the activity log
func (l *ActivityLogger) LogCommand(cmd *cobra.Command, args []string, cmdStr string, messages ...string) {
	if l.options.Disabled {
		return
	}
	entry := commandEntry{
		Time:      time.Now().Format(time.RFC3339Nano),
		Context:   l.contextID,
		Type:      "command",
		Arguments: os.Args[1:],
	}
	if len(messages) > 0 && messages[0] != "" {
		entry.Message = strings.Join(messages, ". ")
	}
	l.write(entry)
}

// LogCustom writes a custom entry to the activity log
func (l *ActivityLogger) LogCustom(message string) {
	if l.options.Disabled {
		return
	}
	l.write(customEntry{
		Time:    time.Now().Format(time.RFC3339Nano),
		Context: l.contextID,
		Type:    "user",
		Message: message,
	})
}

// LogRequest writes a http response to the activity log
func (l *ActivityLogger) LogRequest(resp *http.Response, body gjson.Result, responseTime int64) {
	if l.options.Disabled {
		return
	}

	if resp == nil {
		return
	}

	if !strings.Contains(l.options.Methods, resp.Request.Method) {
		return
	}

	query, err := url.QueryUnescape(resp.Request.URL.RawQuery)
	if err != nil {
		query = resp.Request.URL.RawQuery
	}

	entry := requestEntry{
		Time:           time.Now().Format(time.RFC3339Nano),
		Context:        l.contextID,
		Type:           "request",
		Method:         resp.Request.Method,
		Host:           resp.Request.URL.Host,
		Path:           resp.Request.URL.Path,
		Query:          query,
		Accept:         resp.Request.Header.Get("Accept"),
		ProcessingMode: resp.Request.Header.Get("X-Cumulocity-Processing-Mode"),
		StatusCode:     resp.StatusCode,
		ResponseTimeMS: responseTime,
		ResponseSelf:   body.Get("self").Str,
	}
	if resp.StatusCode >= 200 && resp.StatusCode <= 299 {
		etag := resp.Header.Get("ETag")
		cached := etag != ""
		entry.ETag, entry.Cached = &etag, &cached
	} else if strings.HasPrefix(body.Raw, "{") && json.Valid([]byte(body.Raw)) {
		entry.ResponseError = json.RawMessage(body.Raw)
	} else {
		entry.ResponseError = body.Raw
	}
	l.write(entry)
}

type Filter struct {
	Host     string `json:"host"`
	Type     string `json:"type"`
	DateFrom string `json:"dateFrom"`
	DateTo   string `json:"dateTo"`
}

// GetLogEntries calls onValue with each entry of the log which matches the
// filter. A line which is not a JSON object (e.g. one which an older version did
// not escape) is skipped, and counted in skipped.
func (l *ActivityLogger) GetLogEntries(filter Filter, onValue func(line []byte) error) (skipped int, err error) {
	file, err := os.Open(l.GetPath())
	if err != nil {
		return 0, err
	}
	defer file.Close()

	// not a bufio.Scanner, which stops at a line of more than 64 KB
	reader := bufio.NewReader(file)
	for {
		line, readErr := reader.ReadBytes('\n')
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			return skipped, readErr
		}
		if line = bytes.TrimSpace(line); len(line) > 0 {
			var entry struct {
				Time string `json:"time"`
				Type string `json:"type"`
				Host string `json:"host"`
			}
			if err := json.Unmarshal(line, &entry); err != nil {
				skipped++
			} else if filter.match(entry.Type, entry.Host, entry.Time) {
				if err := onValue(line); err != nil {
					return skipped, err
				}
			}
		}
		if readErr != nil {
			return skipped, nil
		}
	}
}

// match checks an entry. Only a request has a host.
func (f Filter) match(entryType, host, time string) bool {
	return (f.Type == "" || strings.EqualFold(f.Type, entryType)) &&
		(f.Host == "" || host == "" || f.Host == host) &&
		(f.DateTo == "" || time <= f.DateTo) &&
		(f.DateFrom == "" || time >= f.DateFrom)
}
