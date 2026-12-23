package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/aviator-co/aviator-cli/internal/adapter"
	"github.com/aviator-co/aviator-cli/internal/config"
	"github.com/spf13/cobra"
	"github.com/zalando/go-keyring"
)

func isolateHooks(t *testing.T) (repo string) {
	t.Helper()
	keyring.MockInit()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("LocalAppData", t.TempDir())
	t.Setenv("CURSOR_VERSION", "")
	hooksFlags.Agent = "codex"
	t.Cleanup(func() { hooksFlags.Agent = "" })
	t.Setenv("AVIATOR_NO_UPDATE_NOTIFIER", "1")
	previous := config.Av.Aviator
	t.Cleanup(func() { config.Av.Aviator = previous })
	config.Av.Aviator.APIToken = "token"

	repo = t.TempDir()
	if out, err := exec.CommandContext(t.Context(), "git", "init", "-q", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	t.Chdir(repo)
	return repo
}

func runHook(t *testing.T, source *cobra.Command, payload string) string {
	t.Helper()
	cmd := &cobra.Command{Use: source.Use, RunE: source.RunE}
	cmd.SetContext(context.Background())
	cmd.SetIn(strings.NewReader(payload))
	var out bytes.Buffer
	cmd.SetOut(&out)
	if err := cmd.RunE(cmd, nil); err != nil {
		t.Error(err)
	}
	return out.String()
}

func TestTwoCopiesOfAHookRemindOnce(t *testing.T) {
	isolateHooks(t)
	for name, tc := range map[string]struct {
		cmd     *cobra.Command
		payload string
	}{
		"session start": {hooksSessionStartCmd, `{"session_id":"s","source":"startup"}`},
		"commit":        {hooksPostToolUseCmd, `{"tool_use_id":"1","tool_name":"Bash","tool_input":{"command":"git commit -m x"}}`},
		"PR":            {hooksPreToolUseCmd, `{"tool_use_id":"2","tool_name":"Bash","tool_input":{"command":"gh pr create"}}`},
	} {
		t.Run(name, func(t *testing.T) {
			var wg sync.WaitGroup
			outs := make([]string, 2)
			for i := range outs {
				wg.Go(func() { outs[i] = runHook(t, tc.cmd, tc.payload) })
			}
			wg.Wait()
			if (outs[0] == "") == (outs[1] == "") {
				t.Errorf("want exactly one reminder, got %q and %q", outs[0], outs[1])
			}
			if next := strings.Replace(tc.payload, `{"`, `{"next":1,"`, 1); runHook(t, tc.cmd, next) == "" {
				t.Error("the next event got no reminder")
			}
		})
	}
}

func TestHookSpeaksWhenItCannotTellIfItIsARepeat(t *testing.T) {
	isolateHooks(t)
	for range 2 {
		if runHook(t, hooksSessionStartCmd, "") == "" {
			t.Error("no reminder without a payload")
		}
	}

	notADir := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(notADir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", notADir)
	t.Setenv("XDG_CACHE_HOME", notADir)
	t.Setenv("LocalAppData", notADir)
	for range 2 {
		if runHook(t, hooksSessionStartCmd, `{"session_id":"s"}`) == "" {
			t.Error("no reminder with an unusable cache directory")
		}
	}
}

func TestSessionStartClaimsTheRepoOnlyWhenItHasOurHooks(t *testing.T) {
	repo := isolateHooks(t)
	if out := runHook(t, hooksSessionStartCmd, ""); !strings.Contains(out, "this repository may not be on it") {
		t.Errorf("unhooked repo: %s", out)
	}
	if _, err := adapter.Find("claude").Install(adapter.ScopeTeam, repo); err != nil {
		t.Fatal(err)
	}
	if out := runHook(t, hooksSessionStartCmd, ""); !strings.Contains(out, "This repository uses Aviator Verify") {
		t.Errorf("repo with another agent's hooks: %s", out)
	}
}
