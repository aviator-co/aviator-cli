package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"charm.land/huh/v2"
	"emperror.dev/errors"
	"github.com/aviator-co/aviator-cli/internal/adapter"
	"github.com/aviator-co/aviator-cli/internal/api"
	"github.com/aviator-co/aviator-cli/internal/auth"
	"github.com/aviator-co/aviator-cli/internal/git"
	"github.com/aviator-co/aviator-cli/internal/utils/colors"
	"github.com/mattn/go-isatty"
	"github.com/spf13/cobra"
)

const pluginRepo = "https://github.com/aviator-co/agent-plugins"

const setupBranch = "aviator-setup"

var errNotInRepo = errors.Sentinel(
	"--scope team and --scope local set up a git repository, so run `aviator init` from inside one")

var initFlags struct {
	Scope  string
	Agents string
	Yes    bool
}

var initCmd = &cobra.Command{
	Use:   "init",
	Short: "Set up your AI agents to capture intent for Aviator Verify before a PR",
	Long: "Set up AI coding agents to capture a change's intent and acceptance\n" +
		"criteria for Aviator Verify as you open a PR. Signs you in first if you\n" +
		"need to.\n\n" +
		"Writes your own agent config, covering every repository on this machine\n" +
		"and leaving the working tree untouched. --scope team writes it into this\n" +
		"repository instead, so committing it sets up your team too. --scope local\n" +
		"writes your own config in just this repository.\n\n" +
		"Re-run any time to add agents, update, or reconcile.\n\n" +
		"Which scope to use: " + docsHooks + "#who-the-setup-covers",
	Args: cobra.NoArgs,
	RunE: runInit,
}

func runInit(cmd *cobra.Command, _ []string) error {
	scope, err := parseScope(initFlags.Scope)
	if err != nil {
		return err
	}
	root, err := git.RepoRoot(cmd.Context())
	if err != nil && scope != adapter.ScopeSelf {
		return errNotInRepo
	}

	agents, err := gatherChoices(scope)
	if err != nil {
		if errors.Is(err, huh.ErrUserAborted) {
			fmt.Println("Cancelled — nothing changed.")
			return nil
		}
		return err
	}
	if len(agents) == 0 {
		fmt.Println("Found no supported agent on this machine. Name yours with --agents, such as --agents=claude.")
		return nil
	}

	signedOut := signInIfNeeded(cmd.Context(), interactive(), runLogin)

	fmt.Println()
	written, err := installAgents(agents, scope, root)
	if err != nil {
		return err
	}

	if scope == adapter.ScopeTeam {
		printCommitSteps(written, agents)
		printPluginNote()
	} else {
		printScopeNote(scope, written, agents)
	}
	if signedOut {
		printAuthNote()
	} else {
		printNextStep(agents)
	}
	return nil
}

// installAgents writes each agent's hook and reports the files it changed.
func installAgents(agents []adapter.Adapter, scope adapter.Scope, root string) ([]string, error) {
	var written []string
	for _, a := range agents {
		path := a.HookFile(scope, root)
		if path == "" {
			fmt.Printf("%s %s — nowhere to put its hook at this scope, skipped\n",
				colors.Warning("!"), a.DisplayName())
			continue
		}
		change, err := a.Install(scope, root)
		if err != nil {
			return nil, err
		}
		if change != adapter.ChangeNone {
			written = append(written, displayPath(root, path))
		}
		fmt.Printf("%s %s hook — %s%s\n",
			colors.Success("✓"), a.DisplayName(), displayPath(root, path), changeNote(change))
		if note := a.SetupNote(scope); note != "" {
			fmt.Printf("  %s %s\n", colors.Faint("·"), note)
		}
	}
	return written, nil
}

