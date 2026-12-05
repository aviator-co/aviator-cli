package adapter

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
)

const cursorShellTool = "Shell"

// cursorMCPPRTool matches the GitHub MCP server's PR call, which Cursor names
// MCP:<tool>.
var cursorMCPPRTool = regexp.MustCompile(`^MCP:.*create_pull_request$`)

// cursorEvents mirror hookEvents in Cursor's camelCase names. Cursor applies
// additional_context on all three, preToolUse included, though its docs omit it.
var cursorEvents = []hookEvent{
	{name: "sessionStart", subcommand: "session-start"},
	{name: "postToolUse", matcher: cursorShellTool, subcommand: "post-tool-use"},
	{name: "preToolUse", matcher: cursorShellTool + "|MCP:.*create_pull_request", subcommand: "pre-tool-use"},
}

// cursorAgent writes Cursor's hooks.json, whose events hold flat entries
// rather than Claude Code's matcher groups, under a required "version": 1.
type cursorAgent struct{}

const cursorID = "cursor"

func (cursorAgent) ID() string          { return cursorID }
func (cursorAgent) DisplayName() string { return "Cursor" }
func (cursorAgent) SetupNote() string   { return "" }

func (cursorAgent) Detect() bool {
	info, err := os.Stat(cursorUserDir())
	return err == nil && info.IsDir()
}

func cursorUserDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".cursor")
}

// HookFile has no local scope: Cursor reads no uncommitted per-user file in the repo.
func (cursorAgent) HookFile(scope Scope, repoRoot string) string {
	switch scope {
	case ScopeSelf:
		dir := cursorUserDir()
		if dir == "" {
			return ""
		}
		return filepath.Join(dir, "hooks.json")
	case ScopeLocal:
		return ""
	case ScopeTeam:
	}
	return filepath.Join(repoRoot, ".cursor", "hooks.json")
}

func (a cursorAgent) Install(scope Scope, repoRoot string) (Change, error) {
	return installCursorHook(a.HookFile(scope, repoRoot))
}

func (a cursorAgent) Uninstall(scope Scope, repoRoot string) (Change, error) {
	return uninstallCursorHook(a.HookFile(scope, repoRoot))
}

const cursorInstall = "install the aviator plugin from the aviator-co/agent-plugins " +
	"marketplace in Cursor's plugin settings, or copy its verify-submit and decisions " +
	"skills from https://github.com/aviator-co/agent-plugins into .cursor/skills/."

func (cursorAgent) EmitSessionStart(stdout io.Writer, signedIn bool) error {
	text := sessionText(cursorInstall)
	if !signedIn {
		text += " " + signInText
	}
	return emitCursorContext(stdout, text)
}

func (cursorAgent) EmitPreToolUse(stdin io.Reader, stdout io.Writer) error {
	in, err := readPayload(stdin)
	if err != nil {
		return err
	}
	shellPR := in.ToolName == cursorShellTool && isPRCommand(in.ToolInput.Command)
	if !shellPR && !cursorMCPPRTool.MatchString(in.ToolName) {
		return nil
	}
	return emitCursorContext(stdout, reminderText)
}

func (cursorAgent) EmitPostToolUse(stdin io.Reader, stdout io.Writer) error {
	in, err := readPayload(stdin)
	if err != nil {
		return err
	}
	if in.ToolName != cursorShellTool {
		return nil
	}
	switch {
	case isCommitOrPushCommand(in.ToolInput.Command):
		return emitCursorContext(stdout, commitOrPushText)
	case isReviewCommand(in.ToolInput.Command):
		return emitCursorContext(stdout, reviewText)
	}
	return nil
}

func emitCursorContext(stdout io.Writer, text string) error {
	raw, err := marshalNoHTML(map[string]string{"additional_context": text})
	if err != nil {
		return err
	}
	_, err = stdout.Write(append(raw, '\n'))
	return err
}

type cursorEntry struct {
	Command string `json:"command"`
	Matcher string `json:"matcher,omitempty"`
}

// cursorCallback runs from the project directory, since Cursor runs user-level
// hooks from ~/.cursor, where the CLI can't find the repo's own config.
//
// TODO: support Windows. Cursor runs hooks there through PowerShell, which
// can't parse these POSIX commands, so Cursor on Windows gets no reminders.
func cursorCallback(subcommand string) string {
	cd := `[ -n "$CURSOR_PROJECT_DIR" ] && cd "$CURSOR_PROJECT_DIR"; `
	if subcommand != "session-start" {
		return cd + callbackCommand(cursorID, subcommand)
	}
	missing, _ := marshalNoHTML(map[string]string{"additional_context": missingCLIText})
	failed, _ := marshalNoHTML(map[string]string{"additional_context": failedCLIText})
	return cd + "if command -v aviator >/dev/null 2>&1; then aviator hooks session-start --agent=" +
		cursorID + " 2>/dev/null || echo " + shellQuote(string(failed)) +
		"; else echo " + shellQuote(string(missing)) + "; fi"
}

func desiredCursorEntry(ev hookEvent) cursorEntry {
	return cursorEntry{Command: cursorCallback(ev.subcommand), Matcher: ev.matcher}
}

var cursorLayout = hookLayout{
	agentID: cursorID,
	events:  cursorEvents,
	flat:    true,
	entry:   func(ev hookEvent) any { return desiredCursorEntry(ev) },
	command: func(ev hookEvent) string { return cursorCallback(ev.subcommand) },
}

func installCursorHook(path string) (Change, error) { return cursorLayout.install(path) }

func uninstallCursorHook(path string) (Change, error) { return cursorLayout.uninstall(path) }

// cursorHooksRunHere reports whether this hook runs inside Cursor, which sets
// CURSOR_VERSION for every hook including the Claude Code ones it imports, and
// Cursor's own Aviator hooks are installed for the user or the project.
func cursorHooksRunHere() bool {
	if os.Getenv("CURSOR_VERSION") == "" {
		return false
	}
	a := cursorAgent{}
	paths := []string{a.HookFile(ScopeSelf, "")}
	if dir := os.Getenv("CURSOR_PROJECT_DIR"); dir != "" {
		paths = append(paths, a.HookFile(ScopeTeam, dir))
	}
	for _, path := range paths {
		if path == "" {
			continue
		}
		_, events, err := readSettings(path)
		if err != nil {
			continue
		}
		if found, err := cursorLayout.ourHooks(events); err == nil && len(found) > 0 {
			return true
		}
	}
	return false
}
