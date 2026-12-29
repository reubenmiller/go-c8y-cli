package c8ystream

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ydata"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/fileguard"

	apiv2 "github.com/reubenmiller/go-c8y/v2/pkg/c8y/api"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/core"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/inventory/managedobjects"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/iterator"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/timestamp"
)

// Resolver exposes the resolved values of one input item so a command can
// fill the typed arguments of its service call. It does not distinguish query
// parameters from body fields from path parameters — the command assigns each
// value to whatever field of the options struct it belongs to, and go-c8y
// decides how to serialise it.
//
// Resolver is used only while Build runs (on the serial input-draining side);
// the values it returns are captured by the returned Call.
type Resolver struct {
	r       *Runner
	ctx     context.Context
	index   int64
	input   []byte // raw current input item (nil when running without a driver)
	primary string // value resolved by the driver flag (InputFlag), if any

	// lastFlag is the flag which was read last. A lookup which fails while
	// Build runs is the lookup of the value of this flag (a command reads the
	// flag, then resolves it), see lookupFlagIsSecondary.
	lastFlag string

	// err is a value which Build read and which cannot be used, so that no
	// request is sent (see invalidDate)
	err error

	// end is set when the item has no value for a flag which refers to it, so
	// that nothing is sent and the input ends (see refForFlag)
	end bool
}

// lookupFlagIsSecondary reports whether the lookup which failed with err was
// the lookup of a flag which does not drive the command (InputFlag), e.g.
// --device of "remoteaccess configurations get", which is driven by --id: the
// last flag read is another flag, and the name which could not be looked up
// is not the value of the flag which drives the command (a command may read
// that value, then other flags, then look it up).
func (in *Resolver) lookupFlagIsSecondary(err error) bool {
	if in.lastFlag == "" || in.lastFlag == in.r.primaryName {
		return false
	}
	if name, ok := lookupName(err); ok && in.primary != "" && name == referenceText(in.primary) {
		return false
	}
	return true
}

// lookupName returns the name of a failed lookup: the name which matched
// nothing, or the reference which could not be resolved (without "name:").
func lookupName(err error) (string, bool) {
	if _, name, ok := core.NameNotFound(err); ok {
		return name, true
	}
	var lookupErr *core.LookupError
	if errors.As(err, &lookupErr) {
		return referenceText(lookupErr.Reference), true
	}
	return "", false
}

// referenceText returns the text of a reference without the scheme of a name, and
// without the "device" the CLI adds to a scheme (see DeviceRef).
func referenceText(ref string) string {
	scheme, rest, _ := strings.Cut(ref, ":")
	switch scheme {
	case schemeName, managedobjects.SchemeDeviceName:
		return rest
	case managedobjects.SchemeDeviceExternalID:
		return schemeExternalID + ":" + rest
	case managedobjects.SchemeDeviceQuery:
		return schemeQuery + ":" + rest
	}
	return ref
}

// Index is the zero-based position of this item in the input stream.
func (in *Resolver) Index() int64 { return in.index }

// Context returns the run context. Build runs serially, so it is the right
// place to make a resolving API call (e.g. a group name -> id lookup) before
// assembling the typed call.
func (in *Resolver) Context() context.Context { return in.ctx }

// ResolveContext is the run context prepared for a reference lookup that a
// command makes itself (name -> id): the SDK's own resolution context, so the
// lookup hits the real API even under --dry and keeps the session's request
// options. Prefer passing the reference to the SDK method, which resolves it.
func (in *Resolver) ResolveContext() context.Context {
	return apiv2.ResolutionContext(in.ctx)
}

// ResolveContextFor is ResolveContext for the lookup of the value of a flag.
// Name the flag so a lookup which fails is reported the way v2.59.0 reported
// it: a flag which does not drive the command (not the InputFlag) has its own
// text and exit code (see LookupTransportError and NoMatchesFlagError).
func (in *Resolver) ResolveContextFor(flag string) context.Context {
	in.lastFlag = flag
	return in.ResolveContext()
}

// Value resolves the value of a flag which the command read before the input,
// e.g. to choose the pagination by --orderBy: a `-`/`-.path` reference gives the
// value of the current input item, and any other value stays as it is.
func (in *Resolver) Value(flag, value string) string {
	if _, ok := iterator.InputReference(value); ok {
		return in.refForFlag(flag, value)
	}
	return value
}

