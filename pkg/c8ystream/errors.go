package c8ystream

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	neturl "net/url"
	"strings"
	"time"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/core"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsondoc"
)

// isResponseError reports whether err is the error response of a request
// (an HTTP error status), not an error which happened before or instead of one.
func isResponseError(err error) bool {
	var apiErr *core.Error
	return errors.As(err, &apiErr) && apiErr.StatusCode() >= 100
}

// toServerError turns a go-c8y v2 HTTP error into a cmderrors.CommandError that
// carries the HTTP status code and the mapped exit code, the way the v1 request
// handler did with NewServerError. Without this, the streaming path surfaced a
// raw core.Error which the final error handler treated as an unexpected error
// (always exit 100, status-code-blind), so --silentStatusCodes never matched
// and the exit code never reflected the actual HTTP status.
//
// Non-HTTP errors (resolution failures, validation, etc.) are returned
// unchanged so the generic handling still applies.
func (r *Runner) toServerError(err error) error {
	if err == nil {
		return nil
	}
	// A request that exceeded --timeout surfaces as a context deadline. Map it to
	// the dedicated timeout exit code (106) and the stable "command timed out"
	// message, matching v1's NewServerError. The sentinel error is used as Err so
	// it serialises to "error":{} rather than leaking the wrapped *url.Error.
	if errors.Is(err, context.DeadlineExceeded) {
		return cmderrors.CommandError{
			Message:   "command timed out",
			ErrorType: cmderrors.ErrTypeCommand,
			ExitCode:  cmderrors.ExitTimeout,
			Err:       context.DeadlineExceeded,
			IO:        r.Factory.IOStreams,
		}
	}
	// A request which got no response while a name was being resolved is a
	// command error, as v2.59.0 reported it (see LookupTransportError). The
	// transport error of the request the command asked for stays below.
	if lookupErr, ok := r.lookupTransportError(err, false); ok {
		return lookupErr
	}
	if refErr, ok := r.namedReferenceError(err); ok {
		return refErr
	}
	if emptyErr, ok := EmptyReferenceError(err); ok {
		return emptyErr
	}
	// A name that the SDK could not resolve to an id is reported as v1 did:
	// "referenceByName: no matching items found" (commandError, exit code 4).
	if _, name, ok := core.NameNotFound(err); ok {
		return UnresolvedNameError(name)
	}
	var apiErr *core.Error
	if !errors.As(err, &apiErr) || apiErr.StatusCode() < 100 {
		// Not an HTTP error. Code 0 is an error without a response (a transport failure),
		// not an HTTP status.
		if transportErr, ok := TransportError(err); ok {
			if r.assert != nil {
				// a failed request of an assert command is a plain command
				// error, as for the other failed requests (see below)
				return cmderrors.CommandError{
					Message:   transportErr.Message,
					ErrorType: cmderrors.ErrTypeCommand,
					ExitCode:  cmderrors.ExitError,
				}
			}
			return transportErr
		}
		return withSDKText(err)
	}
	status := apiErr.StatusCode()

	// The 404 of the endpoint which looks a user group up by name is an
	// unresolved name too
	if name, ok := unresolvedGroupName(apiErr, r.directNameLookup); ok {
		return UnresolvedNameError(name)
	}

	detail := parseServerError(apiErr)

	// A failed request of an assert command (e.g. the lookup of the device)
	// is a plain command error ("METHOD url: status type message") as in v1.
	if r.assert != nil && detail != nil {
		return cmderrors.CommandError{
			Message:   detail.Error(),
			ErrorType: cmderrors.ErrTypeCommand,
			ExitCode:  cmderrors.ExitError,
		}
	}

	var body json.RawMessage
	if apiErr.MessageRaw != "" && json.Valid([]byte(apiErr.MessageRaw)) {
		body = json.RawMessage(apiErr.MessageRaw)
	}
	url := ""
	if apiErr.Response != nil && apiErr.Response.Request != nil {
		url = apiErr.Response.Request.URL.Path
	}

	// A failed request the command marked with UserErrorRequests (e.g. the
	// bootstrap user of microservices serviceusers get) is a user error (exit
	// code 101), whatever the status, as in v1.
	if detail != nil && r.userErrorPath != "" && strings.HasSuffix(url, r.userErrorPath) {
		return cmderrors.NewUserError(detail)
	}

	// The error is shaped like the v1 ErrorResponse: the message is the server's
	// message, the error carries "METHOD url: status type message" and, as JSON
	// (--withError), the {error, message, info} of the response. The raw body is
	// printed below the message unless --withError sends it to stdout.
	var wrapped error = withSDKText(apiErr)
	if detail != nil {
		wrapped = detail
	}
	message := apiErr.Message
	if detail != nil {
		message = detail.Message
	}

	return cmderrors.CommandError{
		Message:         message,
		ErrorType:       cmderrors.ErrTypeServer,
		StatusCode:      status,
		ExitCode:        cmderrors.ExitCodeFromStatusCode(status),
		URL:             url,
		CumulocityError: body,
		Err:             wrapped,
		WithRawMessage:  !r.Config.WithError(),
		IO:              r.Factory.IOStreams,
	}
}

