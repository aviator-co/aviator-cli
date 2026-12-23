package adapter

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// runPowerShell runs cmd the way Codex and Cursor do on Windows, with only bin
// on PATH. It skips where PowerShell isn't installed.
func runPowerShell(t *testing.T, cmd, bin, stdin string, env ...string) (string, error) {
	t.Helper()
	pwsh, err := exec.LookPath("pwsh")
	if err != nil {
		t.Skip("pwsh not installed")
	}
	c := exec.CommandContext(t.Context(), pwsh, "-NoProfile", "-Command", cmd)
	c.Env = append([]string{"PATH=" + bin, "HOME=" + t.TempDir()}, env...)
	c.Stdin = strings.NewReader(stdin)
	out, err := c.Output()
	return string(out), err
}

func stubCLI(t *testing.T, script string) string {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "aviator"), []byte("#!/bin/sh\n"+script), 0o755); err != nil { //nolint:gosec // the stub has to be executable
		t.Fatal(err)
	}
	return bin
}

func TestPowerShellSessionStartReportsAMissingCLI(t *testing.T) {
	out, err := runPowerShell(t, powershellCallback("codex", "session-start"), t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	var resp struct {
		HookSpecificOutput struct {
			AdditionalContext string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		t.Fatalf("parse %q: %v", out, err)
	}
	if resp.HookSpecificOutput.AdditionalContext != missingCLIText {
		t.Errorf("additionalContext = %q, want the missing-CLI text", resp.HookSpecificOutput.AdditionalContext)
	}

	out, err = runPowerShell(t, cursorPowerShellCallback("session-start"), t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	var cursor map[string]string
	if err := json.Unmarshal([]byte(out), &cursor); err != nil || cursor["additional_context"] != missingCLIText {
		t.Errorf("cursor printed %q, want the missing-CLI text", out)
	}
}

func TestPowerShellCursorSessionStartReportsAFailedCLI(t *testing.T) {
	bin := stubCLI(t, "echo failed >&2\nexit 1\n")
	out, err := runPowerShell(t, cursorPowerShellCallback("session-start"), bin, "")
	if err != nil {
		t.Fatal(err)
	}
	var resp map[string]string
	if err := json.Unmarshal([]byte(out), &resp); err != nil || resp["additional_context"] != failedCLIText {
		t.Errorf("printed %q, want the failed-CLI text", out)
	}
}

func TestPowerShellToolHooksPassStdinAndNeverFail(t *testing.T) {
	payload := `{"tool_name":"Shell","tool_input":{"command":"gh pr create"}}`
	bin := stubCLI(t, "/bin/cat\n")
	for _, cmd := range []string{powershellCallback("codex", "pre-tool-use"), cursorPowerShellCallback("pre-tool-use")} {
		out, err := runPowerShell(t, cmd, bin, payload)
		if err != nil {
			t.Fatal(err)
		}
		if strings.TrimSpace(out) != payload {
			t.Errorf("%s: the CLI got %q, want the hook's stdin", cmd, out)
		}
	}

	failing := stubCLI(t, "exit 3\n")
	if _, err := runPowerShell(t, powershellCallback("codex", "post-tool-use"), failing, payload); err != nil {
		t.Errorf("a failing CLI failed the hook: %v", err)
	}
	if _, err := runPowerShell(t, powershellCallback("codex", "post-tool-use"), t.TempDir(), payload); err != nil {
		t.Errorf("a missing CLI failed the hook: %v", err)
	}
}

func TestPowerShellCursorHooksRunFromTheProject(t *testing.T) {
	project := t.TempDir()
	bin := stubCLI(t, "pwd\n")
	out, err := runPowerShell(t, cursorPowerShellCallback("session-start"), bin, "", "CURSOR_PROJECT_DIR="+project)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := filepath.EvalSymlinks(strings.TrimSpace(out)); got != mustEval(t, project) {
		t.Errorf("ran in %q, want %q", out, project)
	}
}

func mustEval(t *testing.T, path string) string {
	t.Helper()
	p, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCodexInstallAddsTheWindowsCommandToAnOlderHook(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hooks.json")
	old, err := marshalIndent(map[string]any{"hooks": map[string]any{"SessionStart": []matcherGroup{{
		Hooks: []cmdHook{{Type: "command", Command: callbackCommand("codex", "session-start")}},
	}}}}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, old, 0o600); err != nil {
		t.Fatal(err)
	}
	codex := settingsLayout("codex", true)
	if change, err := codex.install(path); err != nil || change != ChangeUpdated {
		t.Fatalf("install = %v, %v, want ChangeUpdated", change, err)
	}
	if data, _ := os.ReadFile(path); strings.Contains(string(data), `","commandWindows"`) {
		t.Errorf("commandWindows isn't laid out like the entry's other keys:\n%s", data)
	}
	hook := hooksOf(groupsFor(t, path, "SessionStart")[0])[0].(map[string]any)
	if hook["commandWindows"] != powershellCallback("codex", "session-start") {
		t.Errorf("commandWindows = %v, want the PowerShell callback", hook["commandWindows"])
	}
	if change, err := codex.install(path); err != nil || change != ChangeNone {
		t.Errorf("reinstall = %v, %v, want ChangeNone", change, err)
	}
}
