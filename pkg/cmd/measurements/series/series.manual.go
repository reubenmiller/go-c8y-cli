// Package series wires the `c8y measurements series` command.
package series

import (
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/spf13/cobra"
)

// SubCmdSeries is the `measurements series` group command.
type SubCmdSeries struct {
	*subcommand.SubCommand
}

// NewSubCommand builds the `measurements series` group command
func NewSubCommand(f *cmdutil.Factory) *SubCmdSeries {
	ccmd := &SubCmdSeries{}

	cmd := &cobra.Command{
		Use:   "series",
		Short: "Cumulocity measurement series",
		Long:  `Read the values of measurement series, e.g. aggregated per hour or day`,
	}

	cmd.AddCommand(NewListCmd(f).GetCommand())

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}