// TransportError is the error of a request which got no response (connection
// refused, TLS verification failure, ...), as v1 reported it: a serverError
// with the raw error of the Go http client and exit code 99. It prints the
// message twice (the message and the error) and the --withError document
// has the structure of the Go error under "error". ok is false for any other
// error (e.g. a cancelled request).
func TransportError(err error) (cmderrors.CommandError, bool) {
	var urlErr *neturl.Error
	if !errors.As(err, &urlErr) || errors.Is(err, context.Canceled) {
		return cmderrors.CommandError{}, false
	}
	return cmderrors.CommandError{
		Message:   urlErr.Error(),
		ErrorType: cmderrors.ErrTypeServer,
		ExitCode:  cmderrors.ExitUnknownError,
		Err:       urlErr,
	}, true
}

// HTTPCommandError is the error of a failed request as v2.59.0 reported it for
// the requests which a command sent without the request handler (e.g. the
// token request of notification2 subscriptions subscribe): a command error
// "METHOD url: status type message" with exit code 100, whatever the status.
// ok is false for an error which is not the error response of a request.
func HTTPCommandError(err error) (cmderrors.CommandError, bool) {
	var apiErr *core.Error
	if !errors.As(err, &apiErr) || apiErr.StatusCode() < 100 {
		return cmderrors.CommandError{}, false
	}
	detail := parseServerError(apiErr)
	if detail == nil {
		return cmderrors.CommandError{}, false
	}
	return cmderrors.CommandError{
		Message:   detail.Error(),
		ErrorType: cmderrors.ErrTypeCommand,
		ExitCode:  cmderrors.ExitError,
	}, true
}

// IsUnresolvedName reports whether err is a lookup by name which found nothing
// (see core.NameNotFound).
func IsUnresolvedName(err error) bool {
	if _, _, ok := core.NameNotFound(err); ok {
		return true
	}
	var apiErr *core.Error
	if !errors.As(err, &apiErr) {
		return false
	}
	_, ok := unresolvedGroupName(apiErr, false)
	return ok
}

// NoMatchesFlagError is the error of the value of a flag, which does not drive
// the command, when it names nothing: "reference by name: no matches found"
// (commandError, exit code 100), as v2.59.0 reported it. A name which matches
// nothing is reported as UnresolvedNameError otherwise.
func NoMatchesFlagError() error {
	return cmderrors.CommandError{
		Message:   "reference by name: no matches found",
		ErrorType: cmderrors.ErrTypeCommand,
		ExitCode:  cmderrors.ExitError,
	}
}

// FlagError is the error of the value of a flag which does not drive the
// command, for a command which v2.60.0 did not have: a name which matches
// nothing is reported with the flag and the name (exit code 4), and not as
// NoMatchesFlagError.
//
// Unless the flag refers to the input, its value is the same for every item, so
// a wrong value is reported once and no more items are read. Any other error
// (e.g. a lookup which got no response) is returned as it is, and only fails
// the item.
func (in *Resolver) FlagError(flag string, err error) error {
	var invalid cmderrors.CommandError
	if resource, name, ok := core.NameNotFound(err); ok {
		err = cmderrors.NewUserErrorWithExitCode(cmderrors.ExitNotFound404,
			fmt.Sprintf("--%s %q: %s not found", flag, name, resource))
	} else if !errors.As(err, &invalid) {
		return err
	}
	if !in.r.flagRefersToInput(flag) {
		in.r.inputDone = true
	}
	return err
}

