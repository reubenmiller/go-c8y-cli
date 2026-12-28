package c8ystream

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	apiv2 "github.com/reubenmiller/go-c8y/v2/pkg/c8y/api"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/core"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsondoc"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/output"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/output/filter"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ybinary"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/config"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/dataview"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/fileguard"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/iterator"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/mapbuilder"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/progressbar"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/stream"
)

// roundTripperFunc adapts a function to http.RoundTripper.
type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

// Call is one service invocation. It is built (with its arguments already
// resolved) on the serial input-draining goroutine and executed later,
// possibly on a worker pool, so it must not read the runner's per-item state.
//
// A Call returns whatever the service method returned: an op.Result, a
// pagination iterator (any op.DocumentSource), or an output.Seq for local
// documents. The Runner turns it into documents in one place (see adapt), so a
// command never chooses how to confirm, page or render its result:
//
//	return func(ctx context.Context) any { return client.Events.Delete(ctx, id) }, nil
type Call func(ctx context.Context) any

// Build maps the resolved values of one input item to the service call that
// uses them. Resolution (the Resolver methods) happens while Build runs — on
// the serial side — and the returned Call captures the resolved values, so a
// command never thinks about query vs body vs path: it just fills the typed
// options/arguments of its service function and returns the call.
type Build func(in *Resolver) (Call, error)

// Runner owns the command-agnostic lifecycle of a v2-based command: the input
// driver and shared cursor, optional query/body builders, context
// construction (dry-run, processing mode), the worker pool, error collection,
// the standard output stages and rendering.
type Runner struct {
	Cmd            *cobra.Command
	Factory        *cmdutil.Factory
	Config         *config.Config
	InputIterators *flags.RequestInputIterators

	client         *apiv2.Client // the client built by Client, for the realtime commands
	realtimeConfig sync.Once     // see configureRealtime

	cursor          *iterator.InputCursor
	driver          iterator.Iterator // pipe or primary-flag iterator; nil = run once
	primaryName     string            // flag the driver resolves (e.g. "id"); "" for a plain pipe
	primaryRequired bool              // an item without a value for the driver flag is an error
	pipeOverride    bool              // another flag claimed the pipe via `-`/`-.path`
	otherFlagPiped  bool              // the driver reads the items for another flag than primaryName
	inputChosen     bool              // the command said how it reads its input (Input, InputFlag, ...)
	query           *flags.QueryTemplate
	body            *mapbuilder.MapBuilder
	runCtx          context.Context          // set in Run; exposed to Build via Resolver.Context
	submission      *submission              // confirmation + delays; nil when neither applies
	progress        *progressbar.ProgressBar // see newProgress; nil when it is not shown
	assert          *assertion               // set by Assert; nil for other commands
	filters         []string                 // filters of the command itself (see Filter)

	userErrorPath     string             // see UserErrorRequests
	lookupStyled      bool               // see LookupFailureStyle
	lookupPrefix      string             // see LookupFailureStyle
	lookupExitCode    cmderrors.ExitCode // see LookupFailureStyle
	directNameLookup  bool               // see DirectNameLookup
	dropPageSize      atomic.Bool        // a list sends no page size, see noPageSize
	noDefaultPageSize bool               // see NoDefaultPageSize
	noConfirm         bool               // see NoConfirm
	noDelay           bool
	noUploadProgress  bool // see NoUploadProgress
	ignoreEmptyList   bool // see IgnoreEmptyList
	getPageSize       int  // page size of the GET requests of a call (0: none), see defaultPageSizeHook

	viewMu          sync.Mutex           // guards viewResp against the response middleware
	viewResp        *viewResponse        // the latest response, which --view auto matches
	viewDefinition  *dataview.Definition // the view applied to the output; its column widths apply to tables
	consoleRenderer *consoleRenderer     // the table/json renderer; nil for csv/tsv
	fixedTable      *FixedTable          // see FixedTable
	defaultColumns  []string             // see DefaultColumns
	index           int64
	repeated        *Resolver   // the item which nextItem returns again, see RunEach
	inputDone       bool        // no more items are read, see Resolver.FlagError
	jobLimitReached atomic.Bool // --maxJobs stopped the command with input left
	noJobLimit      bool        // --maxJobs does not apply, see unlimitedJobs
	fileReceived    atomic.Bool // a response with a body was received (--outputFile)
	bodyWritten     atomic.Bool // the response was written as it is (see writeBody)

	// tmplInput is the current item's raw input, kept pointed at the item being
	// produced so the --outputTemplate evaluation can bind it as input.value.
	// Correct for the serial pipeline (the default); request/response stay empty
	// until a command threads its response metadata.
	tmpl         *mapbuilder.OutputTemplate // parsed --outputTemplate; nil when unset
	tmplFlags    map[string]string
	tmplInput    []byte
	tmplMu       sync.Mutex // guards tmplRequest/tmplResponse against the response middleware
	tmplRequest  map[string]any
	tmplResponse map[string]any
}