// gatherChoices resolves which agents to set up. Nothing has been written yet,
// so an abort here costs nothing.
func gatherChoices(scope adapter.Scope) ([]adapter.Adapter, error) {
	ask := interactive() && !initFlags.Yes
	if ask {
		fmt.Println("\nAviator Verify checks that your PRs do what they intend. This sets up your")
		fmt.Println("coding agents to capture that intent as you open a PR.")
	}

	if initFlags.Agents != "" {
		return agentsFromFlag(initFlags.Agents)
	}
	if !ask {
		return defaultAgents(scope), nil
	}
	return askAgents(scope)
}

// signInIfNeeded reports whether the user still has to sign in. A failed
// sign-in only warns, since the setup itself still works.
func signInIfNeeded(ctx context.Context, terminal bool, login func(context.Context) error) bool {
	err := api.CheckSignIn(ctx)
	switch {
	case err == nil:
		return false
	case !needsSignIn(err):
		fmt.Printf("%s couldn't check your sign-in: %v\n", colors.Warning("!"), err)
		return false
	case !terminal:
		return true
	}
	if errors.Is(err, auth.ErrSessionExpired) {
		fmt.Println("\nYour Aviator session expired. Sign in again in the browser.")
	} else {
		fmt.Println("\nNo Aviator account yet? Sign up in the browser.")
	}
	if err := login(ctx); err != nil {
		fmt.Printf("%s sign-in failed: %v\n", colors.Warning("!"), err)
		return true
	}
	return false
}

func needsSignIn(err error) bool {
	return errors.Is(err, api.ErrNoAPIToken) || errors.Is(err, auth.ErrSessionExpired)
}

func askAgents(scope adapter.Scope) ([]adapter.Adapter, error) {
	here := map[string]bool{}
	for _, a := range adapter.Detected() {
		here[a.ID()] = true
	}
	all := adapter.All()
	byID := make(map[string]adapter.Adapter, len(all))
	opts := make([]huh.Option[string], 0, len(all))
	for _, a := range all {
		byID[a.ID()] = a
		label := a.DisplayName()
		if !here[a.ID()] {
			label += " (not on this machine)"
		}
		opts = append(opts, huh.NewOption(label, a.ID()).
			Selected(scope == adapter.ScopeTeam || here[a.ID()]))
	}

	desc := "This adds hooks to the repository. Select all agents that are used here."
	if scope != adapter.ScopeTeam {
		desc = "Detected on this machine"
	}

	var selected []string
	err := huh.NewMultiSelect[string]().
		Title("Set up which agents?").
		Description(desc).
		Options(opts...).
		// TODO: drop once huh ships charmbracelet/huh#831; unsized it hides the options.
		Height(len(opts) + 3).
		Filterable(false).
		Validate(func(s []string) error {
			if len(s) == 0 {
				return errors.New("select at least one agent")
			}
			return nil
		}).
		Value(&selected).
		Run()
	if err != nil {
		return nil, err
	}

	agents := make([]adapter.Adapter, 0, len(selected))
	for _, id := range selected {
		agents = append(agents, byID[id])
	}
	return agents, nil
}

// defaultAgents covers every supported agent for team scope, since what's
// installed on this machine says nothing about what teammates run.
func defaultAgents(scope adapter.Scope) []adapter.Adapter {
	if scope == adapter.ScopeTeam {
		return adapter.All()
	}
	return adapter.Detected()
}

func agentsFromFlag(list string) ([]adapter.Adapter, error) {
	var out []adapter.Adapter
	for id := range strings.SplitSeq(list, ",") {
		a := adapter.Find(strings.TrimSpace(id))
		if a == nil {
			return nil, errors.Errorf("unknown agent %q", id)
		}
		out = append(out, a)
	}
	return out, nil
}

func changeNote(c adapter.Change) string {
	switch c {
	case adapter.ChangeUpdated:
		return " " + colors.Faint("(updated)")
	case adapter.ChangeNone:
		return " " + colors.Faint("(already set up)")
	case adapter.ChangeAdded, adapter.ChangeRemoved:
		return ""
	}
	return ""
}