// lookupTexts are the texts v2.59.0 put in front of the error of a failed
// request when it looked a name up, by the kind of resource (the Resource of
// the core.LookupError). The fetchers of v2.59.0 differed per resource: most
// said "Could not fetch by id", a few had an own text.
var lookupTexts = map[string]string{
	"application":                 "",
	"microservice":                "could not fetch microservices: ",
	"ui plugin":                   "could not fetch ui plugin: ",
	"hosted application":          "could not fetch applications: ",
	"remote access configuration": "could not fetch microservices: ",
}

// defaultLookupText is the text of the other resources (devices, groups,
// software, firmware, users, ...).
const defaultLookupText = "Could not fetch by id: "

// LookupTransportError returns the error v2.59.0 reported when a request got
// no response (connection refused, TLS verification failure, ...) while a name
// was being resolved: a command error "Could not fetch by id: <error>" with
// exit code 101 (the text depends on the resource, see lookupTexts). ok is
// false for any other error, also for a transport error of the request the
// command asked for (that stays a serverError, exit code 99), and for an HTTP
// error of the lookup.
//
// secondary is true when the name was the value of a flag which does not drive
// the command (not the piped flag, e.g. the --device of
// "remoteaccess configurations get"): v2.59.0 put "failed to lookup by name. "
// in front of the text and exited with 100.
func LookupTransportError(err error, secondary bool) (cmderrors.CommandError, bool) {
	var lookupErr *core.LookupError
	if !errors.As(err, &lookupErr) {
		return cmderrors.CommandError{}, false
	}
	transportErr, ok := TransportError(lookupErr.Err)
	if !ok {
		return cmderrors.CommandError{}, false
	}
	text, known := lookupTexts[lookupErr.Resource]
	if !known {
		text = defaultLookupText
	}
	exitCode := cmderrors.ExitUserError
	if secondary {
		text = "failed to lookup by name. " + text
		exitCode = cmderrors.ExitError
	}
	return cmderrors.CommandError{
		Message:   text + transportErr.Message,
		ErrorType: cmderrors.ErrTypeCommand,
		ExitCode:  exitCode,
	}, true
}

// emptyReferenceTexts are the messages the CLI reports for an empty reference,
// by the kind of resource (the Resource of the core.LookupError). The SDK words
// them as "empty <resource> reference"; the CLI keeps the texts it reported
// before. Resources which are not listed keep the message of the SDK.
var emptyReferenceTexts = map[string]string{
	"application":    "empty application reference string",
	"microservice":   "empty microservice reference string",
	"ui plugin":      "empty ui plugin reference string",
	"managed object": "empty source string",
}

// EmptyReferenceError returns the error of an empty reference (e.g. a
// --device "" or " "), with the text the CLI reported before the SDK
// unified it (see emptyReferenceTexts). The error is a core.LookupError with
// no reference; ok is false for any other error.
func EmptyReferenceError(err error) (error, bool) {
	var lookupErr *core.LookupError
	if !errors.As(err, &lookupErr) || lookupErr.Reference != "" {
		return nil, false
	}
	text, ok := emptyReferenceTexts[lookupErr.Resource]
	if !ok {
		return nil, false
	}
	return messageError{msg: text, err: err}, true
}

// messageError replaces the message of an error and keeps its chain.
type messageError struct {
	msg string
	err error
}

func (e messageError) Error() string { return e.msg }

func (e messageError) Unwrap() error { return e.err }

// UnresolvedNameError is the error of a name which matches nothing, as v1
// reported it: "referenceByName: no matching items found. name=<name>"
// (commandError, exit code 4, status code 404).
func UnresolvedNameError(name string) error {
	notFound := cmderrors.NewUserErrorWithExitCode(
		cmderrors.ExitNotFound404,
		cmderrors.NewNoMatchesFoundError(name),
	)
	notFound.StatusCode = http.StatusNotFound
	return notFound
}

