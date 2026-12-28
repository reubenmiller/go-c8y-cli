package clisurface

import (
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// CompatLines lists everything of the command tree which a script can depend
// on: one line per command (with its aliases) and one line per flag (with its
// shorthand, type and default). Unlike Walk it includes hidden commands, group
// commands and the common flags. The lines are sorted by their key, the text
// before the first tab.
func CompatLines(root *cobra.Command) []string {
	var lines []string
	var visit func(cmd *cobra.Command)
	visit = func(cmd *cobra.Command) {
		path := cmd.CommandPath()
		switch cmd.Name() {
		case "help", "completion", cobra.ShellCompRequestCmd, cobra.ShellCompNoDescRequestCmd:
			return
		}
		aliases := slices.Clone(cmd.Aliases)
		slices.Sort(aliases)
		lines = append(lines, fmt.Sprintf("%s\taliases=%s hidden=%t runnable=%t", path, strings.Join(aliases, ","), cmd.Hidden, cmd.Runnable()))
		cmd.LocalFlags().VisitAll(func(f *pflag.Flag) {
			if f.Name == "help" {
				return
			}
			defValue := f.DefValue
			if defValue == "" && f.Value.Type() == "stringSlice" {
				defValue = "[]" // an empty list, see c8ystream.ReferenceFlagP
			}
			lines = append(lines, fmt.Sprintf("%s --%s\tshorthand=%s type=%s default=%q noOptDefault=%q hidden=%t",
				path, f.Name, f.Shorthand, f.Value.Type(), defValue, f.NoOptDefVal, f.Hidden))
		})
		for _, child := range cmd.Commands() {
			visit(child)
		}
	}
	visit(root)
	slices.SortFunc(lines, func(a, b string) int {
		ka, _, _ := strings.Cut(a, "\t")
		kb, _, _ := strings.Cut(b, "\t")
		return strings.Compare(ka, kb)
	})
	return lines
}

// CompletedFlags lists the flags of the command tree whose value the shell can
// complete, as "<command> --<flag>". The lines are sorted.
func CompletedFlags(root *cobra.Command) []string {
	var lines []string
	var visit func(cmd *cobra.Command)
	visit = func(cmd *cobra.Command) {
		cmd.LocalFlags().VisitAll(func(f *pflag.Flag) {
			if _, ok := cmd.GetFlagCompletionFunc(f.Name); ok {
				lines = append(lines, cmd.CommandPath()+" --"+f.Name)
			}
		})
		for _, child := range cmd.Commands() {
			visit(child)
		}
	}
	visit(root)
	slices.Sort(lines)
	return lines
}
