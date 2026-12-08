package main

import (
	"fmt"
	"slices"

	"emperror.dev/errors"
	"github.com/aviator-co/aviator-cli/internal/adapter"
	"github.com/aviator-co/aviator-cli/internal/api"
	"github.com/aviator-co/aviator-cli/internal/git"
	"github.com/aviator-co/aviator-cli/internal/utils/colors"
	"github.com/spf13/cobra"
)

var hooksFlags struct {
	Agent  string
	Agents string
	Scope  string
}

var hooksCmd = &cobra.Command{
	Use:   "hooks",
	Short: "Manage the Aviator Verify pre-PR reminder hooks for AI agents",
	Long: "Manage the Aviator Verify pre-PR reminder hooks for AI agents\n\n" +
		"What the hooks do: " + docsHooks + "#what-the-hooks-do\n" +
		"Removing them: " + docsHooks + "#removing-the-hooks",
}

// The tool-use callbacks run inside an agent's loop and need neither config nor
// the repo, so they skip the root command's loading. session-start keeps it: it
// reports whether the user is signed in, which needs the configured host and
// any statically configured token.
var noSetup = func(*cobra.Command, []string) error { return nil }

var hooksSessionStartCmd = &cobra.Command{
	Use:    "session-start",
	Short:  "Emit the standing Verify instruction (invoked by the installed hook)",
	Hidden: true,
	Args:   cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		a, err := resolveAgent()
		if err != nil {
			return err
		}
		refreshSkillsInBackground(cmd.Context(), a)
		return a.EmitSessionStart(cmd.OutOrStdout(), api.HasCredentials())
	},
}

var hooksPostToolUseCmd = &cobra.Command{
	Use:               "post-tool-use",
	Short:             "Emit the post-commit Verify directive and review hint (invoked by the installed hook)",
	Hidden:            true,
	Args:              cobra.NoArgs,
	PersistentPreRunE: noSetup,
	RunE: func(cmd *cobra.Command, _ []string) error {
		a, err := resolveAgent()
		if err != nil {
			return err
		}
		return a.EmitPostToolUse(cmd.InOrStdin(), cmd.OutOrStdout())
	},
}

var hooksPreToolUseCmd = &cobra.Command{
	Use:               "pre-tool-use",
	Short:             "Emit the pre-PR reminder for an agent (invoked by the installed hook)",
	Hidden:            true,
	Args:              cobra.NoArgs,
	PersistentPreRunE: noSetup,
	RunE: func(cmd *cobra.Command, _ []string) error {
		a, err := resolveAgent()
		if err != nil {
			return err
		}
		return a.EmitPreToolUse(cmd.InOrStdin(), cmd.OutOrStdout())
	},
}

// hooksInstallCmd is `aviator init` without the questions.
var hooksInstallCmd = &cobra.Command{
	Use:   "install",
	Short: "Install the pre-PR reminder hooks",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		root, err := git.RepoRoot(cmd.Context())
		if err != nil {
			return err
		}
		if hooksFlags.Scope == "" {
			return errors.New("pass --scope team|self|local")
		}
		scope, err := parseScope(hooksFlags.Scope)
		if err != nil {
			return err
		}
		agents := defaultAgents(scope)
		if hooksFlags.Agents != "" {
			if agents, err = agentsFromFlag(hooksFlags.Agents); err != nil {
				return err
			}
		}
		if len(agents) == 0 {
			fmt.Println("No agents to set up.")
			return nil
		}
		written, err := installAgents(agents, scope, root)
		if err != nil {
			return err
		}
		if _, err := installSkills(cmd.Context(), agents, scope, root); err != nil {
			fmt.Printf("%s Skipped installing the skills: %v\n", colors.Warning("!"), err)
		}
		printScopeNote(scope, written, agents)
		return nil
	},
}