// UserErrorRequests makes a failed request whose url path ends with
// pathSuffix a user error (commandError, exit code 101) in the v1 format
// "METHOD url: status type message". v1 did this for a few hand-written
// commands only (e.g. the bootstrap user lookup of microservices serviceusers
// get); the generated command of the same endpoint kept the server error.
func (r *Runner) UserErrorRequests(pathSuffix string) {
	r.userErrorPath = pathSuffix
}

// lookupTransportError is LookupTransportError with the style the command
// asked for (see LookupFailureStyle).
func (r *Runner) lookupTransportError(err error, secondary bool) (cmderrors.CommandError, bool) {
	lookupErr, ok := LookupTransportError(err, secondary)
	if ok && r.lookupStyled {
		lookupErr.Message = r.lookupPrefix + lookupErr.Message
		lookupErr.ExitCode = r.lookupExitCode
	}
	return lookupErr, ok
}

// LookupFailureStyle sets the text and the exit code of the error of a name
// lookup which got no response (see LookupTransportError), for a command which
// v2.59.0 reported differently: the text is put in front of the message.
func (r *Runner) LookupFailureStyle(prefix string, exitCode cmderrors.ExitCode) {
	r.lookupStyled = true
	r.lookupPrefix = prefix
	r.lookupExitCode = exitCode
}

// DirectNameLookup marks a command whose own request is a lookup by name
// (usergroups getByName): its 404 is a server error as in v1, not an
// unresolved name reference.
func (r *Runner) DirectNameLookup() {
	r.directNameLookup = true
}

// NoDefaultPageSize keeps the GET requests of the command free of the default
// page size, which the requests of a command get otherwise (see
// defaultPageSizeHook). The wait and assert commands poll a state; v2.59.0 sent
// their requests without a page size.
func (r *Runner) NoDefaultPageSize() {
	r.noDefaultPageSize = true
}

// WaitRequestError turns the HTTP error that ended a wait command (operations
// wait, inventory wait) into the command error v1 gave: "METHOD url: status
// type message", commandError, exit code 100. Other errors are returned as is.
func WaitRequestError(err error) error {
	if err == nil {
		return err
	}
	var apiErr *core.Error
	if !errors.As(err, &apiErr) || apiErr.StatusCode() < 100 {
		if transportErr, ok := TransportError(err); ok {
			return cmderrors.CommandError{
				Message:   transportErr.Message,
				ErrorType: cmderrors.ErrTypeCommand,
				ExitCode:  cmderrors.ExitError,
			}
		}
		return err
	}
	detail := parseServerError(apiErr)
	if detail == nil {
		return err
	}
	return cmderrors.CommandError{
		Message:   detail.Error(),
		ErrorType: cmderrors.ErrTypeCommand,
		ExitCode:  cmderrors.ExitError,
	}
}

// ServerResponseError is the error of a failed request in the format of the
// v1 client: it prints as "METHOD url: status type message" and marshals to
// the error body of the server ({error, message, info}).
type ServerResponseError struct {
	Method     string `json:"-"`
	URL        string `json:"-"`
	StatusCode int    `json:"-"`
	ErrorType  string `json:"error,omitempty"`
	Message    string `json:"message,omitempty"`
	Info       string `json:"info,omitempty"`

	err error
}

func (e *ServerResponseError) Error() string {
	return fmt.Sprintf("%s %s: %d %s %s", e.Method, e.URL, e.StatusCode, e.ErrorType, e.Message)
}

// Unwrap gives access to the SDK error (status code checks, errors.As).
func (e *ServerResponseError) Unwrap() error { return e.err }

