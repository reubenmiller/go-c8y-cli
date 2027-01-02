// Package manifest has the flags which change the manifest (cumulocity.json) of
// a microservice, shared by "microservices create", "build" and "deploy".
package manifest

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/mapbuilder"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/microservices"
	"github.com/spf13/cobra"
)

// Flag is the name of the flag with the changes of the manifest
const Flag = "manifest"

var (
	cpuFormat    = regexp.MustCompile(`^(\d+(\.\d+)?|\d+m)$`)
	memoryFormat = regexp.MustCompile(`^(\d+|\d+(\.\d+)?([EPTGMK]i?))$`)
)

// manifestFlag is a flag which sets one value of the manifest
type manifestFlag struct {
	name string
	// path of the value in the manifest
	path []string
	// check returns the reason why a value can not be used, or ""
	check func(value string) string
}

var manifestFlags = []manifestFlag{
	{"cpu", []string{"resources", "cpu"}, checkCPU},
	{"memory", []string{"resources", "memory"}, checkMemory},
	{"requestedCpu", []string{"requestedResources", "cpu"}, checkCPU},
	{"requestedMemory", []string{"requestedResources", "memory"}, checkMemory},
	{"scale", []string{"scale"}, oneOf("AUTO", "NONE")},
	{"isolation", []string{"isolation"}, oneOf("MULTI_TENANT", "PER_TENANT")},
}

func checkCPU(value string) string {
	if cpuFormat.MatchString(value) {
		return ""
	}
	return "use a number of CPUs, e.g. 0.5, or millicores, e.g. 500m"
}

func checkMemory(value string) string {
	if memoryFormat.MatchString(value) {
		return ""
	}
	return "use a number with one of the units E, P, T, G, M, K, Ei, Pi, Ti, Gi, Mi, Ki, e.g. 512Mi. The units are case sensitive"
}

func oneOf(values ...string) func(string) string {
	return func(value string) string {
		if slices.Contains(values, value) {
			return ""
		}
		return "use one of " + strings.Join(values, ", ")
	}
}

// AddFlags adds the flags which change the manifest
func AddFlags(cmd *cobra.Command, f *cmdutil.Factory) {
	cmd.Flags().String("cpu", "", "CPU limit, e.g. 0.5 or 500m (manifest: resources.cpu)")
	cmd.Flags().String("memory", "", "Memory limit, e.g. 512Mi or 1G (manifest: resources.memory)")
	cmd.Flags().String("requestedCpu", "", "Minimum CPU to reserve, e.g. 100m (manifest: requestedResources.cpu)")
	cmd.Flags().String("requestedMemory", "", "Minimum memory to reserve, e.g. 128Mi (manifest: requestedResources.memory)")
	cmd.Flags().Int("replicas", 0, "Number of instances. With --scale AUTO it is the minimum number (manifest: replicas)")
	cmd.Flags().String("scale", "", "Scaling policy: AUTO or NONE (manifest: scale)")
	cmd.Flags().String("isolation", "", "Isolation: MULTI_TENANT or PER_TENANT. It can not be changed for an existing microservice (manifest: isolation)")
	cmd.Flags().String(Flag, "", "Changes to the manifest (cumulocity.json), as json, jsonnet or a file with it. Objects are merged and null removes a property. The original manifest is available in the variable 'manifest', and --templateVars can be used")

	completion.WithOptions(
		cmd,
		completion.WithValidateSet("cpu", "100m", "250m", "500m", "1", "2"),
		completion.WithValidateSet("memory", "128Mi", "256Mi", "512Mi", "1Gi", "2Gi"),
		completion.WithValidateSet("requestedCpu", "50m", "100m", "250m", "500m", "1"),
		completion.WithValidateSet("requestedMemory", "64Mi", "128Mi", "256Mi", "512Mi", "1Gi"),
		completion.WithValidateSet("scale", "AUTO", "NONE"),
		completion.WithValidateSet("isolation", "MULTI_TENANT", "PER_TENANT"),
		f.WithTemplateCompletion(Flag),
	)
}

