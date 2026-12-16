package main

import (
	"fmt"

	"github.com/aviator-co/aviator-cli/internal/api"
	"github.com/aviator-co/aviator-cli/internal/utils/colors"
	"github.com/spf13/cobra"
)

var cancelFlags struct {
	JSON bool
}

var cancelCmd = &cobra.Command{
	Use:   "cancel <id>",
	Short: "Cancel the verification run in progress on a review (e.g. aviator cancel r/123)",
	Long: "Cancel the verification run in progress on a review, the same as the\n" +
		"Cancel button in the web app. The run stops at its next checkpoint and\n" +
		"its preview environment is freed. Start a new one with `aviator verify r/<number>`.",
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		runbookNumber, err := parseRunbookID(args[0])
		if err != nil {
			return err
		}
		client, err := api.NewClient()
		if err != nil {
			return err
		}
		resp, err := client.CancelVerifyRun(cmd.Context(), runbookNumber)
		if err != nil {
			return err
		}
		if cancelFlags.JSON {
			return printJSON(cancelJSON{
				sessionRef: newSessionRef(resp.RunbookNumber, resp.URL),
				RunID:      resp.RunID,
				RunStatus:  resp.RunStatus,
			})
		}
		fmt.Printf("%s Verification run %d cancelled on %s\n",
			colors.Success("✓"), resp.RunID, formatRunbookID(resp.RunbookNumber))
		fmt.Printf("  URL: %s\n", resp.URL)
		return nil
	},
}

type cancelJSON struct {
	sessionRef
	RunID     int    `json:"run_id"`
	RunStatus string `json:"run_status"`
}

func init() {
	cancelCmd.Flags().BoolVar(&cancelFlags.JSON, "json", false, "print the result as a single JSON object instead of the human summary")
}
