// Prototype of a v2-based local (non-API) command: the jsonnet template is
// evaluated per input item entirely client-side, and the results flow through
// the same output pipeline as API commands, so --filter, --select,
// --outputTemplate and --outputFile behave identically.

package template

import (
	"bytes"
	"context"
	"strconv"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsondoc"
	"github.com/spf13/cobra"
	"github.com/tidwall/gjson"
)

type CmdExecute struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

func NewCmdExecute(f *cmdutil.Factory) *CmdExecute {
	ccmd := &CmdExecute{
		factory: f,
	}

	cmd := &cobra.Command{
		Use:   "execute",
		Short: "Execute a jsonnet template",
		Long:  `Execute a jsonnet template and return the output. Useful when creating new templates`,
		Example: heredoc.Doc(`
$ c8y template Execute --template ./mytemplate.jsonnet
Verify a jsonnet template and show the output after it is evaluated

$ echo '{"name": "external_source"}' | c8y template Execute --template "{name: input.value.name}"
Pass external json data into the template, and reference it via the "input.value" variable

$ c8y devices list | c8y template Execute --template "{id: input.value.id}" --select id --outputFile ids.json
Evaluate a template per piped device and tee the results to a file
		`),
		RunE: ccmd.RunE,
	}

	cmdutil.DisableEncryptionCheck(cmd)
	cmd.SilenceUsage = true

	cmd.Flags().String("input", "", "input (accepts pipeline)")

	flags.WithOptions(
		cmd,
		flags.WithData(),
		f.WithTemplateFlag(cmd),
		flags.WithExtendedPipelineSupport("input", "", false),
	)

	cmdutil.DisableAuthCheck(cmd)
	ccmd.SubCommand = subcommand.NewSubCommand(cmd).SetRequiredFlags(flags.FlagDataTemplateName)

	return ccmd
}

func (n *CmdExecute) RunE(cmd *cobra.Command, args []string) error {
	if !cmd.Flags().Changed(flags.FlagDataTemplateName) {
		return &flags.ParameterError{
			Name: flags.FlagDataTemplateName,
			Err:  flags.ErrParameterMissing,
		}
	}

	r, err := c8ystream.NewRunner(cmd, n.factory)
	if err != nil {
		return err
	}
	if err := r.Input(); err != nil {
		return err
	}

	// body: the jsonnet template plus any bound pipeline input
	err = r.Body(
		flags.WithOverrideValue("input", "input"),
		flags.WithDataFlagValue(),
		cmdutil.WithTemplateValue(n.factory),
		flags.WithTemplateVariablesValue(),
		flags.WithStringValue("input", "input", ""),
	)
	if err != nil {
		return err
	}

	// No API client: the template result is yielded as a document directly,
	// so everything downstream is shared with API commands.
	// --raw prints an array as a whole, unless the elements are selected
	whole := r.Config.RawOutput() && len(r.Config.GetJSONSelect()) == 0
	return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		body, err := in.Body()
		if err != nil {
			return nil, err
		}
		return func(context.Context) any {
			return c8ystream.FromDocs(documents(body, whole)...)
		}, nil
	})
}

// documents are the documents of a template result: an array result is one
// document per element (none for an empty array), as in v2.60.0, so that the
// elements can be piped to another command. whole keeps it as one document.
func documents(body []byte, whole bool) []jsondoc.JSONDoc {
	body = formatOutput(body)
	if res := gjson.ParseBytes(body); !whole && res.IsArray() && gjson.ValidBytes(body) {
		docs := make([]jsondoc.JSONDoc, 0, len(res.Array()))
		for _, item := range res.Array() {
			docs = append(docs, jsondoc.New([]byte(item.Raw)))
		}
		return docs
	}
	return []jsondoc.JSONDoc{jsondoc.New(body)}
}

func formatOutput(response []byte) []byte {
	// Strip trailing newline (if present)
	if bytes.HasSuffix(response, []byte("\n")) {
		response = response[:len(response)-1]
	}

	// Unquote string to convert any escape sequences to their representation
	if bytes.HasPrefix(response, []byte("\"")) && bytes.HasSuffix(response, []byte("\"")) {
		if out, err := strconv.Unquote(string(response)); err == nil {
			response = []byte(out)
		}
	}
	return response
}