// NewRunner resolves the command configuration and pipeline annotations and
// installs the shared input cursor, so any string flag valued `-`/`-.path`
// resolves from the current input item.
func NewRunner(cmd *cobra.Command, f *cmdutil.Factory) (*Runner, error) {
	cfg, err := f.Config()
	if err != nil {
		return nil, err
	}
	f.SetRunningCommand(cmd)
	flags.WithOptions(cmd, flags.WithRuntimePipelineProperty())
	inputIterators, err := cmdutil.NewRequestInputIterators(cmd, cfg)
	if err != nil {
		return nil, err
	}
	if err := checkTenantFlag(cmd); err != nil {
		return nil, err
	}
	r := &Runner{
		Cmd:            cmd,
		Factory:        f,
		Config:         cfg,
		InputIterators: inputIterators,
		cursor:         &iterator.InputCursor{},
	}
	inputIterators.InputCursor = r.cursor
	return r, nil
}

// tenantCommands are the commands which send --tenant in the path of the
// request, and use the current tenant when the flag is not given.
var tenantCommands = []string{
	" devicemanagement certificates ", " devices statistics ", " features tenants ",
	" microservices disable ", " microservices enable ", " tenants ",
	" usergroups ", " userreferences ", " userroles ", " users ",
}

// checkTenantFlag refuses an empty --tenant (e.g. an unset shell variable), so
// a command never changes the current tenant instead of the one which was meant.
func checkTenantFlag(cmd *cobra.Command) error {
	const name = "tenant"
	if !cmd.Flags().Changed(name) {
		return nil
	}
	values, err := flags.GetFlagStringValues(cmd, name)
	if err != nil || slices.ContainsFunc(values, func(v string) bool { return v != "" }) {
		return nil
	}
	path := cmd.CommandPath() + " "
	if slices.ContainsFunc(tenantCommands, func(c string) bool { return strings.HasPrefix(path, "c8y"+c) }) {
		return missingParameter(name)
	}
	return nil
}

// NoUploadProgress shows no progress for the upload of the --file flag: the
// command shows its own.
func (r *Runner) NoUploadProgress() {
	r.noUploadProgress = true
}

// NoConfirm is for the create commands which sent their requests without
// asking in v2.60.0, also with --confirm (e.g. software versions create).
// Scripts run them in dev and qual mode without --force.
func (r *Runner) NoConfirm() {
	r.noConfirm = true
}

// NoDelay is for a command which gives --delay a meaning of its own, so the
// results are not delayed too.
func (r *Runner) NoDelay() {
	r.noDelay = true
}

// Input reads piped stdin one item per line (the default driver). With no
// pipe the command runs once. An empty pipe returns
// iterator.ErrEmptyPipeInput (the command then sends nothing and exits 0),
// unless --allowEmptyPipe is set, which treats it like no pipe. Other flags can
// reference the current item via `-`/`-.path`.
func (r *Runner) Input() error {
	r.inputChosen = true
	// This driver owns stdin, so neutralise the legacy single-flag pipe
	// binding (e.g. WithExtendedPipelineSupport's target) to avoid a second
	// competing reader. PipeOptions stays non-nil — several getters dereference
	// it under only an inputIterators nil-check — but with no name nothing
	// binds to it.
	pipeName := ""
	if r.InputIterators.PipeOptions != nil {
		pipeName = r.InputIterators.PipeOptions.Name
		r.InputIterators.PipeOptions.Name = ""
		r.InputIterators.PipeOptions.Disabled = true
	}
	var driver iterator.Iterator
	err := iterator.ErrNoPipeInput
	if !r.stdinDisabled() {
		driver, err = iterator.NewJSONPipeIterator(r.Cmd.InOrStdin(), &iterator.PipeOptions{Mode: stream.ModeAuto})
	}
	switch {
	case err == nil:
		r.driver = driver
	case errors.Is(err, iterator.ErrNoPipeInput),
		errors.Is(err, iterator.ErrEmptyPipeInput) && r.Config != nil && r.Config.AllowEmptyPipe():
		// No pipe, so stdin cannot be double-read: restore the per-flag pipe
		// binding (Disabled stays true, so getters matching PipeOptions.Name
		// read the flag's own values — including a file reference, one item
		// per line — instead of stdin, matching v1). The flag's values then
		// drive iteration when they are multi-valued or a file; otherwise the
		// command runs once.
		if r.InputIterators.PipeOptions != nil {
			r.InputIterators.PipeOptions.Name = pipeName
		}
		r.installFlagValuesDriver()
	default:
		return err
	}
	return nil
}

// installFlagValuesDriver makes the pipe-annotated flag's own values the input
// driver when there is no pipe and the flag holds more than one literal value
// (a slice) or a file reference (one item per line). This restores v1's flag
// fan-out for generic-pipe (Runner.Input) commands: the per-flag driver
// (InputFlag) already iterates flag values via NewFlagWithPipeIterator, but
// Input-driven commands would otherwise run once and silently use only the
// first value. Single literal values keep the plain run-once path so behaviour
// (and template input.value visibility) is unchanged; the body picks the
// per-item value up via the restored per-flag pipe binding (getters) or
// Resolver.ApplyOverrideSlice, which cycles the flag values by item index.
func (r *Runner) installFlagValuesDriver() {
	opts, err := flags.GetPipeOptionsFromAnnotation(r.Cmd)
	if err != nil || opts == nil || opts.Name == "" {
		return
	}
	f := r.Cmd.Flags().Lookup(opts.Name)
	if f == nil || !r.Cmd.Flags().Changed(opts.Name) {
		return
	}
	values, err := flags.GetFlagStringValues(r.Cmd, opts.Name)
	if err != nil {
		return
	}
	literals := make([]string, 0, len(values))
	for _, v := range values {
		if _, isRef := iterator.InputReference(v); v == "" || isRef {
			continue
		}
		literals = append(literals, v)
	}
	if len(literals) == 1 && isInputFile(literals[0]) {
		if iter, err := iterator.NewFileContentsIterator(literals[0]); err == nil {
			r.driver = iter
		}
		return
	}
	if len(literals) > 1 && strings.Contains(f.Value.Type(), "Slice") {
		r.driver = iterator.NewSliceIterator(literals)
	}
}

