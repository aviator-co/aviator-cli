package adapter

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"

	"emperror.dev/errors"
	"github.com/tailscale/hujson"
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
	"marketplace in Cursor's plugin settings, or copy its verify-submit skill from " +
	"https://github.com/aviator-co/agent-plugins into .cursor/skills/."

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

type cursorHook struct {
	event      string
	idx        int
	entry      cursorEntry
	subcommand string
}

// installCursorHook edits an entry of ours under the right event in place,
// keeping any options the user added to it, drops duplicates and entries under
// events we no longer use, appends what is missing, and touches nothing else.
func installCursorHook(path string) (Change, error) {
	doc, events, err := readSettings(path)
	if err != nil {
		return ChangeNone, err
	}
	found, err := ourCursorHooks(events)
	if err != nil {
		return ChangeNone, err
	}

	var stale []cursorHook
	kept := map[string]bool{}
	changed := false
	for _, h := range found {
		key := h.event + "/" + h.subcommand
		want, ok := cursorEventFor(h.event, h.subcommand)
		if !ok || kept[key] {
			stale = append(stale, h)
			continue
		}
		kept[key] = true
		edited, err := mendCursorEntry(doc, h, desiredCursorEntry(want))
		if err != nil {
			return ChangeNone, err
		}
		changed = changed || edited
	}
	var missing []hookEvent
	for _, ev := range cursorEvents {
		if !kept[ev.name+"/"+ev.subcommand] {
			missing = append(missing, ev)
		}
	}
	if !changed && len(stale) == 0 && len(missing) == 0 {
		return ChangeNone, nil
	}

	if err := removeCursorHooks(doc, stale); err != nil {
		return ChangeNone, err
	}
	if doc.Find("/version") == nil {
		if err := insert(doc, pointer(), "version", 1); err != nil {
			return ChangeNone, err
		}
	}
	for _, ev := range missing {
		if err := appendCursorEntry(doc, ev); err != nil {
			return ChangeNone, err
		}
	}
	if err := pruneCursor(doc, stale); err != nil {
		return ChangeNone, err
	}
	if len(found) > 0 {
		return ChangeUpdated, writeSettings(path, doc)
	}
	return ChangeAdded, writeSettings(path, doc)
}

// mendCursorEntry sets an entry's command and matcher to want, reporting
// whether either changed.
func mendCursorEntry(doc *hujson.Value, h cursorHook, want cursorEntry) (bool, error) {
	entry := pointer("hooks", h.event, strconv.Itoa(h.idx))
	edited := false
	if h.entry.Command != want.Command {
		if err := patch(doc, patchOp{Op: "replace", Path: entry + "/command", Value: want.Command}); err != nil {
			return false, err
		}
		edited = true
	}
	if h.entry.Matcher != want.Matcher {
		op := patchOp{Op: "replace", Path: entry + "/matcher", Value: want.Matcher}
		switch {
		case want.Matcher == "":
			op = patchOp{Op: "remove", Path: entry + "/matcher"}
		case doc.Find(entry+"/matcher") == nil:
			op.Op = "add"
		}
		if err := patch(doc, op); err != nil {
			return false, err
		}
		edited = true
	}
	return edited, nil
}

func uninstallCursorHook(path string) (Change, error) {
	doc, events, err := readSettings(path)
	if err != nil {
		return ChangeNone, err
	}
	found, err := ourCursorHooks(events)
	if err != nil {
		return ChangeNone, err
	}
	if len(found) == 0 {
		return ChangeNone, nil
	}
	if err := removeCursorHooks(doc, found); err != nil {
		return ChangeNone, err
	}
	if err := pruneCursor(doc, found); err != nil {
		return ChangeNone, err
	}
	// A file holding nothing but the version we wrote is ours to remove.
	if obj, ok := doc.Value.(*hujson.Object); ok && len(obj.Members) == 1 && doc.Find("/version") != nil {
		if err := remove(doc, "/version"); err != nil {
			return ChangeNone, err
		}
	}
	return ChangeRemoved, writeSettings(path, doc)
}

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
		if found, err := ourCursorHooks(events); err == nil && len(found) > 0 {
			return true
		}
	}
	return false
}

func cursorEventFor(name, subcommand string) (hookEvent, bool) {
	for _, ev := range cursorEvents {
		if ev.name == name && ev.subcommand == subcommand {
			return ev, true
		}
	}
	return hookEvent{}, false
}

// ourCursorHooks walks every event, so an entry left under an event we no
// longer install into is still found.
func ourCursorHooks(events map[string]json.RawMessage) ([]cursorHook, error) {
	names := make([]string, 0, len(events))
	for name := range events {
		names = append(names, name)
	}
	sort.Strings(names)

	var found []cursorHook
	for _, name := range names {
		entries, err := eventGroups(events, name)
		if err != nil {
			// An event we write into has to be readable; an unreadable one we
			// never touch holds nothing of ours anyway.
			if installsIntoCursor(name) {
				return nil, err
			}
			continue
		}
		for i, raw := range entries {
			var e cursorEntry
			if err := json.Unmarshal(raw, &e); err != nil {
				if installsIntoCursor(name) {
					return nil, errors.Wrap(err, "malformed hook entry")
				}
				continue
			}
			sub, ours := ourCommand(e.Command, cursorID)
			if !ours {
				continue
			}
			found = append(found, cursorHook{event: name, idx: i, entry: e, subcommand: sub})
		}
	}
	return found, nil
}

func installsIntoCursor(event string) bool {
	for _, ev := range cursorEvents {
		if ev.name == event {
			return true
		}
	}
	return false
}

func appendCursorEntry(doc *hujson.Value, ev hookEvent) error {
	entry := desiredCursorEntry(ev)
	if doc.Find("/hooks") == nil {
		return insert(doc, pointer(), "hooks", map[string][]cursorEntry{ev.name: {entry}})
	}
	if doc.Find(pointer("hooks", ev.name)) != nil {
		return insert(doc, pointer("hooks", ev.name), "", entry)
	}
	return insert(doc, pointer("hooks"), ev.name, []cursorEntry{entry})
}

// removeCursorHooks goes from the last index down so earlier indices stay valid.
func removeCursorHooks(doc *hujson.Value, hooks []cursorHook) error {
	sorted := slices.Clone(hooks)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].event != sorted[j].event {
			return sorted[i].event < sorted[j].event
		}
		return sorted[i].idx > sorted[j].idx
	})
	for _, h := range sorted {
		if err := remove(doc, pointer("hooks", h.event, strconv.Itoa(h.idx))); err != nil {
			return err
		}
	}
	return nil
}

func pruneCursor(doc *hujson.Value, removed []cursorHook) error {
	for _, h := range removed {
		ptr := pointer("hooks", h.event)
		if v := doc.Find(ptr); v != nil && isEmpty(v) {
			if err := remove(doc, ptr); err != nil {
				return err
			}
		}
	}
	if isEmpty(doc.Find("/hooks")) {
		return remove(doc, "/hooks")
	}
	return nil
}