var hooksUninstallCmd = &cobra.Command{
	Use:   "uninstall",
	Short: "Remove the pre-PR reminder hooks",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		root, err := git.RepoRoot(cmd.Context())
		if err != nil {
			return err
		}
		scopes, err := scopesToClear()
		if err != nil {
			return err
		}
		removed := 0
		for _, a := range adapter.All() {
			for _, scope := range scopes {
				path := a.HookFile(scope, root)
				if path == "" {
					continue
				}
				change, err := a.Uninstall(scope, root)
				if err != nil {
					return err
				}
				if change == adapter.ChangeRemoved {
					removed++
					fmt.Printf("%s %s hook removed from %s\n",
						colors.Success("✓"), a.DisplayName(), displayPath(root, path))
				}
			}
		}
		if slices.Contains(scopes, adapter.ScopeSelf) {
			n, err := uninstallSkills()
			if err != nil {
				return err
			}
			removed += n
		}
		if removed == 0 {
			fmt.Println("No Aviator hooks to remove.")
		}
		return nil
	},
}

// uninstallSkills removes the skills init installed, which live in the user's
// own config like self-scope hooks.
func uninstallSkills() (int, error) {
	removed := 0
	seen := map[string]bool{}
	for _, a := range adapter.All() {
		sa, ok := a.(adapter.SkillsAgent)
		if !ok || sa.SkillsDir() == "" || seen[sa.SkillsDir()] {
			continue
		}
		dir := sa.SkillsDir()
		seen[dir] = true
		change, err := adapter.UninstallSkills(dir)
		if err != nil {
			return removed, err
		}
		if change == adapter.ChangeRemoved {
			removed++
			fmt.Printf("%s Aviator skills removed from %s\n", colors.Success("✓"), displayPath("", dir))
		}
	}
	return removed, nil
}

// scopesToClear defaults to every scope, since self scope lives outside the
// repo and a bare uninstall that silently skipped it was the old bug.
func scopesToClear() ([]adapter.Scope, error) {
	if hooksFlags.Scope == "" {
		return []adapter.Scope{adapter.ScopeTeam, adapter.ScopeSelf, adapter.ScopeLocal}, nil
	}
	scope, err := parseScope(hooksFlags.Scope)
	if err != nil {
		return nil, err
	}
	return []adapter.Scope{scope}, nil
}

func resolveAgent() (adapter.Adapter, error) {
	if hooksFlags.Agent == "" {
		return nil, errors.New("--agent is required")
	}
	a := adapter.Find(hooksFlags.Agent)
	if a == nil {
		return nil, errors.Errorf("unknown agent %q", hooksFlags.Agent)
	}
	return a, nil
}

func parseScope(s string) (adapter.Scope, error) {
	switch s {
	case "", "team":
		return adapter.ScopeTeam, nil
	case "self":
		return adapter.ScopeSelf, nil
	case "local":
		return adapter.ScopeLocal, nil
	default:
		return adapter.ScopeTeam, errors.Errorf("unknown scope %q (use team, self or local)", s)
	}
}

func init() {
	for _, c := range []*cobra.Command{hooksSessionStartCmd, hooksPostToolUseCmd, hooksPreToolUseCmd} {
		c.Flags().StringVar(&hooksFlags.Agent, "agent", "", "agent id (e.g. claude)")
	}
	hooksInstallCmd.Flags().StringVar(&hooksFlags.Scope, "scope", "",
		"team (committed to this repo), self (your config, every repo) or local (just you, this repo)")
	hooksInstallCmd.Flags().StringVar(&hooksFlags.Agents, "agents", "",
		"comma-separated agent ids (default: all supported for team, detected otherwise)")
	hooksUninstallCmd.Flags().StringVar(&hooksFlags.Scope, "scope", "",
		"team, self or local; all are cleared if omitted")
	hooksCmd.AddCommand(hooksSessionStartCmd, hooksPostToolUseCmd, hooksPreToolUseCmd,
		hooksInstallCmd, hooksUninstallCmd)
}
