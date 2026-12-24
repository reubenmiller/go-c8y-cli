package smartrest

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/mqtt"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/timestamp"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/smartrest"
	"github.com/spf13/cobra"
)

// docsHidden leaves a command out of the generated documentation
const docsHidden = "markdown:hidden"

// sendable are the templates of "send": those which a device sends
func sendable(t smartrest.Template) bool { return t.Direction == smartrest.Upstream }

// encodable are the templates of "encode": all but the errors of s/e
func encodable(t smartrest.Template) bool { return !slices.Contains([]string{"40", "41", "50"}, t.ID) }

// newTemplateCmd is the command of a template, with one flag for each field
func newTemplateCmd(t smartrest.Template, verb string, connection string) *cobra.Command {
	cmd := &cobra.Command{
		Use:     t.Name,
		Aliases: []string{t.ID},
		Short:   fmt.Sprintf("%s (%s)", strings.TrimSuffix(t.Description, "."), t.ID),
		Long:    templateHelp(t),
		Example: templateExample(t, verb, connection),
	}
	cmd.SilenceUsage = true
	for _, field := range t.Fields {
		addFieldFlag(cmd, field)
	}
	return cmd
}

func addSendTemplates(parent *cobra.Command, f *cmdutil.Factory) {
	for _, t := range smartrest.Templates() {
		if !sendable(t) {
			continue
		}
		n := &sender{factory: f}
		cmd := newTemplateCmd(t, "send", " --clientId dev01")
		cmd.PreRunE = func(cmd *cobra.Command, args []string) error {
			return mqtt.ModeEnabled(f, cmd)
		}
		cmd.RunE = func(cmd *cobra.Command, args []string) error {
			texts, err := templateRows(cmd, t, args)
			if err != nil {
				return err
			}
			return n.run(cmd, texts)
		}
		n.addFlags(cmd)
		parent.AddCommand(cmd)
	}
}

// templateRows are the rows of the command of a template. The number can also
// start a row which was typed as it is, e.g. "send 211" or "send 500 123".
func templateRows(cmd *cobra.Command, t smartrest.Template, args []string) ([]string, error) {
	record, used, err := recordFromFlags(cmd, t)
	if err != nil {
		return nil, err
	}
	switch {
	case !used && cmd.CalledAs() == t.ID:
		return append([]string{t.ID}, args...), nil
	case len(args) > 0:
		return nil, cmderrors.NewUserError(fmt.Sprintf("%s takes its values as flags, not as arguments", t.Name))
	}
	return []string{record.String()}, nil
}

// fieldTypes are the words for the types of fields in the help of the flags
var fieldTypes = map[smartrest.FieldType]string{
	smartrest.TypeString:  "Text",
	smartrest.TypeNumber:  "Number",
	smartrest.TypeInteger: "Integer",
	smartrest.TypeBoolean: "true or false",
	smartrest.TypeDate:    "Date and time, also relative (e.g. -1h)",
}

// fieldUsage is the help of the flag of a field
func fieldUsage(field smartrest.Field) string {
	var parts []string
	if field.Description != "" {
		parts = append(parts, field.Description)
	}
	if field.Type == smartrest.TypeGroup {
		names := make([]string, len(field.Fields))
		for i, sub := range field.Fields {
			names[i] = sub.Name
			if sub.Required {
				names[i] += "*"
			}
		}
		parts = append(parts, fmt.Sprintf("One CSV text for each entry: %s. Can be repeated", strings.Join(names, ",")))
	} else {
		parts = append(parts, fieldTypes[field.Type])
		if field.Repeated {
			parts = append(parts, "Can be repeated, or separated by commas")
		}
	}
	if field.Default != "" {
		parts = append(parts, "Default of the platform: "+field.Default)
	}
	usage := strings.Join(parts, ". ")
	if field.Required {
		usage += " (required)"
	}
	return usage
}

func addFieldFlag(cmd *cobra.Command, field smartrest.Field) {
	usage := fieldUsage(field)
	switch {
	case field.Type == smartrest.TypeGroup:
		cmd.Flags().StringArray(field.Name, nil, usage)
	case field.Repeated:
		cmd.Flags().StringSlice(field.Name, nil, usage)
	case field.Type == smartrest.TypeBoolean:
		cmd.Flags().Bool(field.Name, false, usage)
	default:
		cmd.Flags().String(field.Name, "", usage)
	}
	if field.Name == "severity" {
		completion.WithOptions(cmd, completion.WithValidateSet("severity", "CRITICAL", "MAJOR", "MINOR", "WARNING"))
	}
}

// recordFromFlags is the row of the flags of the fields. used is true when a
// flag of a field was given.
func recordFromFlags(cmd *cobra.Command, t smartrest.Template) (record smartrest.Record, used bool, err error) {
	values := []any{}
	for _, field := range t.Fields {
		changed := cmd.Flags().Changed(field.Name)
		used = used || changed
		switch {
		case field.Type == smartrest.TypeGroup:
			entries, err := cmd.Flags().GetStringArray(field.Name)
			if err != nil {
				return record, used, err
			}
			for _, entry := range entries {
				group, err := groupValues(field, entry)
				if err != nil {
					return record, used, err
				}
				values = append(values, group)
			}
		case field.Repeated:
			items, err := cmd.Flags().GetStringSlice(field.Name)
			if err != nil {
				return record, used, err
			}
			values = append(values, items)
		case !changed:
			values = append(values, "")
		case field.Type == smartrest.TypeDate:
			text, err := cmd.Flags().GetString(field.Name)
			if err != nil {
				return record, used, err
			}
			date, err := timestamp.ParseTimestamp(text)
			if err != nil {
				return record, used, cmderrors.NewUserError(fmt.Sprintf("invalid date of --%s. %s", field.Name, err))
			}
			values = append(values, date)
		default:
			// a number is sent as it is typed, the check compares its type
			values = append(values, cmd.Flags().Lookup(field.Name).Value.String())
		}
	}
	return smartrest.Row(t.ID, values...), used, nil
}

