package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"emperror.dev/errors"
	"github.com/aviator-co/aviator-cli/internal/api"
	"github.com/aviator-co/aviator-cli/internal/config"
	"github.com/aviator-co/aviator-cli/internal/git"
	"github.com/aviator-co/aviator-cli/internal/skills"
	"github.com/aviator-co/aviator-cli/internal/utils/colors"
	"github.com/spf13/cobra"
)

var onboardRoles = []string{"author", "reviewer"}

var onboardCmd = &cobra.Command{
	Use:   "onboard <author|reviewer> [request]",
	Short: "Print a walkthrough of Verify for your coding agent to take you through",
	Long: "Print a walkthrough of Verify for a coding agent to follow with you, from\n" +
		"your first review as an author or as a reviewer, with what it found about\n" +
		"this machine and repository first. Ask your agent to run it; anything after\n" +
		"the role is passed on as your request, such as a PR to start from.",
	Example: "  aviator onboard author\n" +
		"  aviator onboard reviewer 1234",
	Hidden: true,
	Args:   cobra.ArbitraryArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 || !slices.Contains(onboardRoles, args[0]) {
			return errors.Errorf("name a walkthrough: `aviator onboard author` for your first review "+
				"of your own change, or `aviator onboard reviewer` for reviewing a teammate's (one of: %s)",
				strings.Join(onboardRoles, ", "))
		}
		role := args[0]
		w, err := skills.FindWalkthrough(cmd.Context(), role)
		if err != nil {
			return err
		}
		if w.FetchErr != nil {
			fmt.Fprintf(os.Stderr, "%s couldn't download the current walkthrough, using an earlier copy: %v\n",
				colors.Warning("warning:"), w.FetchErr)
		}
		body, err := os.ReadFile(w.Path)
		if err != nil {
			return errors.WithStack(err)
		}
		facts := gatherOnboardFacts(cmd.Context(), role)
		return printOnboard(cmd.OutOrStdout(), role, facts, strings.Join(args[1:], " "), string(body))
	},
}

func printOnboard(out io.Writer, role string, facts []string, request, walkthrough string) error {
	var b strings.Builder
	fmt.Fprintf(&b, "This is Aviator's %s onboarding walkthrough, which the user asked you to run. "+
		"Follow it with them for the rest of this session.\n\n", role)
	b.WriteString("What `aviator onboard` found:\n")
	for _, f := range facts {
		fmt.Fprintf(&b, "- %s\n", f)
	}
	if request != "" {
		fmt.Fprintf(&b, "\nThe user's request: %s\n", request)
	}
	b.WriteString("\n---\n\n")
	b.WriteString(walkthrough)
	_, err := io.WriteString(out, b.String())
	return errors.WithStack(err)
}

// gatherOnboardFacts reports what the walkthrough's setup step checks. A check
// that can't run says so rather than failing the command, since the agent can
// look for itself.
func gatherOnboardFacts(ctx context.Context, role string) []string {
	var facts []string
	host := config.Av.Aviator.APIHost

	login, err := ghOutput(ctx, "api", "user", "--jq", ".login")
	if err != nil {
		facts = append(facts, "GitHub CLI: not signed in or not installed ("+err.Error()+"). "+
			"The user needs `gh` signed in: `gh auth login`.")
	} else {
		facts = append(facts, "GitHub CLI: signed in as "+login+".")
	}

	repoName, repoErr := ghOutput(ctx, "repo", "view", "--json", "nameWithOwner", "--jq", ".nameWithOwner")
	if repoErr != nil {
		facts = append(facts, "Repository: couldn't tell ("+repoErr.Error()+").")
	} else {
		facts = append(facts, "Repository: "+repoName+", the repo PRs open against by `gh`'s reckoning.")
	}

	if role == "author" {
		if root, err := git.RepoRoot(ctx); err == nil {
			facts = append(facts, previewFact(root))
		}
	}

	var client *api.Client
	err = api.CheckSignIn(ctx)
	if err == nil {
		client, err = api.NewClient()
	}
	switch {
	case needsSignIn(err):
		return append(facts, "Aviator: not signed in to "+host+". The user needs to run `aviator login`.")
	case err != nil:
		return append(facts, "Aviator: couldn't check the sign-in to "+host+" ("+err.Error()+").")
	}

	switch role {
	case "author":
		if repoErr != nil {
			return append(facts, "Aviator: credentials found for "+host+". Not checked against the server, "+
				"since the repository is unknown.")
		}
		repo, err := parseRepo(repoName)
		if err != nil {
			return append(facts, "Aviator: credentials found for "+host+".")
		}
		if _, _, err := client.ListSessions(ctx, api.ListSessionsParams{Repository: repo, Limit: 1}); err != nil {
			if strings.Contains(err.Error(), "Repository not found") {
				return append(facts, "Aviator: signed in to "+host+", but "+repoName+" isn't connected to Aviator yet.")
			}
			return append(facts, "Aviator: signed in to "+host+", but checking "+repoName+" failed ("+err.Error()+").")
		}
		return append(facts, "Aviator: signed in to "+host+", and "+repoName+" is connected.")
	default:
		inbox, err := client.GetInbox(ctx, []string{"needs-review"}, 1)
		if err != nil {
			return append(facts, "Aviator: credentials found for "+host+", but reading the inbox failed ("+
				err.Error()+").")
		}
		facts = append(facts, "Aviator: signed in to "+host+".")
		for _, s := range inbox.Sections {
			if s.Name == "needs-review" {
				return append(facts, fmt.Sprintf("Waiting on the user's review: %d pull requests.", s.Count))
			}
		}
		return facts
	}
}

func previewFact(root string) string {
	docs, _ := filepath.Glob(filepath.Join(root, ".aviator", "verify", "skills", "*.md"))
	if len(docs) == 0 {
		return "Preview docs: none in .aviator/verify/skills/, so this repo likely has no Verify preview."
	}
	var names []string
	for _, d := range docs {
		names = append(names, filepath.Base(d))
	}
	return "Preview docs: " + strings.Join(names, ", ") + " in .aviator/verify/skills/."
}

func ghOutput(ctx context.Context, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "gh", args...).Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && len(ee.Stderr) > 0 {
			return "", errors.New(strings.TrimSpace(string(ee.Stderr)))
		}
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}