func printScopeNote(scope adapter.Scope, written []string, agents []adapter.Adapter) {
	if len(written) == 0 {
		return
	}
	switch scope {
	case adapter.ScopeSelf:
		fmt.Println("  Covers every repository on this machine. For your whole team: aviator init --scope team")
		return
	case adapter.ScopeLocal:
		fmt.Println("\nSet up for you in this repo only. Don't commit it.")
		return
	case adapter.ScopeTeam:
	}
	fmt.Printf("\nNew files in your repo: %s\n", strings.Join(written, ", "))
	fmt.Println("Commit them to share the setup with your team.")
	printTeammateNote(agents)
}

func printCommitSteps(written []string, agents []adapter.Adapter) {
	if len(written) == 0 {
		return
	}
	fmt.Println("\nCommit these so your team gets the setup:")
	fmt.Printf("\n  git switch -c %s\n", setupBranch)
	fmt.Printf("  git add %s\n", strings.Join(written, " "))
	fmt.Printf("  git commit -m %q\n", "set up aviator verify hooks")
	fmt.Printf("  git push -u origin %s\n", setupBranch)
	fmt.Println("\nThen open a PR.")
	printTeammateNote(agents)
}

// printTeammateNote covers what each teammate has to do for themselves. A
// SetupNote is one of those: the agents store hook trust per user, so committing
// the hook doesn't carry it.
func printTeammateNote(agents []adapter.Adapter) {
	fmt.Printf("\n%s Teammates each need the aviator CLI and a sign-in of their own — "+
		"without\n", colors.Faint("·"))
	fmt.Printf("  the CLI on their PATH the hook does nothing at all:\n")
	fmt.Printf("    install it: %s\n", docsSetup)
	fmt.Printf("    aviator login\n")
	for _, a := range agents {
		if note := a.SetupNote(adapter.ScopeTeam); note != "" {
			fmt.Printf("\n%s Everyone using %s, not just you:\n",
				colors.Faint("·"), a.DisplayName())
			fmt.Printf("    %s\n", note)
		}
	}
}

func printNextStep(agents []adapter.Adapter) {
	restart, ask := "your coding agents", "one"
	if len(agents) == 1 {
		restart, ask = agents[0].DisplayName(), "it"
	}
	fmt.Printf("\nNext: restart %s in your repository, then ask %s:\n", restart, ask)
	fmt.Println("  Run `aviator onboard author` and walk me through my first review")
}

func printPluginNote() {
	fmt.Printf("\n%s /verify-submit works without the Aviator agent plugin, through\n",
		colors.Faint("·"))
	fmt.Printf("  `aviator skill verify-submit`. The plugin is optional: %s\n", pluginRepo)
}

func printAuthNote() {
	fmt.Printf("\n%s Not signed in yet. Run the same command again in a terminal, "+
		"or set AVIATOR_API_TOKEN.\n", colors.Warning("!"))
}

func interactive() bool {
	return isatty.IsTerminal(os.Stdin.Fd()) && isatty.IsTerminal(os.Stdout.Fd())
}

// displayPath shows a repo path relative, and anything else ~-abbreviated.
func displayPath(root, path string) string {
	if rel, err := filepath.Rel(root, path); err == nil && !strings.HasPrefix(rel, "..") {
		return rel
	}
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(path, home) {
		return "~" + strings.TrimPrefix(path, home)
	}
	return path
}

func init() {
	initCmd.Flags().StringVar(&initFlags.Scope, "scope", "self",
		"self (your config, every repo), team (committed to this repo) or local (just you, this repo)")
	initCmd.Flags().StringVar(&initFlags.Agents, "agents", "",
		"comma-separated agent ids (default: all supported for team, detected otherwise)")
	initCmd.Flags().BoolVar(&initFlags.Yes, "yes", false,
		"skip the questions; in a terminal, still opens your browser if you need to sign in")
}
