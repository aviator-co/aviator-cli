package adapter

import (
	"io"
	"os"
	"path/filepath"
)

// settingsAgent is an agent using Claude Code's hook schema, which Codex shares.
// Agents whose hooks differ in event name or response shape (Cursor,
// Antigravity) implement Adapter themselves instead.
type settingsAgent struct {
	id, name string
	// note is anything the user must do before the hook fires.
	note string
	// userEnv overrides userDir, which is relative to the user's home.
	userEnv, userDir string
	// repoFile and localFile are relative to the repo root, userFile to the
	// agent's user dir. localFile is empty when the agent has no uncommitted
	// per-user repo config.
	repoFile, localFile, userFile string
	// install tells the agent how to get /verify-submit, which differs per agent.
	install string
	// windowsCommands adds the PowerShell override Codex runs on Windows.
	windowsCommands bool
	// cursorImports marks the agent whose hooks Cursor also runs, which then
	// stay quiet where Cursor's own Aviator hooks would say the same thing.
	cursorImports bool
}

var registry = []Adapter{
	settingsAgent{
		id: "claude", name: "Claude Code",
		userEnv: "CLAUDE_CONFIG_DIR", userDir: ".claude",
		repoFile:  ".claude/settings.json",
		localFile: ".claude/settings.local.json",
		userFile:  "settings.json",
		install: "tell the user to run `/plugin marketplace add aviator-co/agent-plugins` " +
			"then `/plugin install aviator@aviator-plugins`.",
		cursorImports: true,
	},
	settingsAgent{
		id: "codex", name: "Codex",
		userEnv: "CODEX_HOME", userDir: ".codex",
		repoFile: ".codex/hooks.json",
		userFile: "hooks.json",
		note: "run /hooks and trust it — Codex won't fire an untrusted hook. " +
			"https://docs.aviator.co/verify/how-to-guides/set-up-agent-hooks#codex-needs-one-extra-step",
		install: "tell the user to run `codex plugin marketplace add aviator-co/agent-plugins` " +
			"then `codex plugin add aviator@aviator-plugins`.",
		windowsCommands: true,
	},
	cursorAgent{},
}

func (a settingsAgent) ID() string             { return a.id }
func (a settingsAgent) DisplayName() string    { return a.name }
func (a settingsAgent) SetupNote(Scope) string { return a.note }

func (a settingsAgent) Detect() bool {
	dir := a.configDir()
	if dir == "" {
		return false
	}
	info, err := os.Stat(dir)
	return err == nil && info.IsDir()
}

func (a settingsAgent) configDir() string {
	if v := os.Getenv(a.userEnv); v != "" {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, a.userDir)
}

// HookFile is the repo's config for team scope, the user's own for self, and
// the repo's uncommitted per-user file for local.
func (a settingsAgent) HookFile(scope Scope, repoRoot string) string {
	switch scope {
	case ScopeSelf:
		dir := a.configDir()
		if dir == "" {
			return ""
		}
		return filepath.Join(dir, filepath.FromSlash(a.userFile))
	case ScopeLocal:
		if a.localFile == "" {
			return ""
		}
		return filepath.Join(repoRoot, filepath.FromSlash(a.localFile))
	case ScopeTeam:
	}
	return filepath.Join(repoRoot, filepath.FromSlash(a.repoFile))
}

func (a settingsAgent) Install(scope Scope, repoRoot string) (Change, error) {
	return settingsLayout(a.id, a.windowsCommands).install(a.HookFile(scope, repoRoot))
}

func (a settingsAgent) Uninstall(scope Scope, repoRoot string) (Change, error) {
	return settingsLayout(a.id, a.windowsCommands).uninstall(a.HookFile(scope, repoRoot))
}

func (a settingsAgent) EmitSessionStart(stdout io.Writer, repoHooked, signedIn bool, updateNotice func() string) error {
	if a.deferToCursor() {
		return nil
	}
	return emitSessionStart(stdout, a.install, repoHooked, signedIn, updateNotice())
}

func (a settingsAgent) EmitPostToolUse(stdin io.Reader, stdout io.Writer) error {
	if a.deferToCursor() {
		return nil
	}
	return emitPostToolUse(stdin, stdout)
}

func (a settingsAgent) EmitPreToolUse(stdin io.Reader, stdout io.Writer) error {
	if a.deferToCursor() {
		return nil
	}
	return emitPreToolUse(stdin, stdout)
}

func (a settingsAgent) deferToCursor() bool {
	return a.cursorImports && cursorHooksRunHere()
}