// groupValues reads one entry of a repeated group
func groupValues(field smartrest.Field, entry string) ([]string, error) {
	invalid := func(reason string) error {
		return cmderrors.NewUserError(fmt.Sprintf("invalid value of --%s %q: %s", field.Name, entry, reason))
	}
	reader := csv.NewReader(strings.NewReader(entry))
	reader.FieldsPerRecord = -1
	values, err := reader.Read()
	if err != nil {
		return nil, invalid("it is not one CSV text")
	}
	if _, err := reader.Read(); err != io.EOF {
		return nil, invalid("it has several lines")
	}
	if len(values) > len(field.Fields) {
		return nil, invalid(fmt.Sprintf("it has more than %d values", len(field.Fields)))
	}
	// the values are found by their position, so an entry has all of them
	return append(values, make([]string, len(field.Fields)-len(values))...), nil
}

// fieldHelp is a field in the help of a template, e.g. "value (number, required)"
func fieldHelp(field smartrest.Field) string {
	details := []string{string(field.Type)}
	if field.Required {
		details = append(details, "required")
	}
	if field.Repeated {
		details = append(details, "repeated")
	}
	return fmt.Sprintf("%s (%s)", field.Name, strings.Join(details, ", "))
}

// templateHelp is the long help of a template. It is also a page of the docs, so
// it is written as markdown.
func templateHelp(t smartrest.Template) string {
	var out bytes.Buffer
	fmt.Fprintf(&out, "%s\n\nTemplate %s", t.Description, t.ID)
	if t.Reply != "" {
		fmt.Fprintf(&out, ", answered by %s", t.Reply)
	}
	if len(t.Fields) == 0 {
		out.WriteString(", without fields.")
	} else {
		out.WriteString(". Fields in the order of the row:\n")
		for _, field := range t.Fields {
			fmt.Fprintf(&out, "\n- %s", fieldHelp(field))
			for _, sub := range field.Fields {
				fmt.Fprintf(&out, "\n  - %s", fieldHelp(sub))
			}
		}
	}
	// executing, failed and successful name the operation only by its kind
	if slices.Contains([]string{"501", "502", "503"}, t.ID) {
		out.WriteString("\n\nThe platform gives no error when no operation matches. Send executing first,\nand check with \"c8y operations list --device <id>\".")
	}
	if t.Example != "" {
		fmt.Fprintf(&out, "\n\nExample row:\n\n```\n%s\n```", t.Example)
	}
	return out.String()
}

var plainWord = regexp.MustCompile(`^[A-Za-z0-9_./:+-]+$`)

// shellWord quotes a value for a shell
func shellWord(value string) string {
	if plainWord.MatchString(value) {
		return value
	}
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

func csvLine(values []string) string {
	var out strings.Builder
	w := csv.NewWriter(&out)
	_ = w.Write(values)
	w.Flush()
	return strings.TrimSuffix(out.String(), "\n")
}

// exampleFlags are the flags which give the values of the example row
func exampleFlags(t smartrest.Template) []string {
	records, err := smartrest.Parse([]byte(t.Example))
	if err != nil || len(records) != 1 {
		return nil
	}
	values := records[0].Fields
	var args []string
	for i, field := range t.Fields {
		if i >= len(values) {
			break
		}
		name := "--" + field.Name
		switch {
		case field.Type == smartrest.TypeGroup:
			for group := range slices.Chunk(values[i:], max(len(field.Fields), 1)) {
				for len(group) > 1 && group[len(group)-1] == "" {
					group = group[:len(group)-1]
				}
				args = append(args, name, csvLine(group))
			}
		case field.Repeated:
			args = append(args, name, csvLine(values[i:]))
		case values[i] == "":
		case field.Type == smartrest.TypeBoolean:
			args = append(args, name+"="+values[i])
		default:
			args = append(args, name, values[i])
		}
	}
	return args
}

func templateExample(t smartrest.Template, verb, connection string) string {
	line := fmt.Sprintf("$ c8y smartrest %s %s%s", verb, t.Name, connection)
	args := exampleFlags(t)
	for _, arg := range args {
		if !strings.HasPrefix(arg, "--") || strings.Contains(arg, "=") {
			arg = shellWord(arg)
		}
		line += " " + arg
	}
	return line + "\n" + strings.TrimSuffix(t.Description, ".")
}

// hideFromDocs prepares a command of a template of "encode", which needs no
// session and has no page of its own
func hideFromDocs(cmd *cobra.Command) {
	flags.WithOptions(cmd, flags.WithSemanticMethod("GET"))
	cmd.Annotations[docsHidden] = "true"
	cmdutil.DisableAuthCheck(cmd)
	cmdutil.DisableEncryptionCheck(cmd)
}