// isInputFile reports whether the value references an existing file (a path,
// not a bare name), mirroring the flags package's input-file detection.
func isInputFile(p string) bool {
	if !strings.ContainsAny(p, `/\`) {
		return false
	}
	fp, err := os.Stat(p)
	return err == nil && !fp.IsDir()
}

// InputFlagOption is the rule which InputFlag uses when the flag has a value
// and input is piped. The commands of v2.60.0 did not all have the same rule.
type InputFlagOption int

const (
	// PipeFirst uses the piped item, and ignores the value of the flag. It is
	// the rule of a flag with one plain value (e.g. tenantoptions --key).
	// Without it the pipe sets the number of items, and the flag the value.
	PipeFirst InputFlagOption = iota + 1
	// FlagFirst uses the value of the flag once, and does not read the pipe. It
	// is the rule of a flag with a tenant. The value is required: the command
	// never falls back to the current tenant.
	FlagFirst
	// FlagOnly never reads the pipe, so the command also runs with an empty
	// pipe, a pipe which stays open, or in a "while read" loop.
	FlagOnly
	// ValueOnly ends the input at an object without the property of the flag,
	// so nothing is created with the object itself as the value.
	ValueOnly
)

// InputFlag makes a flag the iterating driver: piped items feed it (extracting
// the flag's pipeline property/aliases from JSON), or its own slice/file values
// drive iteration when there is no pipe (e.g. `--id 1,2,3`). The value is read
// raw — no name resolution; pass it to a service method (or NameOrID) and let
// go-c8y resolve. Read it back in Build with in.String(name).
//
// An option changes what happens when the flag has a value and input is piped.
// A flag with a reference to the pipe (`-`/`-.path`) always reads it.
func (r *Runner) InputFlag(name string, opts ...InputFlagOption) error {
	r.inputChosen = true
	pipeOpts, err := flags.GetPipeOptionsFromAnnotation(r.Cmd)
	if err != nil {
		return err
	}
	if pipeOpts == nil || pipeOpts.Name == "" {
		// No pipeline annotation: the flag itself drives the loop and piped
		// items are read by the flag's own name.
		pipeOpts = &flags.PipelineOptions{Name: name, Property: name}
	}
	if pipeOpts.Name != name && r.flagRefersToInput(pipeOpts.Name) {
		// The items are read for another flag, e.g. --newName - (see nextItem)
		r.otherFlagPiped = true
		if r.InputIterators.PipeOptions != nil {
			// The getters of that flag read the current item, and not the pipe a
			// second time.
			r.InputIterators.PipeOptions.Name = ""
			r.InputIterators.PipeOptions.Disabled = true
		}
	}
	pipeOpts.Disabled = pipeOpts.Disabled || r.stdinDisabled()
	flagFirst := slices.Contains(opts, FlagFirst) && r.Cmd.Flags().Changed(name)
	if flagFirst && !r.hasFlagValue(name) {
		return r.deferMissingParameter(name, missingParameter(name))
	}
	if flagFirst || slices.Contains(opts, FlagOnly) {
		pipeOpts.Disabled = pipeOpts.Disabled || !r.hasPipeReference()
	}
	pipeOpts.EmptyPipe = r.Config != nil && r.Config.AllowEmptyPipe()
	iter, err := flags.NewFlagWithPipeIterator(r.Cmd, pipeOpts, true)
	if err != nil {
		if name == "device" && errors.Is(err, fileguard.ErrDenied) && r.assert == nil && !devicePathCommand(r.Cmd) {
			// A denied file of the source device filter is a user error (exit
			// code 101), unlike a denied file of a path argument (--id) or of an
			// assert command, as in v1.
			return cmderrors.NewUserError(err)
		}
		return r.deferMissingParameter(name, err)
	}
	if iter != nil && !slices.Contains(opts, PipeFirst) && !slices.Contains(opts, FlagFirst) {
		// Mirror v1 (flags.WithStringSliceValues): an explicit --<name> value
		// fills in whenever a piped item yields no value for the bound property,
		// so e.g. `... | c8y devices update --id 0` still targets id 0 when the
		// piped object carries no id/deviceId/source.id. The bound pipe keeps
		// driving the loop length; the override only supplies the value, so an id
		// present in the item still wins.
		if values, verr := flags.GetFlagStringValues(r.Cmd, name); verr == nil && r.Cmd.Flags().Changed(name) && len(values) > 0 && iter.IsBound() && !anyInputReference(values) {
			iter = iterator.NewOverrideIterator(iter, iterator.NewInfiniteSliceIterator(values))
		} else if iter.IsBound() && !slices.Contains(opts, ValueOnly) {
			// An object without the property does not end the input: as in
			// v2.60.0 the object itself is the value, which then fails with an
			// error, and the items after it are used.
			iter = iterator.NewOverrideIterator(iter, nil)
		}
	}
	if iter != nil {
		r.driver = iter
	}
	r.primaryName = name
	r.detectPipeOverride()
	if slices.Contains(opts, FlagFirst) {
		if iter == nil {
			return r.deferMissingParameter(name, missingParameter(name))
		}
		r.primaryRequired = true
	}
	return nil
}

// missingParameter is the error of a flag of the path which has no value.
func missingParameter(name string) error {
	return fmt.Errorf("missing required parameters. [%s]", name)
}

// devicePathCommands are the commands whose --device is a path argument rather
// than a filter or body property; v1 reported a denied file there as an
// unexpected error (exit code 100).
var devicePathCommands = []string{" devices services ", " identity ", " remoteaccess "}

func devicePathCommand(cmd *cobra.Command) bool {
	path := cmd.CommandPath() + " "
	for _, c := range devicePathCommands {
		if strings.Contains(path, c) {
			return true
		}
	}
	return false
}

// unlimitedJobs reports whether the command waits for each item in turn:
// v2.60.0 did not apply --maxJobs to these commands.
func unlimitedJobs(cmd *cobra.Command) bool {
	path := cmd.CommandPath() + " "
	return strings.HasSuffix(path, " inventory wait ") || strings.HasSuffix(path, " operations wait ")
}

// stdinDisabled reports whether reading piped input from stdin is turned off
// (--nullInput / settings.defaults.nullInput), e.g. because stdin carries a
// proxied stream. The flags' own values still drive the command.
func (r *Runner) stdinDisabled() bool {
	return r.Config != nil && r.Config.DisableStdin()
}

// hasFlagValue reports whether the flag has a value which is not empty.
func (r *Runner) hasFlagValue(name string) bool {
	values, err := flags.GetFlagStringValues(r.Cmd, name)
	return err == nil && slices.ContainsFunc(values, func(v string) bool { return v != "" })
}

// hasPipeReference reports whether any flag refers to the pipe (`-`/`-.path`).
func (r *Runner) hasPipeReference() bool {
	found := false
	r.Cmd.Flags().Visit(func(f *pflag.Flag) {
		if values, err := flags.GetFlagStringValues(r.Cmd, f.Name); err == nil && anyInputReference(values) {
			found = true
		}
	})
	return found
}

// readReferences reads the pipe for a command which has no input of its own
// (e.g. binaries create) when one of its flags refers to it, so that the
// reference itself is not sent as the value.
func (r *Runner) readReferences() error {
	if r.inputChosen {
		return nil
	}
	found := false
	r.Cmd.LocalNonPersistentFlags().VisitAll(func(f *pflag.Flag) {
		found = found || f.Changed && r.flagRefersToInput(f.Name)
	})
	if !found {
		return nil
	}
	return r.Input()
}

// isListFlag reports whether the flag takes a list of values.
func (r *Runner) isListFlag(name string) bool {
	f := r.Cmd.Flags().Lookup(name)
	return f != nil && strings.Contains(f.Value.Type(), "Slice")
}

// anyInputReference reports whether any value is a `-`/`-.path` pipe reference
// rather than a literal override value (the latter wins over the pipe; the
// former IS the pipe and must be resolved by the driver, not overridden).
func anyInputReference(values []string) bool {
	for _, v := range values {
		if _, ok := iterator.InputReference(v); ok {
			return true
		}
	}
	return false
}

// detectPipeOverride records whether the user mapped the pipeline onto a flag
// other than the driver's, e.g. `c8y applications list --user -` (the driver is
// "type"). When set, the driver still reads stdin to advance iteration and the
// cursor, but its own flag value is left unset so only the explicitly mapped
// flag(s) take the piped value — matching v1, where `--<flag> -` overrides the
// command's default pipeline target.
func (r *Runner) detectPipeOverride() {
	r.Cmd.Flags().Visit(func(f *pflag.Flag) {
		if r.pipeOverride || f.Name == r.primaryName {
			return
		}
		vals, err := flags.GetFlagStringValues(r.Cmd, f.Name)
		if err != nil {
			return
		}
		for _, v := range vals {
			if _, ok := iterator.InputReference(v); ok {
				r.pipeOverride = true
				return
			}
		}
	})
}

// PipedForOtherFlag reports whether the piped input is for other flags than the
// one which drives the command (InputFlag), which has no value then, e.g. for
// `c8y firmware versions list --version -.version`.
func (r *Runner) PipedForOtherFlag() bool {
	return r.pipeOverride && !r.Cmd.Flags().Changed(r.primaryName)
}

// InputRaw makes a flag the iterating driver like InputFlag (but, as v2.60.0,
// an empty pipe is an error also with --allowEmptyPipe), but yields each
// item whole (no pipeline-property extraction) and keeps only JSON lines.
// Use for passthrough commands (e.g. util show) where the item itself is the
// payload. Read it back in Build with in.Input().
func (r *Runner) InputRaw(name string) error {
	r.inputChosen = true
	iter, err := flags.NewFlagWithPipeIterator(r.Cmd, &flags.PipelineOptions{
		Name:        name,
		InputFilter: flags.FilterJsonLines,
		Required:    true,
		Disabled:    r.stdinDisabled(),
	}, true)
	if err != nil {
		return err
	}
	if iter != nil {
		r.driver = iter
	}
	r.primaryName = name
	// the passthrough commands send nothing, and v2.60.0 printed every item
	// whatever --maxJobs says
	r.noJobLimit = true
	return nil
}

// InputPipeline makes a flag the iterating driver with the given pipeline
// options, for commands that read their input as text rather than as JSON
// items (a line filter, a formatter or a text mode). Piped lines feed the
// flag; without a pipe the flag's own values (or a file it names) do. With no
// input and Required unset, the command runs once with an empty input. Read
// the item back in Build with in.Input().
func (r *Runner) InputPipeline(opts flags.PipelineOptions) error {
	r.inputChosen = true
	if r.InputIterators.PipeOptions != nil && r.InputIterators.PipeOptions.Disabled {
		opts.Disabled = true
	}
	iter, err := flags.NewFlagWithPipeIterator(r.Cmd, &opts, true)
	if err != nil {
		return err
	}
	if iter != nil {
		r.driver = iter
	}
	r.primaryName = opts.Name
	return nil
}

// Query configures the Cumulocity query expression assembled from the given
// flag options (e.g. flags.WithCumulocityQuery). Evaluate it per item in Build
// with in.Query().
func (r *Runner) Query(getters ...flags.GetOption) error {
	if err := r.readReferences(); err != nil {
		return err
	}
	r.query = flags.NewQueryTemplate()
	if err := flags.WithQueryParameters(r.Cmd, r.query, r.InputIterators, getters...); err != nil {
		return cmderrors.NewUserError(err)
	}
	return nil
}

// Filter adds client side filters which the command itself applies to its
// output (e.g. the filter of an extension command), in addition to the
// user's --filter values. Each expression uses the --filter syntax, and a
// document must match all of them.
func (r *Runner) Filter(expressions ...string) error {
	if len(expressions) == 0 {
		return nil
	}
	if _, err := filter.Parse(expressions...); err != nil {
		return cmderrors.NewUserError(err)
	}
	r.filters = append(r.filters, expressions...)
	return nil
}

// Body configures the request body document built from the given flag options
// (data flag, templates, piped values). Evaluate it per item in Build with
// in.Body().
func (r *Runner) Body(getters ...flags.GetOption) error {
	if err := r.readReferences(); err != nil {
		return err
	}
	r.body = mapbuilder.NewInitializedMapBuilder(true)
	if err := flags.WithBody(r.Cmd, r.body, r.InputIterators, getters...); err != nil {
		return cmderrors.NewUserError(err)
	}
	r.bindPipeBodyProperty()
	return nil
}

// Client builds the go-c8y v2 client for this command (see
// cmdutil.Factory.ClientV2, which shell completion shares) and installs the
// Runner's middleware: activity log, --outputTemplate capture and the silent
// success message.
func (r *Runner) Client() (*apiv2.Client, error) {
	client, err := r.Factory.ClientV2()
	if err != nil {
		return nil, err
	}
	if err := r.installActivityLog(client); err != nil {
		return nil, err
	}
	r.installOutputTemplateCapture(client)
	r.installOutputFileCapture(client)
	r.installTextResponseCapture(client)
	r.installViewCapture(client)
	r.installSilentSuccessMessage(client)
	r.client = client
	return client, nil
}

// configureRealtime gives the realtime client of the command's client the
// connector and the log format of the CLI. The SDK creates the realtime client
// on first use, so only the commands which subscribe create it.
func (r *Runner) configureRealtime() {
	r.realtimeConfig.Do(func() {
		if r.client != nil {
			_ = r.Factory.ConfigureRealtime(r.client)
		}
	})
}

// Run drains the input one item at a time, calls build to assemble each
// service Call (resolution is serial), executes the calls (on a worker pool
// when --workers > 1) and renders every yielded document through the standard
// stages: error collection -> --filter -> --outputTemplate -> --select ->
// --output encoding (teed to --outputFile). The returned error reflects
// item-level failures so the exit code is non-zero on partial failure.
func (r *Runner) Run(build Build) error {
	return r.run(func() Producer { return r.producer(build) })
}

// run runs the jobs of the producer which newProducer returns (once the run
// context is set) through the standard pipeline.
func (r *Runner) run(newProducer func() Producer) error {
	cfg := r.Config
	if err := r.readReferences(); err != nil {
		return err
	}

	ctx := r.Cmd.Context()
	if cfg.ShouldUseDryRun(r.Cmd.CommandPath()) {
		// Report the calls that would be made: the library's dry run sends
		// nothing and returns no data. The handler renders each prepared
		// request to stdout in the --dryFormat format.
		ctx = apiv2.WithDryRun(ctx, true)
		handler, err := r.dryRunHandler()
		if err != nil {
			return err
		}
		ctx = apiv2.WithDryRunHandler(ctx, handler)
	}
	if r.driver == nil || !r.flagRefersToInput(flags.FlagProcessingModeName) {
		// else each item has its own, see Resolver.processingMode
		ctx = WithProcessingMode(ctx, r.Cmd, cfg)
	}
	ctx = WithExtraRequestOptions(ctx, cfg)
	ctx = withBoolQueryFlags(ctx, r.Cmd)
	if progress := r.Factory.IOStreams.ProgressIndicator(); progress.IsEnabled() {
		// show a progress bar for the download of a binary (uploads: see producer)
		ctx = apiv2.WithResponseBodyWrapper(ctx, c8ybinary.DownloadProgress(progress))
	}

	// Confirmation + delays live on the submission, shared across items and
	// carried via context to the per-item Submit calls. Built once here so the
	// prompt counter and "all" answers span the whole batch.
	r.submission = r.newSubmission()
	ctx = withSubmission(ctx, r.submission)
	if r.submission != nil && r.submission.confirmActive() && !r.noConfirm {
		// Confirmation is a property of the request, not of the command: the SDK
		// asks the approver for every request that changes data, after names
		// are resolved and right before it is sent. No command can skip it.
		ctx = apiv2.WithRequestApprover(ctx, func(req *http.Request) (bool, error) {
			ok, err := r.submission.confirm(req)
			if err != nil {
				// Mark the prompt's own error so adapt can report it as is,
				// without the transport/HTTP wrapping it picks up on the way.
				return false, approvalError{err}
			}
			return ok, nil
		})
	}

	r.runCtx = ctx

	// v2.59.0 sent the page size on every GET request, also on the ones which
	// are no list (get by id, count, ...)
	if common, err := cfg.GetOutputCommonOptions(r.Cmd); err == nil && !r.noDefaultPageSize {
		r.getPageSize = common.PageSize
	}

	collector := &ErrorCollector{Max: cfg.AbortOnErrorCount()}
	// --withError with --outputTemplate: route each item's error body to stdout
	// as a document so the template can process it, matching v1. Otherwise the
	// post-command handler writes the error document verbatim
	// (CommandError.JSONString field order), byte-identical to v1.
	errorIsTemplated := cfg.WithError() && cfg.GetOutputTemplate() != ""
	// --withError with --select: v2.60.0 printed the selected properties of the
	// error of a failed request, and then the whole error document as well
	errorIsSelected := cfg.WithError() && !errorIsTemplated && len(cfg.GetJSONSelect()) > 0
	if errorIsTemplated {
		collector.Emit = r.errorDocument
	} else if errorIsSelected {
		collector.LogAfterEmit = true
		collector.Emit = func(err error) (jsondoc.JSONDoc, bool) {
			// a name which was not found is not the error of a request
			if _, _, notFound := core.NameNotFound(err); notFound || !isResponseError(err) {
				return jsondoc.Empty(), false
			}
			return r.errorDocument(err)
		}
	}
	// Each item error is reported as it occurs through the standard post-command
	// handling (silent-status-code/silent-exit aware, Processed-marked so the
	// final pass never reprints), exactly like v1's per-job checkError. The
	// processed results feed the single-error collapse below.
	var processedErrs []error
	var fileTee *fileTee // see the renderer below
	collector.Log = func(err error) {
		r.logRequestFailure(err)
		converted := r.toServerError(err)
		if ce, ok := converted.(cmderrors.CommandError); ok && errorIsTemplated {
			// The pipeline already emitted the error document (--withError).
			ce.OutputEmitted = true
			converted = ce
		} else if ok && fileTee != nil && cfg.WithError() && !errorIsSelected && isResponseError(err) {
			// --withError: v2.59.0 wrote the error of a failed request to
			// --outputFile in place of the response
			if werr := fileTee.writeError(jsondoc.New([]byte(ce.JSONString()))); werr != nil {
				if log, lerr := r.Factory.Logger(); lerr == nil && log != nil {
					log.Errorf("could not write the error to the output file. %s", werr)
				}
			}
		}
		processedErrs = append(processedErrs, r.Factory.CheckPostCommandError(converted))
	}
	// --outputTemplate is applied per job by the producer (wrapTemplateJob), not
	// as a per-document stage: v1 evaluated the template once per request.
	tmpl, err := r.prepareOutputTemplate()
	if err != nil {
		return err
	}
	r.tmpl = tmpl
	if r.tmpl != nil {
		r.tmplFlags = r.commandFlags()
	}
	stages, err := commonStages(cfg, nil)
	if err != nil {
		return err
	}
	if len(r.filters) > 0 {
		pred, err := filter.Parse(r.filters...)
		if err != nil {
			return err
		}
		stages = append([]output.Stage{filterStage(cfg, pred)}, stages...)
	}
	// --view: when the user didn't select columns, restrict the documents to
	// the detected/named view's columns (no-op for --view off / the non-TTY
	// default), matching the v1 output path.
	cols := newColumnSelector(cfg)
	vs := r.viewStage(cols)
	table := r.activeTable()
	if table != nil {
		vs = nil
	}
	if len(cfg.GetJSONSelect()) == 0 && cfg.FlattenJSON() && len(stages) > 0 {
		// --flatten (without --select) is the last common stage. As in v1, where
		// the view was the selection which --flatten flattened, the view comes
		// first: it shapes the nested document (json), or resolves the columns
		// which a tabular renderer applies to the nested document.
		flatten := stages[len(stages)-1]
		stages = stages[: len(stages)-1 : len(stages)-1]
		if vs != nil {
			stages = append(stages, vs)
		}
		switch {
		case selectionCSVActive(cfg):
			// csv/tsv: the columns of the renderer are the flat paths of the
			// document already (also an empty object or array), so a flattened
			// document would lose those
		case columnsInRenderer(cfg):
			stages = append(stages, flattenUnlessColumns(flatten, cols))
		default:
			stages = append(stages, flatten)
		}
	} else if vs != nil {
		stages = append(stages, vs)
	}
	// A response with a body and no document (an empty list) writes an empty
	// --outputFile, unless the command failed (e.g. its --outputTemplate)
	received := func() bool {
		return r.fileReceived.Load() && !r.bodyWritten.Load() && len(collector.Errors) == 0
	}
	r.progress = r.newProgress()
	renderer, err := newRenderer(r.stdout(), cfg, cols, received)
	if err != nil {
		return err
	}
	fileTee = findFileTee(renderer)
	r.consoleRenderer = findConsoleRenderer(renderer)
	r.applyViewDefinition()
	if table != nil && r.consoleRenderer != nil {
		r.consoleRenderer.useTable(table)
	}
	if r.consoleRenderer != nil && r.commandColumns() {
		r.consoleRenderer.defaults = r.defaultColumns
	}
	if r.commandRowColumns() {
		startRowsWith(renderer, r.defaultColumns)
	}

	pipeline := []output.Stage{collector.Stage()}
	pipeline = append(pipeline, stages...)
	// v2.59.0 printed "<", ">" and "&" as the characters, not as their \u escapes
	pipeline = append(pipeline, unescapeHTMLStage())

	producer := newProducer()
	stopProgress := func() {}
	if r.progress != nil {
		producer = r.trackJobs(producer)
		stopProgress = r.startProgress()
	}
	err = output.Render(ctx, Stream(ctx, cfg.GetWorkers(), r.logJobs(producer)), renderer, pipeline...)
	stopProgress()
	if err != nil {
		// A stream-level abort (e.g. --abortOnErrors reached, exit 103) — the item
		// errors themselves were already reported by collector.Log; run the abort
		// through the post-command handling for its message and exit code.
		return r.finish(err)
	}
	// Reduce the collected item errors to the command result. A single failure
	// resolves to its already-processed error (printed by collector.Log, exit
	// code preserved, nil under --silentExit); multiple failures resolve to the
	// aggregate — matching the v1 worker path.
	var finalErr error
	if len(collector.Errors) == 1 && len(processedErrs) == 1 {
		finalErr = processedErrs[0]
	} else {
		finalErr = r.collapseErrors(collector.Errors)
	}
	finalErr = r.jobLimitError(finalErr, len(collector.Errors))
	if finalErr == nil {
		return nil
	}
	if errorIsTemplated && len(collector.Errors) > 0 {
		// The error body was already emitted to stdout as a document by the
		// pipeline (--withError); tell the post-command handler not to write it
		// again so it only sets the exit code and logs to stderr.
		if ce, ok := finalErr.(cmderrors.CommandError); ok {
			ce.OutputEmitted = true
			finalErr = ce
		}
	}
	return r.finish(finalErr)
}

// limitJobs caps the producer at --maxJobs jobs. When the cap is reached and
// the input has another item, the command fails (see jobLimitError).
func (r *Runner) limitJobs(p Producer) Producer {
	n := r.Config.GetMaxJobs()
	if r.noJobLimit || unlimitedJobs(r.Cmd) {
		n = 0
	}
	return Limit(p, n, func() {
		if r.repeated == nil {
			if r.driver == nil {
				return
			}
			// the item is only read: it is not resolved, and nothing is sent for it
			if _, _, err := r.driver.GetNext(); errors.Is(err, io.EOF) {
				return
			}
		}
		if log, err := r.Factory.Logger(); err == nil && log != nil {
			log.Infof("maximum jobs reached: limit=%d", n)
		}
		r.jobLimitReached.Store(true)
	})
}

// jobLimitError adds the --maxJobs limit to the result of a command whose
// input was not used up, as v2.60.0: without a job error the command fails
// with exit code 105, a single job error stays as it is, and the summary of
// several names the limit.
func (r *Runner) jobLimitError(err error, jobErrors int) error {
	if !r.jobLimitReached.Load() {
		return err
	}
	switch {
	case jobErrors == 0:
		return cmderrors.NewUserErrorWithExitCode(cmderrors.ExitJobLimitExceeded,
			fmt.Sprintf("max job limit exceeded. limit=%d", r.Config.GetMaxJobs()))
	case jobErrors > 1:
		if ce, ok := err.(cmderrors.CommandError); ok {
			ce.Message += ". job limit exceeded=true"
			return ce
		}
	}
	return err
}

// finish runs the command's final error through the post-command handling.
func (r *Runner) finish(err error) error {
	err = r.Factory.CheckPostCommandError(err)
	r.logFinalError(err)
	if r.assert != nil {
		return r.assert.exitCode(err)
	}
	return err
}

// producer drains one input item, resolves it into a Call via build, and
// caps iteration: a driver (pipe or primary flag) ends via io.EOF, bounded by
// --maxJobs; with no driver the command runs exactly once.
func (r *Runner) producer(build Build) Producer {
	items := 0
	produce := Producer(func() (Job, error) {
		in, err := r.nextItem()
		if err == nil {
			items++
		} else if errors.Is(err, io.EOF) && items == 0 {
			if pathErr := r.missingWithoutItems(); pathErr != nil {
				items++
				return nil, pathErr
			}
		}
		if err != nil {
			return nil, err
		}

		var call Call
		mode := in.processingMode()
		if in.end {
			return nil, io.EOF
		}
		if in.err != nil {
			err = in.err
		} else if r.primaryRequired && in.primary == "" {
			err = cmderrors.ErrNoMatchesFound
		} else {
			var abort bool
			if abort, err = in.missingPathParams(); err != nil && abort {
				return nil, err
			}
			if err == nil {
				call, err = build(in)
				if err = in.check(err); errors.Is(err, io.EOF) && in.end {
					return nil, io.EOF
				}
			}
		}
		if err != nil {
			// A per-item build/validation error (e.g. a missing required body
			// property) is item-level: surface it as a job that yields the error
			// so the collector records it and the batch continues with the next
			// item, matching the v1 worker semantics. Returning (nil, err) here
			// would instead abort the whole stream after the first bad item.
			itemErr := r.buildError(in, err)
			return Job(func(context.Context) output.Seq {
				return func(yield func(jsondoc.JSONDoc, error) bool) {
					yield(jsondoc.Empty(), itemErr)
				}
			}), nil
		}
		item := in.primary
		target := confirmItem{input: in.input, value: in.primary}
		job := Job(func(ctx context.Context) output.Seq {
			// One approval scope per input item: an item whose call sends
			// several requests (upload then update, ...) is confirmed once.
			// Deleting an id that does not exist is reported as a 404 error
			// (exit code 4) and creating or assigning one that exists as a 409
			// error, as go-c8y-cli always did: the SDK returns both as errors.
			// Resolver lookups use runCtx and keep their own behavior.
			callCtx := withProcessingMode(apiv2.WithApprovalScope(ctx, true), mode)
			callCtx = context.WithValue(callCtx, confirmItemKey{}, target)
			if r.getPageSize > 0 {
				callCtx = apiv2.WithRequestHook(callCtx, defaultPageSizeHook(r.getPageSize))
			}
			if r.dropPageSize.Load() {
				callCtx = apiv2.WithRequestHook(callCtx, dropNoPageSizeHook())
			}
			callCtx = withCustomQueryParams(callCtx, r.Config, r.Cmd)
			if progress := r.Factory.IOStreams.ProgressIndicator(); progress.IsEnabled() && !r.noUploadProgress && !apiv2.IsDryRun(callCtx) {
				callCtx = apiv2.WithRequestHook(callCtx, c8ybinary.AddProgress(r.Cmd, "file", progress))
			}
			result := call(callCtx)
			// an upload is shown until here: the output comes after it
			r.Factory.IOStreams.FinishProgressIndicator()
			if isBinaryResult(result) {
				// a download writes --outputFileRaw itself (see binary)
				markRawFileHandled(ctx)
				markDownload(ctx)
			}
			seq := r.adaptItem(result, item)
			if r.assert != nil {
				seq = r.assert.filter(seq)
			}
			return seq
		})
		if r.submission != nil && !r.noDelay {
			job = r.submission.withDelays(job)
		}
		// --outputFileRaw writes the unshaped response, so it wraps the job
		// before the output template does
		if rawPath := r.Config.GetOutputFileRaw(); rawPath != "" {
			job = r.wrapRawFileJob(rawPath, job)
		}
		if r.tmpl != nil {
			job = r.wrapTemplateJob(r.tmpl, r.tmplFlags, job)
		} else {
			job = r.wrapTextResponseJob(job)
		}
		return job, nil
	})

	if r.driver == nil {
		// without input the command runs once
		produce = r.once(produce)
	}
	return r.limitJobs(produce)
}

// buildError is the error of an item whose call could not be built. A name
// which could not be looked up is reported as v2.59.0 did, which depends on the
// flag which holds the name: the flag which drives the command (InputFlag) or
// another one (see LookupTransportError and NoMatchesFlagError).
func (r *Runner) buildError(in *Resolver, err error) error {
	if refErr, ok := r.namedReferenceError(err); ok {
		return refErr
	}
	secondary := in.lookupFlagIsSecondary(err)
	if lookupErr, ok := r.lookupTransportError(err, secondary); ok {
		return lookupErr
	}
	if _, _, ok := core.NameNotFound(err); ok && secondary {
		return NoMatchesFlagError()
	}
	return err
}

// nextItem reads the next input item from the driver (io.EOF when there is
// none left) and returns its resolver. Without a driver it returns an item
// with no input; the caller decides how often to run.
func (r *Runner) nextItem() (*Resolver, error) {
	if r.inputDone {
		return nil, io.EOF
	}
	if in := r.repeated; in != nil {
		r.repeated = nil
		return in, nil
	}
	in := &Resolver{r: r, ctx: r.runCtx, index: r.index}
	if r.driver != nil {
		value, raw, err := r.driver.GetNext()
		for err == nil && r.ignoreEmptyList && isEmptyList(value) {
			value, raw, err = r.driver.GetNext()
		}
		if err != nil {
			return nil, err
		}
		in.input = toBytes(raw)
		in.primary = string(value)
		r.cursor.Set(in.input)
		in.setPrimary()
	}
	// as v2.59.0, which logged the line of the input (<nil> without input)
	if log, err := r.Factory.Logger(); err == nil && log != nil && !r.Factory.IsStreaming() {
		if r.driver != nil {
			log.Debugf("Input line: %s", in.input)
		} else {
			log.Debugf("Input line: %s", nil)
		}
	}
	// Point the output-template input at this item. In the serial pipeline
	// (workers<=1) the item's documents are rendered before the next item is
	// produced, so the stage reads the matching input.
	r.tmplInput = in.input
	r.index++
	return in, nil
}

func toBytes(v any) []byte {
	switch b := v.(type) {
	case []byte:
		return b
	case string:
		return []byte(b)
	case nil:
		return nil
	default:
		return fmt.Appendf(nil, "%v", v)
	}
}
