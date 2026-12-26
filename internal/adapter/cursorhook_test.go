package adapter

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func cursorHooksPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), ".cursor", "hooks.json")
}

func cursorEntries(t *testing.T, path, event string) []map[string]any {
	t.Helper()
	hooks, ok := readJSON(t, path)["hooks"].(map[string]any)
	if !ok {
		t.Fatalf("%s has no hooks object", path)
	}
	list, _ := hooks[event].([]any)
	out := make([]map[string]any, 0, len(list))
	for _, e := range list {
		out = append(out, e.(map[string]any))
	}
	return out
}

func TestCursorInstallWritesVersionAndEveryEvent(t *testing.T) {
	path := cursorHooksPath(t)
	change, err := cursorLayout.install(path)
	if err != nil || change != ChangeAdded {
		t.Fatalf("install = %v, %v; want added", change, err)
	}
	if v := readJSON(t, path)["version"]; v != float64(1) {
		t.Errorf("version = %v, want 1", v)
	}
	for _, ev := range cursorEvents {
		entries := cursorEntries(t, path, ev.name)
		if len(entries) != 1 {
			t.Fatalf("%s has %d entries, want 1", ev.name, len(entries))
		}
		if m, _ := entries[0]["matcher"].(string); m != ev.matcher {
			t.Errorf("%s matcher = %q, want %q", ev.name, m, ev.matcher)
		}
		if c := entries[0]["command"].(string); !strings.Contains(c, "aviator hooks "+ev.subcommand+" --agent=cursor") {
			t.Errorf("%s command = %q", ev.name, c)
		}
	}

	change, err = cursorLayout.install(path)
	if err != nil || change != ChangeNone {
		t.Fatalf("second install = %v, %v; want no change", change, err)
	}
}

func TestCursorInstallThenUninstallRestoresTheFile(t *testing.T) {
	path := cursorHooksPath(t)
	original := `{
  "version": 1,
  "hooks": {
    "afterFileEdit": [{ "command": "./format.sh" }],
    "preToolUse": [{ "command": "./guard.sh", "matcher": "Shell" }]
  }
}
`
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	if change, err := cursorLayout.install(path); err != nil || change != ChangeAdded {
		t.Fatalf("install = %v, %v; want added", change, err)
	}
	if got := cursorEntries(t, path, "preToolUse"); len(got) != 2 || got[0]["command"] != "./guard.sh" {
		t.Fatalf("preToolUse = %v, want the user's guard first, then ours", got)
	}
	if change, err := cursorLayout.uninstall(path); err != nil || change != ChangeRemoved {
		t.Fatalf("uninstall = %v, %v; want removed", change, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != original {
		t.Errorf("uninstall left\n%s\nwant\n%s", data, original)
	}
}

func TestCursorUninstallRemovesAFileItCreated(t *testing.T) {
	path := cursorHooksPath(t)
	if _, err := cursorLayout.install(path); err != nil {
		t.Fatal(err)
	}
	if _, err := cursorLayout.uninstall(path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("hooks.json still exists after uninstall: %v", err)
	}
}

func TestCursorInstallReplacesAWrongMatcher(t *testing.T) {
	path := cursorHooksPath(t)
	stale := `{"version": 1, "hooks": {"preToolUse": [{"command": "aviator hooks pre-tool-use --agent=cursor", "matcher": "Bash"}]}}`
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(stale), 0o600); err != nil {
		t.Fatal(err)
	}
	if change, err := cursorLayout.install(path); err != nil || change != ChangeUpdated {
		t.Fatalf("install = %v, %v; want updated", change, err)
	}
	entries := cursorEntries(t, path, "preToolUse")
	if len(entries) != 1 || entries[0]["matcher"] != cursorEvents[2].matcher {
		t.Errorf("preToolUse = %v, want one entry with our matcher", entries)
	}
}

func cursorOutput(t *testing.T, emit func(*bytes.Buffer) error) string {
	t.Helper()
	var out bytes.Buffer
	if err := emit(&out); err != nil {
		t.Fatal(err)
	}
	if out.Len() == 0 {
		return ""
	}
	var resp map[string]string
	if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
		t.Fatalf("parse %q: %v", out.String(), err)
	}
	return resp["additional_context"]
}

func TestCursorEmitsOnItsShellTool(t *testing.T) {
	a := cursorAgent{}
	pre := func(payload string) string {
		return cursorOutput(t, func(b *bytes.Buffer) error { return a.EmitPreToolUse(strings.NewReader(payload), b) })
	}
	post := func(payload string) string {
		return cursorOutput(t, func(b *bytes.Buffer) error { return a.EmitPostToolUse(strings.NewReader(payload), b) })
	}

	if got := pre(`{"tool_name":"Shell","tool_input":{"command":"gh pr create"}}`); got != reminderText {
		t.Errorf("PR command: got %q, want the reminder", got)
	}
	if got := pre(`{"tool_name":"Bash","tool_input":{"command":"gh pr create"}}`); got != "" {
		t.Errorf("Claude's tool name: got %q, want nothing", got)
	}
	if got := pre(`{"tool_name":"Shell","tool_input":{"command":"go test ./..."}}`); got != "" {
		t.Errorf("unrelated command: got %q, want nothing", got)
	}
	if got := pre(`{"tool_name":"MCP:create_pull_request","tool_input":{}}`); got != reminderText {
		t.Errorf("GitHub MCP PR tool: got %q, want the reminder", got)
	}
	if got := post(`{"tool_name":"Shell","tool_input":{"command":"git commit -m x"}}`); got != commitOrPushText+recordAfterCommitText {
		t.Errorf("commit: got %q, want the criteria question", got)
	}
}

