package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"emperror.dev/errors"
	"github.com/aviator-co/aviator-cli/internal/config"
	"github.com/aviator-co/aviator-cli/internal/update"
	"github.com/aviator-co/aviator-cli/internal/utils/colors"
	"github.com/spf13/cobra"
)

var rootFlags struct {
	Debug bool
}

var rootCmd = &cobra.Command{
	Use:     "aviator",
	Short:   "Aviator CLI — submit and manage verifications",
	Long:    "Aviator CLI — submit and manage verifications\n\nGet started: aviator init",
	Version: config.Version,

	// We handle error and usage printing ourselves.
	SilenceErrors: true,
	SilenceUsage:  true,

	CompletionOptions: cobra.CompletionOptions{
		HiddenDefaultCmd: true,
	},

	PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
		repoConfigDir := discoverRepoConfigDir(cmd.Context())
		if err := config.Load(repoConfigDir); err != nil {
			return errors.Wrap(err, "failed to load configuration")
		}
		return nil
	},
}

func init() {
	rootCmd.SetVersionTemplate("{{.Version}}\n")
	rootCmd.PersistentFlags().BoolVar(
		&rootFlags.Debug, "debug", false, "enable verbose debug logging",
	)
	rootCmd.AddCommand(
		loginCmd,
		logoutCmd,
		verifyCmd,
		cancelCmd,
		showCmd,
		sessionsCmd,
		resultsCmd,
		editCmd,
		dismissCmd,
		scenariosCmd,
		evidenceCmd,
		invariantsCmd,
		attentionCmd,
		hooksCmd,
		initCmd,
		skillCmd,
		upgradeCmd,
		onboardCmd,
		versionCmd,
	)
}

func main() {
	os.Exit(run())
}

func run() int {
	var notices chan string
	if update.Enabled() {
		notices = make(chan string, 1)
		go func() { notices <- update.Notice() }()
	}

	rootCmd.SetArgs(resolveArtifactsCommand(os.Args[1:], os.Stderr))
	err := rootCmd.Execute()
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s %s\n", colors.Failure("error:"), err)
	}
	if notices != nil {
		printUpdateNotice(notices)
	}
	if err != nil {
		return 1
	}
	return 0
}

// printUpdateNotice waits briefly so a cache miss can still land before the process exits.
func printUpdateNotice(notices <-chan string) {
	select {
	case notice := <-notices:
		if notice != "" {
			fmt.Fprintf(os.Stderr, "\n%s\n", colors.Faint(notice))
		}
	case <-time.After(time.Second):
	}
}

// discoverRepoConfigDir best-effort locates a repo-local config dir
// (<git-common-dir>/aviator) so per-repo config can override the global one.
// Returns "" when not inside a git repository.
func discoverRepoConfigDir(ctx context.Context) string {
	out, err := exec.CommandContext(ctx, "git", "rev-parse", "--git-common-dir").Output()
	if err != nil {
		return ""
	}
	dir, err := filepath.Abs(strings.TrimSpace(string(out)))
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "aviator")
}