// Patch returns the changes of the manifest from the flags, or nil when
// none is used. The manifest of the file is only read when it is changed.
func Patch(r *c8ystream.Runner, in *c8ystream.Resolver, path string, upload bool) (map[string]any, error) {
	values, err := manifestFlagValues(r.Cmd, in, upload)
	if err != nil {
		return nil, cmderrors.NewUserError(err)
	}
	if len(values) == 0 && !r.Cmd.Flags().Changed(Flag) {
		return nil, nil
	}

	original, err := microservices.ReadManifest(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			err = fmt.Errorf("could not read manifest file. path=%s. %w", path, err)
		}
		return nil, cmderrors.NewUserError(err)
	}
	patch := map[string]any{}
	if r.Cmd.Flags().Changed(Flag) {
		if patch, err = evaluateManifest(r, in.String(Flag), original); err != nil {
			return nil, cmderrors.NewUserError(fmt.Errorf("flag: %s. %w", Flag, err))
		}
	}
	// a flag wins over the template, as for the body of other commands
	for _, value := range values {
		setPath(patch, value.path, value.value)
	}
	return patch, nil
}

type manifestValue struct {
	path  []string
	value any
}

func manifestFlagValues(cmd *cobra.Command, in *c8ystream.Resolver, upload bool) ([]manifestValue, error) {
	var values []manifestValue
	var used []string
	for _, flag := range manifestFlags {
		if !cmd.Flags().Changed(flag.name) {
			continue
		}
		value := in.String(flag.name)
		if reason := flag.check(value); reason != "" {
			return nil, fmt.Errorf("invalid value for --%s: %q. %s", flag.name, value, reason)
		}
		used = append(used, "--"+flag.name)
		values = append(values, manifestValue{flag.path, value})
	}
	if cmd.Flags().Changed("replicas") {
		replicas, err := cmd.Flags().GetInt("replicas")
		if err != nil {
			return nil, err
		}
		if replicas < 1 {
			return nil, fmt.Errorf("invalid value for --replicas: %d. use 1 or more", replicas)
		}
		used = append(used, "--replicas")
		values = append(values, manifestValue{[]string{"replicas"}, replicas})
	}
	if len(used) > 0 && !upload {
		return nil, fmt.Errorf("%s can only be used when a zip file is uploaded. Without an upload only the roles of the manifest are used", strings.Join(used, ", "))
	}
	return values, nil
}

// evaluateManifest returns the properties which the template changes. The
// template is added to the manifest, so that "requiredRoles+: [...]" adds to the
// list of the manifest.
func evaluateManifest(r *c8ystream.Runner, value string, original []byte) (map[string]any, error) {
	if strings.TrimSpace(value) == "" {
		return nil, errors.New("the value is empty")
	}
	template, err := flags.ResolveTemplate(value, cmdutil.NewTemplateResolver(r.Factory))
	if err != nil {
		return nil, err
	}
	builder := mapbuilder.NewInitializedMapBuilder(true)
	builder.AppendTemplate(template)
	if err := builder.AddLocalTemplateVariable("manifest", string(original)); err != nil {
		return nil, err
	}
	_, variables, err := flags.WithTemplateVariablesValue()(r.Cmd, r.InputIterators)
	if err != nil {
		return nil, err
	}
	if variables, ok := variables.(flags.TemplateVariables); ok {
		builder.SetTemplateVariables(variables)
	}
	out, err := builder.ApplyTemplates(original, nil, true)
	if err != nil {
		return nil, err
	}

	var before, after map[string]any
	if err := json.Unmarshal(original, &before); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(out, &after); err != nil || after == nil {
		return nil, errors.New("the changes have to be an object, e.g. \"{resources: {cpu: '0.5'}}\"")
	}
	// Only the changes, so that everything else is kept as it is in the file
	for key, value := range after {
		if current, ok := before[key]; ok && reflect.DeepEqual(current, value) {
			delete(after, key)
		}
	}
	return after, nil
}

func setPath(object map[string]any, path []string, value any) {
	for _, key := range path[:len(path)-1] {
		child, ok := object[key].(map[string]any)
		if !ok {
			child = map[string]any{}
			object[key] = child
		}
		object = child
	}
	object[path[len(path)-1]] = value
}

// Show prints the changed manifest in a dry run, as the upload request only
// shows the size of the file. It goes to stderr, so that the requests on stdout
// can still be parsed.
func Show(r *c8ystream.Runner, path string, patch map[string]any) error {
	original, err := microservices.ReadManifest(path)
	if err != nil {
		return err
	}
	changed, err := microservices.PatchManifest(original, patch)
	if err != nil {
		return err
	}
	return Print(r, changed)
}

// Print writes the manifest of a dry run to stderr
func Print(r *c8ystream.Runner, content []byte) error {
	_, err := fmt.Fprintf(r.Factory.IOStreams.ErrOut, "What If: Using the changed manifest (%s)\n\n%s\n", microservices.ManifestFile, content)
	return err
}