func TestCursorSessionStartFallbackIsValidJSON(t *testing.T) {
	cmd := cursorCallback("session-start")
	sh := exec.CommandContext(t.Context(), "/bin/sh", "-c", cmd)
	sh.Env = []string{"PATH=/nonexistent"}
	out, err := sh.Output()
	if err != nil {
		t.Fatal(err)
	}
	var resp map[string]string
	if err := json.Unmarshal(out, &resp); err != nil {
		t.Fatalf("parse %q: %v", out, err)
	}
	if resp["additional_context"] != missingCLIText {
		t.Errorf("additional_context = %q, want the missing-CLI text", resp["additional_context"])
	}
}

func TestCursorSessionStartReportsAnOutdatedCLI(t *testing.T) {
	bin := t.TempDir()
	fake := "#!/bin/sh\necho 'error: unknown agent \"cursor\"' >&2\nexit 1\n"
	if err := os.WriteFile(filepath.Join(bin, "aviator"), []byte(fake), 0o755); err != nil { //nolint:gosec // the stub has to be executable
		t.Fatal(err)
	}
	cmd := cursorCallback("session-start")
	sh := exec.CommandContext(t.Context(), "/bin/sh", "-c", cmd)
	sh.Env = []string{"PATH=" + bin + ":/usr/bin:/bin"}
	out, err := sh.Output()
	if err != nil {
		t.Fatal(err)
	}
	var resp map[string]string
	if err := json.Unmarshal(out, &resp); err != nil {
		t.Fatalf("parse %q: %v", out, err)
	}
	if resp["additional_context"] != failedCLIText {
		t.Errorf("additional_context = %q, want the update text", resp["additional_context"])
	}
}

func TestCursorInstallEditsAnOutdatedEntryInPlace(t *testing.T) {
	path := cursorHooksPath(t)
	old := `{
  "version": 1,
  "hooks": {
    "preToolUse": [
      { "command": "./guard.sh" },
      { "command": "aviator hooks pre-tool-use --agent=cursor", "matcher": "Shell", "timeout": 5 },
      { "command": "./after.sh" }
    ]
  }
}
`
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	if change, err := cursorLayout.install(path); err != nil || change != ChangeUpdated {
		t.Fatalf("install = %v, %v; want updated", change, err)
	}
	entries := cursorEntries(t, path, "preToolUse")
	if len(entries) != 3 {
		t.Fatalf("preToolUse has %d entries, want 3", len(entries))
	}
	ours := entries[1]
	want := cursorEvents[2]
	if ours["command"] != cursorCallback(want.subcommand) || ours["matcher"] != want.matcher {
		t.Errorf("middle entry = %v, want our current command and matcher", ours)
	}
	if ours["timeout"] != float64(5) {
		t.Errorf("timeout = %v, want the user's 5 kept", ours["timeout"])
	}
}

func TestCursorCallbacksRunFromTheProject(t *testing.T) {
	for _, ev := range cursorEvents {
		if cmd := cursorCallback(ev.subcommand); !strings.HasPrefix(cmd, `[ -n "$CURSOR_PROJECT_DIR" ] && cd "$CURSOR_PROJECT_DIR"; `) {
			t.Errorf("%s command doesn't start in the project: %q", ev.name, cmd)
		}
	}
}

func TestClaudeHooksDeferToCursorsOwn(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	project := t.TempDir()
	t.Setenv("CURSOR_PROJECT_DIR", project)
	claude := Find("claude")
	sessionStart := func() string {
		var out bytes.Buffer
		if err := claude.EmitSessionStart(&out, true, true, noNotice); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	commit := func() string {
		var out bytes.Buffer
		payload := `{"tool_name":"Bash","tool_input":{"command":"git commit -m x"}}`
		if err := claude.EmitPostToolUse(strings.NewReader(payload), &out); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}

	t.Setenv("CURSOR_VERSION", "3.32.25")
	if sessionStart() == "" || commit() == "" {
		t.Fatal("Claude hooks in Cursor went quiet without Cursor's own hooks installed")
	}

	if _, err := cursorLayout.install(filepath.Join(project, ".cursor", "hooks.json")); err != nil {
		t.Fatal(err)
	}
	if got := sessionStart(); got != "" {
		t.Errorf("session start in Cursor with its own hooks = %q, want nothing", got)
	}
	usedNotice := func() string {
		t.Error("deferring session start used up the update notice Cursor's own hook needs")
		return ""
	}
	if err := claude.EmitSessionStart(io.Discard, true, true, usedNotice); err != nil {
		t.Fatal(err)
	}
	if got := commit(); got != "" {
		t.Errorf("commit in Cursor with its own hooks = %q, want nothing", got)
	}

	t.Setenv("CURSOR_VERSION", "")
	if sessionStart() == "" || commit() == "" {
		t.Error("Claude Code itself went quiet because the repo has Cursor hooks")
	}
}
