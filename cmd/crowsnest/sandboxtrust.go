package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/jclement/crowsnest/internal/agenttrust"
	"github.com/jclement/crowsnest/internal/sandbox"
)

// newSandboxTrustChildCommand records Claude's trust for a folder in the Claude config of the
// machine it runs on. crowsnest runs it inside a project's VM, with the Linux binary, for a job's
// clone, and only when the user's own host Claude config already trusts the project's repository
// (DESIGN.md 25.3): the trust the user gave on the host, carried to the job's copy, as a host
// worktree inherits its checkout's.
func newSandboxTrustChildCommand() *cobra.Command {
	return &cobra.Command{
		Use:    "sandbox-trust <dir>",
		Short:  "Trust a sandboxed job's clone in the VM's Claude config (crowsnest runs this inside a sandbox)",
		Hidden: true,
		Args:   cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			home, err := os.UserHomeDir()
			if err != nil {
				return err
			}
			for _, result := range agenttrust.Trust(agenttrust.DefaultPaths(home, os.Getenv), args, false) {
				if result.Agent != "claude" {
					continue
				}
				if result.Status == agenttrust.StatusFailed {
					return fmt.Errorf("trusting %s: %s", args[0], result.Detail)
				}
				_, _ = fmt.Fprintln(cmd.OutOrStdout(), result.Status)
			}
			return nil
		},
	}
}

// newSandboxManifestChildCommand prints sandbox.Manifest of a folder. crowsnest runs it inside a
// project's VM, with the Linux binary, on a check copy it wrote, and compares it with its own
// (DESIGN.md 25.5).
func newSandboxManifestChildCommand() *cobra.Command {
	return &cobra.Command{
		Use:    "sandbox-manifest <dir>",
		Short:  "Print the digest of a check copy (crowsnest runs this inside a sandbox)",
		Hidden: true,
		Args:   cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			digest, err := sandbox.Manifest(args[0])
			if err != nil {
				return err
			}
			_, _ = fmt.Fprintln(cmd.OutOrStdout(), digest)
			return nil
		},
	}
}