// parseServerError reads the error body of the server. It returns nil when
// the request is not known (no response) so the caller keeps the SDK error.
func parseServerError(apiErr *core.Error) *ServerResponseError {
	if apiErr.Response == nil || apiErr.Response.Request == nil || apiErr.Response.Request.URL == nil {
		return nil
	}
	e := &ServerResponseError{
		Method:     apiErr.Response.Request.Method,
		URL:        sanitizeURL(apiErr.Response.Request.URL),
		StatusCode: apiErr.StatusCode(),
		err:        apiErr,
	}
	var body struct {
		Error    string   `json:"error"`
		Message  string   `json:"message"`
		Messages []string `json:"messages"`
		Info     string   `json:"info"`
	}
	if apiErr.MessageRaw != "" && json.Unmarshal([]byte(apiErr.MessageRaw), &body) == nil {
		e.ErrorType = body.Error
		e.Message = body.Message
		if e.Message == "" {
			e.Message = strings.Join(body.Messages, "; ")
		}
		e.Info = body.Info
		if e.Message != "" || e.ErrorType != "" {
			return e
		}
	}
	// no usable error body (e.g. an HTML page of a proxy): keep the text the SDK derived
	e.ErrorType, e.Info = "", ""
	e.Message = sdkMessageWithInfo(apiErr)
	return e
}

// sanitizeURL is the url of a request without the secrets in its query.
func sanitizeURL(u *neturl.URL) string {
	q := u.Query()
	if q.Get("client_secret") == "" {
		return u.String()
	}
	q.Set("client_secret", "REDACTED")
	clean := *u
	clean.RawQuery = q.Encode()
	return clean.String()
}

// unresolvedGroupName returns the name of a user group lookup which the group
// name endpoint answered with 404 (unless that request is the command itself,
// see DirectNameLookup). A 404 of an id is a normal server error.
func unresolvedGroupName(apiErr *core.Error, directNameLookup bool) (string, bool) {
	if apiErr.StatusCode() != http.StatusNotFound || apiErr.Response == nil {
		return "", false
	}
	if req := apiErr.Response.Request; !directNameLookup && req != nil && req.URL != nil {
		if _, name, ok := strings.Cut(req.URL.Path, "/groupByName/"); ok && name != "" {
			return name, true
		}
	}
	return "", false
}

// errorDocument converts an item error into the JSON document emitted to stdout
// under --withError: the status-aware CommandError (errorType, message,
// statusCode, c8yResponse) marshalled to JSON, so the output template and select
// stages can shape it like any other document. Non-CommandError errors (which
// have no structured body) are not emitted.
//
// When an output template is active it is applied here: success documents are
// templated per job by the producer wrapper, which error documents bypass (the
// collector emits them downstream), so without this the error would reach the
// output unshaped.
func (r *Runner) errorDocument(err error) (jsondoc.JSONDoc, bool) {
	var ce cmderrors.CommandError
	if !errors.As(r.toServerError(err), &ce) {
		return jsondoc.Empty(), false
	}
	raw, marshalErr := json.Marshal(ce)
	if marshalErr != nil {
		return jsondoc.Empty(), false
	}
	if r.tmpl != nil {
		var input any
		if len(r.tmplInput) > 0 {
			input = r.tmplInput
		}
		r.tmplMu.Lock()
		reqData, respData := r.tmplRequest, r.tmplResponse
		r.tmplMu.Unlock()
		out, tmplErr := r.tmpl.Evaluate(raw, input, reqData, respData, r.tmplFlags)
		if tmplErr != nil {
			return jsondoc.Empty(), false
		}
		return jsondoc.New(unwrapTemplateString(out)), true
	}
	return jsondoc.New(raw), true
}

// collapseErrors reduces the collected item errors to the single command result
// error, applying toServerError so the status code/exit code/body are present
// for the downstream silent-status-code and exit-code handling. A batch with
// more than one failure reports only the aggregate ("jobs completed with N
// errors", exit 104) — the individual errors were already logged as they
// occurred (ErrorCollector.Log), matching the v1 worker output shape.
func (r *Runner) collapseErrors(errs []error) error {
	switch len(errs) {
	case 0:
		return nil
	case 1:
		return r.toServerError(errs[0])
	default:
		aggregate := cmderrors.NewErrorWithExitCode(
			cmderrors.ExitCompletedWithErrors,
			nil,
			fmt.Sprintf("jobs completed with %d errors", len(errs)),
		)
		// The assert commands of v1 did not print a summary line: the
		// assertion errors were all reported, and the exit code says the rest.
		aggregate.Processed = r.assert != nil
		return aggregate
	}
}

