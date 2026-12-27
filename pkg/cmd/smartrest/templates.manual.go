package smartrest

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/matcher"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsondoc"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/smartrest"
	"github.com/spf13/cobra"
)

// templateSummary is one template of "templates list"
type templateSummary struct {
	ID          string              `json:"id"`
	Name        string              `json:"name"`
	Direction   smartrest.Direction `json:"direction"`
	Description string              `json:"description"`
	Fields      string              `json:"fields"`
}

// fieldNames is like "type*, text, time"
func fieldNames(fields []smartrest.Field) string {
	names := make([]string, len(fields))
	for i, field := range fields {
		names[i] = field.Name
		if field.Type == smartrest.TypeGroup {
			names[i] = "(" + fieldNames(field.Fields) + ")"
		}
		if field.Required {
			names[i] += "*"
		}
		if field.Repeated {
			names[i] += "..."
		}
	}
	return strings.Join(names, ", ")
}

func templateDocument(v any) (jsondoc.JSONDoc, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return jsondoc.Empty(), err
	}
	return jsondoc.New(b), nil
}

func templateNames() []string {
	templates := smartrest.Templates()
	names := make([]string, len(templates))
	for i, t := range templates {
		names[i] = t.Name + "\t" + t.ID + " " + t.Description
	}
	return names
}

func newCmdTemplates(f *cmdutil.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "templates",
		Short: "Look up the static SmartREST templates",
	}
	cmd.AddCommand(newCmdTemplatesList(f), newCmdTemplatesGet(f))
	return cmd
}

func newCmdTemplatesList(f *cmdutil.Factory) *cobra.Command {
	var direction, name string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List the static SmartREST templates",
		Long: `List the static SmartREST templates, without a session and without network.
A * marks a required field, ... a repeated one.`,
		Example: heredoc.Doc(`
			$ c8y smartrest templates list
			List all templates

			$ c8y smartrest templates list --direction down
			List what the platform sends to devices

			$ c8y smartrest templates list --name "*alarm*"
			List the templates of alarms
		`),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			var wanted smartrest.Direction
			switch strings.ToLower(direction) {
			case "":
			case "up", string(smartrest.Upstream):
				wanted = smartrest.Upstream
			case "down", string(smartrest.Downstream):
				wanted = smartrest.Downstream
			default:
				return cmderrors.NewUserError(fmt.Sprintf("unknown direction %q. Accepted values: up, down", direction))
			}
			docs := []jsondoc.JSONDoc{}
			for _, t := range smartrest.Templates() {
				if wanted != "" && t.Direction != wanted {
					continue
				}
				if name != "" {
					matched, err := matcher.MatchWithWildcards(strings.ToLower(t.Name), strings.ToLower(name))
					if err != nil {
						return cmderrors.NewUserError(err.Error())
					}
					if !matched {
						continue
					}
				}
				doc, err := templateDocument(templateSummary{t.ID, t.Name, t.Direction, t.Description, fieldNames(t.Fields)})
				if err != nil {
					return err
				}
				docs = append(docs, doc)
			}
			return printDocuments(cmd, f, docs, "id", "name", "direction", "fields", "description")
		},
	}
	cmd.Flags().StringVar(&direction, "direction", "", "Who sends the templates: up (the device) or down (the platform)")
	cmd.Flags().StringVar(&name, "name", "", "Filter by name, wildcards are allowed")
	completion.WithOptions(cmd, completion.WithValidateSet("direction", "up\tfrom the device", "down\tfrom the platform"))
	return offline(cmd)
}

func newCmdTemplatesGet(f *cmdutil.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "get <id or name>",
		Short: "Show a static SmartREST template",
		Long:  `Show a static SmartREST template with its fields and an example, without a session and without network.`,
		Example: heredoc.Doc(`
			$ c8y smartrest templates get 511
			Show the template with the number 511

			$ c8y smartrest templates get temperature
			Show a template by its name
		`),
		Args: cobra.MinimumNArgs(1),
		ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			return templateNames(), cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			docs := make([]jsondoc.JSONDoc, 0, len(args))
			for _, arg := range args {
				t, ok := smartrest.LookupTemplate(arg)
				if !ok {
					return cmderrors.NewUserError(fmt.Sprintf(`unknown template %q. See "c8y smartrest templates list"`, arg))
				}
				doc, err := templateDocument(t)
				if err != nil {
					return err
				}
				docs = append(docs, doc)
			}
			return printDocuments(cmd, f, docs, "id", "name", "direction", "example", "description")
		},
	}
	return offline(cmd)
}
