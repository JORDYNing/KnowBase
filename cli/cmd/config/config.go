// Package configcmd holds the `gamelib config` command tree.
//
// Currently a single read-only `view` subcommand that prints the resolved
// CLI configuration and its resolution chain. No mutation, no network.
//
// Package name `configcmd` (not `config`) avoids colliding with the
// internal/config package and matches the cmd-subpackage naming pattern.
// The cobra Use: string is "config" — what users type.
package configcmd

import (
	"github.com/spf13/cobra"

	"github.com/JORDYNing/KnowBase/cli/internal/cmdutil"
)

// NewCmd builds the `gamelib config` parent command.
func NewCmd(f *cmdutil.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: "Inspect the CLI's resolved configuration",
	}
	cmd.AddCommand(NewCmdView(f))
	return cmd
}