// processingMode returns the value of --processingMode when it refers to the
// input, and "" when it does not. An empty value is an error, because the
// request would be processed in the default mode.
func (in *Resolver) processingMode() string {
	const flag = flags.FlagProcessingModeName
	if in.r.driver == nil || !in.r.flagRefersToInput(flag) {
		return ""
	}
	value, _ := in.r.Cmd.Flags().GetString(flag)
	mode := in.refForFlag(flag, value)
	if mode == "" && !in.end {
		in.err = cmderrors.ErrNoMatchesFound
	}
	return mode
}

// Input returns the raw current input item (the piped line), or nil.
func (in *Resolver) Input() []byte { return in.input }

// String returns a string flag's value, resolving `-`/`-.path` references
// against the current input item so several flags can read one piped object.
// For the driver flag (InputFlag) it returns the value the driver resolved —
// unless another flag claimed the pipe via `-` (pipeOverride), in which case the
// driver's own flag is left at its (unset) command-line value.
func (in *Resolver) String(flag string) string {
	in.lastFlag = flag
	// The driver flag uses the value the driver resolved, except when another
	// flag claimed the pipe (pipeOverride) AND the driver flag was not given
	// explicitly — then the pipe belongs to the other flag and the driver's own
	// flag stays unset (e.g. `applications list --user -` leaves type empty,
	// while `devices children list --id 12345 --childType -.type` keeps id=12345).
	if flag != "" && flag == in.r.primaryName &&
		(!in.r.pipeOverride || in.r.Cmd.Flags().Changed(flag)) {
		return in.primary
	}
	value, _ := in.r.Cmd.Flags().GetString(flag)
	if _, ok := iterator.InputReference(value); ok {
		return in.refForFlag(flag, value)
	}
	return value
}

// Time resolves a flag holding an absolute or relative timestamp (e.g. "-7d")
// to an ISO-8601 string, or "" when the flag is unset. A value which is not a
// timestamp fails the item before a request is sent (see invalidDate). A
// percent-encoded value ("%2B00:00") is decoded first, as it is encoded again
// when it is sent. Relative-time parsing is a CLI concern; go-c8y has no
// equivalent yet.
func (in *Resolver) Time(flag string) string {
	v := in.String(flag)
	if v == "" {
		if in.r.flagRefersToInput(flag) && !in.end {
			in.invalidDate(flag, v)
		}
		return ""
	}
	if decoded, err := url.PathUnescape(v); err == nil {
		v = decoded
	}
	ts, err := timestamp.TryGetTimestamp(v, false, false)
	if err != nil {
		in.invalidDate(flag, v)
		return ""
	}
	return ts
}

