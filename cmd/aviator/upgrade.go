package main

import (
	"fmt"

	"emperror.dev/errors"
	"github.com/aviator-co/aviator-cli/internal/config"
	"github.com/aviator-co/aviator-cli/internal/update"
	"github.com/spf13/cobra"
)

var upgradeCmd = &cobra.Command{
	Use:               "upgrade",
	Aliases:           []string{"update"},
	Short:             "Upgrade aviator to the latest release",
	Long:              "Upgrade aviator to the latest release, or on a nightly to the newest nightly, by re-running the install script it was installed with.\nAny other install says which command upgrades it.",
	Args:              cobra.NoArgs,
	PersistentPreRunE: noSetup,
	RunE: func(cmd *cobra.Command, _ []string) error {
		latest, upToDate := update.Check()
		if upToDate {
			fmt.Fprintf(cmd.OutOrStdout(), "aviator is already on the latest release (%s)\n", config.Version)
			return nil
		}
		if !update.ScriptInstalled() {
			return errors.Errorf("aviator upgrade only upgrades an install script's install: %s", update.Hint())
		}
		return errors.Wrap(update.RunInstallScript(cmd.Context(), latest), "install script failed")
	},
}