// SDKErrorText is the text of an SDK error in the format which the CLI printed
// before the error text of the SDK changed ("[404] inventory/notFound : message info").
// The CLI keeps this text so its output does not change. Errors which are not SDK
// errors give err.Error(); an error which wraps an SDK error keeps its own text
// with the text of the SDK error replaced.
//
// The error of a failure without a response had a sentinel code instead of an
// HTTP status ("[002]  : cause", 2 for an error, 1 for a text), and an error
// response whose body was not an error document had the type "NoContent".
func SDKErrorText(err error) string {
	if err == nil {
		return ""
	}
	var apiErr *core.Error
	if !errors.As(err, &apiErr) {
		return err.Error()
	}
	// a file which could not be opened: only the error of the file, as v2.60.0
	var pathErr *fs.PathError
	if apiErr.StatusCode() == 0 && errors.As(apiErr.Err, &pathErr) {
		return pathErr.Error()
	}
	legacy := legacySDKError(apiErr)
	text := fmt.Sprintf("[%03d] %v : %v", legacy.Code, legacy.Type, legacy.Message)
	if inner := apiErr.Error(); inner != "" && err.Error() != inner {
		return strings.Replace(err.Error(), inner, text, 1)
	}
	return text
}

// legacyError is the SDK error as it was before its text and fields changed: the
// sentinel code of an error without a response, the type "NoContent" of a body
// which is not an error document and the info link at the end of the message. It
// has the JSON of the SDK error at that time (--withError).
type legacyError struct {
	Code       int
	Type       string
	Message    string
	MessageRaw string
	ReceivedAt time.Time
	Duration   time.Duration
}

func legacySDKError(apiErr *core.Error) legacyError {
	code, errType := apiErr.StatusCode(), apiErr.Type
	switch {
	case code == 0 && apiErr.Err != nil:
		code = 2
	case code == 0:
		code = 1
	case errType == "" && !isErrorDocument(apiErr.MessageRaw):
		errType = "NoContent"
	}
	return legacyError{
		Code:       code,
		Type:       errType,
		Message:    sdkMessageWithInfo(apiErr),
		MessageRaw: apiErr.MessageRaw,
		ReceivedAt: apiErr.ReceivedAt,
		Duration:   apiErr.Duration,
	}
}

// sdkTextError keeps the CLI text of an SDK error (see SDKErrorText) while the
// error stays reachable with errors.As and errors.Is.
type sdkTextError struct{ err error }

func (e sdkTextError) Error() string { return SDKErrorText(e.err) }
func (e sdkTextError) Unwrap() error { return e.err }

// MarshalJSON keeps the JSON which the SDK error had before (--withError). An
// error which wraps an SDK error has its own JSON.
func (e sdkTextError) MarshalJSON() ([]byte, error) {
	switch apiErr := e.err.(type) {
	case *core.Error:
		return json.Marshal(legacySDKError(apiErr))
	case core.Error:
		return json.Marshal(legacySDKError(&apiErr))
	}
	return json.Marshal(e.err)
}

// withSDKText returns err with the text of SDKErrorText when err is or wraps an
// SDK error. A command error is returned as it is: it has a text of its own.
func withSDKText(err error) error {
	switch err.(type) {
	case nil, cmderrors.CommandError, *cmderrors.CommandError:
		return err
	}
	var apiErr *core.Error
	if !errors.As(err, &apiErr) {
		return err
	}
	return sdkTextError{err: err}
}

// isErrorDocument reports whether the body of an error response is a JSON object
func isErrorDocument(body string) bool {
	var doc map[string]json.RawMessage
	return json.Unmarshal([]byte(body), &doc) == nil && doc != nil
}

// sdkMessageWithInfo is the message of the server followed by its info link
func sdkMessageWithInfo(apiErr *core.Error) string {
	if apiErr.Info == "" {
		return apiErr.Message
	}
	if apiErr.Message == "" {
		return apiErr.Info
	}
	return apiErr.Message + " " + apiErr.Info
}
