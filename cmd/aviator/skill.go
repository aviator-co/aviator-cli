package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/aviator-co/aviator-cli/internal/skills"
	"github.com/aviator-co/aviator-cli/internal/utils/colors"
	"github.com/spf13/cobra"
)

var skillCmd = &cobra.Command{
	Use:   "skill <name>",
	Short: "Point an agent without the Aviator plugin at one of its skills",
	Long: "Print where the named Aviator plugin skill is, for coding agents that don't\n" +
		"have the plugin installed. The skills are downloaded again only when they\n" +
		"changed, and the last downloaded copy is used if the download fails.",
	Args:              cobra.ExactArgs(1),
	PersistentPreRunE: noSetup,
	RunE: func(cmd *cobra.Command, args []string) error {
		name := skills.Name(args[0])
		skill, err := skills.Find(cmd.Context(), name)
		if err != nil {
			return err
		}
		if skill.FetchErr != nil {
			fmt.Fprintf(os.Stderr, "%s couldn't download the current Aviator skills, using an earlier copy: %v\n",
				colors.Warning("warning:"), skill.FetchErr)
		}
		fmt.Printf("The Aviator %s skill is at %s. Read that file in full and follow it as an "+
			"installed skill; its relative links resolve from %s, and $ARGUMENTS in it "+
			"stands for the user's request. Where it names another Aviator skill, such as "+
			"/aviator:decisions or the verify-evidence skill, get it with `aviator skill <name>`.\n",
			name, filepath.Join(skill.Dir, "SKILL.md"), skill.Dir)
		return nil
	},
}
