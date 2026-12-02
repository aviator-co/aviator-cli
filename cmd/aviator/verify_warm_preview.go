package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"emperror.dev/errors"
	"github.com/aviator-co/aviator-cli/internal/api"
	"github.com/aviator-co/aviator-cli/internal/utils/colors"
)

// The deadline outlasts the backend's 30-minute cap on a preview's setup
// script, plus the sandbox boot ahead of it.
var (
	warmPreviewPollInterval = 3 * time.Second
	warmPreviewTimeout      = 40 * time.Minute
)

func runVerifyWarmPreview(ctx context.Context, runbookNumber int) error {
	client, err := api.NewClient()
	if err != nil {
		return err
	}
	resp, err := client.WarmPreview(ctx, runbookNumber, api.WarmPreviewRequest{
		PreviewConfigName: verifyFlags.Preview,
	})
	if err != nil {
		return unsupportedRouteError(err, "--warm-preview")
	}
	id := formatRunbookID(runbookNumber)
	if resp.Status == "starting" && !verifyFlags.JSON {
		fmt.Fprintf(os.Stderr, "Starting the preview for %s; this can take a few minutes...\n", id)
	}

	resp, err = waitForPreview(ctx, client, runbookNumber, resp)
	if err != nil {
		return err
	}
	switch resp.Status {
	case "running":
	case "failed":
		return errors.Errorf("the preview for %s failed to start: %s", id, deref(resp.Error))
	default:
		return errors.Errorf("the preview for %s stopped before it came up (status %s)", id, resp.Status)
	}

	if running := deref(resp.PreviewConfigName); verifyFlags.Preview != "" && running != verifyFlags.Preview {
		up := "a preview"
		if running != "" {
			up = fmt.Sprintf("a preview of %q", running)
		}
		fmt.Fprintf(os.Stderr, "%s %s was already up, so --preview %q wasn't started\n",
			colors.Warning("warning:"), up, verifyFlags.Preview)
	}
	if verifyFlags.JSON {
		return printJSON(newWarmPreviewJSON(resp))
	}
	fmt.Printf("%s Preview for %s is running: %s\n", colors.Success("✓"), id, deref(resp.PreviewURL))
	if msg := deref(resp.Message); msg != "" {
		fmt.Printf("  %s\n", msg)
	}
	if name := deref(resp.PreviewConfigName); name != "" {
		fmt.Printf("  Preview config: %s\n", name)
	}
	if resp.ExpiresInSeconds != nil {
		fmt.Printf("  Idles out in about %d min; run this again to keep it warm\n",
			max(1, (*resp.ExpiresInSeconds+30)/60))
	}
	fmt.Printf("  Review: %s\n", resp.URL)
	return nil
}

// waitForPreview polls while the preview starts. A failed poll is retried
// until the deadline, since the preview keeps booting either way.
func waitForPreview(
	ctx context.Context, client *api.Client, runbookNumber int, resp *api.SessionPreview,
) (*api.SessionPreview, error) {
	id := formatRunbookID(runbookNumber)
	deadline := time.Now().Add(warmPreviewTimeout)
	var lastErr error
	for resp.Status == "starting" {
		if time.Now().After(deadline) {
			msg := fmt.Sprintf("the preview for %s is still starting after %s", id, warmPreviewTimeout)
			if lastErr != nil {
				msg += fmt.Sprintf(" (last check failed: %v)", lastErr)
			}
			return nil, errors.Errorf("%s; run aviator verify %s --warm-preview again to keep waiting", msg, id)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(warmPreviewPollInterval):
		}
		next, err := client.GetPreview(ctx, runbookNumber)
		if err != nil {
			var ae *api.Error
			if errors.As(err, &ae) && ae.Status < 500 {
				return nil, unsupportedRouteError(err, "--warm-preview")
			}
			lastErr = err
			continue
		}
		resp, lastErr = next, nil
	}
	return resp, nil
}

type warmPreviewJSON struct {
	sessionRef
	PreviewURL        string  `json:"preview_url"`
	ExpiresInSeconds  *int    `json:"expires_in_seconds"`
	PreviewConfigName *string `json:"preview_config_name"`
}

func newWarmPreviewJSON(resp *api.SessionPreview) warmPreviewJSON {
	return warmPreviewJSON{
		sessionRef:        newSessionRef(resp.RunbookNumber, resp.URL),
		PreviewURL:        deref(resp.PreviewURL),
		ExpiresInSeconds:  resp.ExpiresInSeconds,
		PreviewConfigName: resp.PreviewConfigName,
	}
}