// TimeValue resolves a flag holding an absolute or relative timestamp to a
// time.Time (zero when unset). Use it to fill typed time.Time fields of an SDK
// options struct (e.g. events/alarms ListOptions.DateFrom); Time() is for string
// query expressions. A value which is not a timestamp fails the item: without
// this the request would be sent without the filter, so that e.g. a
// deleteCollection would delete more than asked for.
func (in *Resolver) TimeValue(flag string) time.Time {
	s := in.Time(flag)
	if s == "" {
		return time.Time{}
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05.000Z07:00"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	in.invalidDate(flag, s)
	return time.Time{}
}

// invalidDate records the value of a date flag which cannot be parsed
func (in *Resolver) invalidDate(flag, value string) {
	in.err = cmderrors.NewUserError(fmt.Sprintf("invalid date. flag=%s value=%q", flag, value))
}

// ApplyOverrideSlice sets path in body to a multi-valued flag's value for the
// current item, cycling through the supplied values one per piped item — the v1
// StringSlice + override-iterator fan-out (e.g. `--device 11111,22222` piped two
// measurements creates one each, source.id 11111 then 22222; a single value
// repeats for every item). A `-`/`-.path` element resolves against the current
// input item. No-op (body returned unchanged) when the flag was not set, so a
// source.id carried by the piped input still wins.
func (in *Resolver) ApplyOverrideSlice(body []byte, flag, path string) (json.RawMessage, error) {
	if !in.r.Cmd.Flags().Changed(flag) {
		return json.RawMessage(body), nil
	}
	values, _ := flags.GetFlagStringValues(in.r.Cmd, flag)
	nonEmpty := make([]string, 0, len(values))
	for _, v := range values {
		if _, ok := iterator.InputReference(v); ok {
			v = in.refForFlag(flag, v)
		}
		if v != "" {
			nonEmpty = append(nonEmpty, v)
		}
	}
	if len(nonEmpty) == 0 {
		return json.RawMessage(body), nil
	}
	val := nonEmpty[in.index%int64(len(nonEmpty))]
	out, err := sjson.SetBytes(body, path, val)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(out), nil
}

// ApplyOverrideFirst sets path in body to the flag's first non-empty value
// (FirstString) when the flag was set — the v1 FirstMatch behaviour of a
// secondary reference flag that feeds a body property (e.g. operations create
// --agent → agentId: one agent scopes the whole batch, extra values are
// ignored). No-op (body returned unchanged) when the flag is unset or empty,
// so a value carried by --data/--template or the piped input still wins.
func (in *Resolver) ApplyOverrideFirst(body []byte, flag, path string) (json.RawMessage, error) {
	if !in.r.Cmd.Flags().Changed(flag) {
		return json.RawMessage(body), nil
	}
	v := in.FirstString(flag)
	if v == "" {
		return json.RawMessage(body), nil
	}
	out, err := sjson.SetBytes(body, path, v)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(out), nil
}

// Bool returns a bool flag's value.
func (in *Resolver) Bool(flag string) bool {
	v, _ := in.r.Cmd.Flags().GetBool(flag)
	return v
}

// BoolPtr returns a pointer to a bool flag's value. It is never nil: the flag
// has a registered default, so the value is always meaningful and is always
// sent. Use it for query parameters that must carry an explicit false (e.g.
// forceCascade with a default of true) rather than being dropped —
// go-querystring's omitempty omits a nil pointer but keeps a pointer to false,
// which a plain bool cannot express.
func (in *Resolver) BoolPtr(flag string) *bool {
	v, _ := in.r.Cmd.Flags().GetBool(flag)
	return &v
}

// BoolPtrIfChanged returns a pointer to a bool flag's value only when the user
// set the flag, and nil otherwise. Use it for query parameters whose default is
// "off" so an unset flag stays off the request entirely, while an explicit
// value (including false) is sent — matching the v1 behaviour of only emitting
// the parameter when the user supplied it.
func (in *Resolver) BoolPtrIfChanged(flag string) *bool {
	if !in.r.Cmd.Flags().Changed(flag) {
		return nil
	}
	v, _ := in.r.Cmd.Flags().GetBool(flag)
	return &v
}

// FirstString returns the first non-empty value of a flag, resolving
// `-`/`-.path` references against the current input item. For a slice flag
// this is the v1 "FirstMatch" semantics of secondary reference flags: a
// scoping lookup (e.g. `firmware versions get --firmware pkg`) takes exactly
// one reference, and extra values are ignored — matching v1's
// WithReferenceByNameFirstMatch, which resolved values[0]. For a plain string
// flag it behaves like String.
func (in *Resolver) FirstString(flag string) string {
	in.lastFlag = flag
	f := in.r.Cmd.Flags().Lookup(flag)
	if f == nil {
		return ""
	}
	if !strings.Contains(f.Value.Type(), "Slice") {
		return in.String(flag)
	}
	for _, v := range in.StringSlice(flag) {
		if v != "" {
			return v
		}
	}
	return ""
}

// FilterString is String for a value which is compared in an inventory query,
// see [c8ydata.FilterValue].
func (in *Resolver) FilterString(flag string) string {
	return c8ydata.FilterValue(in.String(flag))
}

// StringSlice returns a string-slice flag's value, resolving any `-`/`-.path`
// element against the current input item (e.g. `--user -`).
func (in *Resolver) StringSlice(flag string) []string {
	in.lastFlag = flag
	values, _ := flags.GetFlagStringValues(in.r.Cmd, flag)
	out := make([]string, len(values))
	for i, item := range values {
		if _, ok := iterator.InputReference(item); ok {
			item = in.refForFlag(flag, item)
		}
		out[i] = item
	}
	return out
}

// InputValues returns the values for the item of the flag which drives the
// command (InputFlag). It is one value, as the values are used one after the
// other. When the piped input is for another flag, e.g. "--user a,b --group -",
// it is all values of the flag, so that each item is used for each of them.
func (in *Resolver) InputValues() []string {
	name := in.r.primaryName
	if in.r.pipeOverride && in.r.Cmd.Flags().Changed(name) {
		values := slices.DeleteFunc(in.pipedOrGiven(name), func(v string) bool { return v == "" })
		if len(values) > 0 {
			return objectIDs(values)
		}
	}
	value := in.InputID()
	if isInputReference(value) {
		value = "" // see pipedOrGiven
	}
	return []string{value}
}

// pipedOrGiven is StringSlice without the values which are still a reference
// ("-"): there was no input, e.g. an empty pipe with --allowEmptyPipe. It is then
// not used as a name.
func (in *Resolver) pipedOrGiven(flag string) []string {
	return slices.DeleteFunc(in.StringSlice(flag), isInputReference)
}

func isInputReference(value string) bool {
	_, ok := iterator.InputReference(value)
	return ok
}

// InputID returns the value for the item of the flag which drives the command.
// It is the id when "-" reads an object, e.g. "--user -" the user of a user
// reference: {"user":{"id":"jdoe"}}.
func (in *Resolver) InputID() string {
	return objectIDs([]string{in.String(in.r.primaryName)})[0]
}

// objectIDs replaces each value which is a JSON object with its id.
func objectIDs(values []string) []string {
	for i, value := range values {
		if strings.HasPrefix(value, "{") && gjson.Valid(value) {
			values[i] = gjson.Get(value, "id").String()
		}
	}
	return values
}

// StringList is StringSlice for a flag with plain values, e.g. the roles of a
// service user (and not references, of which each is looked up): a list of the
// input item gives all of its items.
func (in *Resolver) StringList(flag string) []string {
	in.lastFlag = flag
	values, _ := flags.GetFlagStringValues(in.r.Cmd, flag)
	out := make([]string, 0, len(values))
	for _, value := range values {
		if _, ok := iterator.InputReference(value); !ok {
			out = append(out, value)
			continue
		}
		items := flags.InputList(in.refForFlag(flag, value))
		if len(items) == 0 {
			in.err = cmderrors.ErrNoMatchesFound
		}
		out = append(out, items...)
	}
	return out
}

// Query evaluates the Cumulocity query expression configured with
// Runner.Query for the current item. The result is decoded once, because the
// flag formatters pre-encode for the v1 raw-query path while the v2 client
// encodes query parameters itself. Empty when no query was configured.
func (in *Resolver) Query() (string, error) {
	if in.r.query == nil {
		return "", nil
	}
	values, _, err := in.r.query.Execute(false)
	if err != nil {
		return "", err
	}
	q, err := url.QueryUnescape(values.Get("q"))
	if err != nil {
		return values.Get("q"), nil
	}
	return q, nil
}

// Body evaluates the body document configured with Runner.Body for the current
// item (templates see the input via input.value). Nil when no body was
// configured.
func (in *Resolver) Body() (json.RawMessage, error) {
	if in.r.body == nil {
		return nil, nil
	}
	var (
		raw []byte
		err error
	)
	// with piped input, also an empty line sets input.value (to null), so that
	// the value of the line before is not used again
	if in.input != nil || in.r.driver != nil {
		raw, err = in.r.body.MarshalJSONWithInput(in.input)
	} else {
		raw, err = in.r.body.MarshalJSON()
	}
	if err != nil {
		return nil, err
	}
	return json.RawMessage(raw), nil
}

// RawBody returns the body configured with Runner.Body when it is raw text
// (e.g. --data with a non-JSON content type) rather than a JSON document.
func (in *Resolver) RawBody() (string, bool) {
	if in.r.body == nil || !in.r.body.HasRaw() {
		return "", false
	}
	return in.r.body.GetRaw(), true
}

// BodyFile returns the file which is sent as the request body (e.g. a binary upload), or nil
// when the body is not set from a file.
func (in *Resolver) BodyFile() (*os.File, error) {
	if in.r.body == nil || !in.r.body.HasFile() {
		return nil, nil
	}
	return in.r.body.GetFile()
}

// refForFlag resolves the reference (`-`/`-.path`) of a flag against the current
// input item, as v2.60.0 did:
//   - a plain line is the value.
//   - a JSON object gives the first of the properties which exists: the paths of
//     the reference (`-.a,.b`), the name of the flag, then its aliases.
//
// The flag was given, so a missing value never leaves it out: an item without
// the property ends the input, and nothing is sent. A list flag and --tenant
// hold a reference, where the item fails with "no matching items found"
// instead, also when the value is empty. So does an empty filter of an
// inventory query, of a delete or of a collection update.
func (in *Resolver) refForFlag(flag, reference string) string {
	value, ok := in.lookupReference(flag, reference)
	switch {
	case in.r.isListFlag(flag), ok && flag == "tenant":
		if value == "" {
			in.err = cmderrors.ErrNoMatchesFound
		}
	case !ok:
		in.end = true
	case value == "" && (in.r.filtersInventory(flag) || flags.IsStrictFilter(in.r.Cmd, flag)):
		in.err = cmderrors.ErrNoMatchesFound
	}
	return value
}

// filtersInventory reports whether the value of the flag is a part of an
// inventory query (e.g. "(name eq 'x')"). v2.60.0 compared with the empty text
// when the value of the input was empty, which matches nothing. Without the part
// the command would list every object, for example for "| c8y devices delete".
func (r *Runner) filtersInventory(flag string) bool {
	switch flag {
	case "query", "orderBy":
		return false
	}
	return r.Cmd.Flags().Lookup("queryTemplate") != nil || strings.HasPrefix(r.commandKey(), "devices services ")
}

// setPrimary sets the value of the flag which drives the command when the driver
// does not have it: the flag is a reference itself (or one of its values is), or
// the items are read for another flag (then the value of the flag is used, and
// never the item).
//
// For a list flag, an item without the property is the value itself, so the
// lookup fails with an error, as in v2.60.0.
func (in *Resolver) setPrimary() {
	name := in.r.primaryName
	values, err := flags.GetFlagStringValues(in.r.Cmd, name)
	if name == "" || err != nil {
		return
	}
	value := ""
	if len(values) > 0 {
		value = values[in.index%int64(len(values))]
	}
	if _, ok := iterator.InputReference(value); !ok {
		if in.r.otherFlagPiped || anyInputReference(values) {
			in.primary = value
		}
		return
	}
	if _, ok := in.lookupReference(name, value); !ok && in.r.isListFlag(name) {
		in.primary = string(in.input)
		return
	}
	in.primary = in.refForFlag(name, value)
}

// check returns the error of the item: the one of a value which Build could not
// use, or err. The input ends (in.end, io.EOF) when a flag refers to a property
// which the item does not have.
func (in *Resolver) check(err error) error {
	switch {
	case in.end, errors.Is(err, iterator.ErrNoInputValue):
		in.end = true
		return io.EOF
	case in.err != nil:
		return in.err
	}
	return err
}

// lookupReference returns the value of a reference, and false when the input
// item does not have it. Without input the reference is a plain value.
func (in *Resolver) lookupReference(flag, reference string) (string, bool) {
	path, ok := iterator.InputReference(reference)
	if !ok || !in.r.cursor.HasInput() {
		return reference, true
	}
	return iterator.InputValue(in.r.cursor.Raw(), flags.ReferenceProperties(in.r.Cmd, flag, path))
}

// FirstID returns the first comma-separated all-digit part of a reference
// value — the v1 fetcher semantics that let a piped csv line like
// "83001,1.0.0" (id,version) resolve to the id — or the value unchanged when
// no part looks like an id. Use it for reference builders that bypass
// NameOrID (e.g. version/patch refs that take the raw value).
func FirstID(value string) string {
	if !strings.Contains(value, ",") {
		return value
	}
	for _, p := range strings.Split(strings.ReplaceAll(value, ", ", ","), ",") {
		if isDigits(p) {
			return p
		}
	}
	return value
}

// isDigits reports whether s is non-empty and all ASCII digits (an id).
func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// File returns a file-path flag's value after checking it against the denied
// paths (C8Y_DENIED_PATHS / files.deniedPaths). Use it for every flag whose
// value is handed to the SDK as a path to read or upload, so a command cannot
// bypass the file guard by letting go-c8y open the file itself.
func (in *Resolver) File(flag string) (string, error) {
	path := in.String(flag)
	if err := fileguard.Check(path); err != nil {
		return "", err
	}
	// A path of white space is opened here, before anything is sent: the upload
	// takes it for no file (exit code 101 as in v2.60.0).
	if path != "" && strings.TrimSpace(path) == "" {
		file, err := os.Open(path)
		if err != nil {
			return "", cmderrors.NewUserError(err)
		}
		return path, file.Close()
	}
	return path, nil
}

// ReadableFile is [Resolver.File] for a file which is read later by the SDK. A
// file which can not be opened fails with exit code 100, as in v2.60.0, and
// before anything is sent.
func (in *Resolver) ReadableFile(flag string) (string, error) {
	path, err := in.File(flag)
	if err != nil || path == "" {
		return path, err
	}
	file, err := os.Open(path)
	if err != nil {
		return "", cmderrors.CommandError{
			Message:   err.Error(),
			ErrorType: cmderrors.ErrTypeCommand,
			ExitCode:  cmderrors.ExitError,
		}
	}
	return path, file.Close()
}
