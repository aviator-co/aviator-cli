package adapter

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"

	"emperror.dev/errors"
	"github.com/tailscale/hujson"
)

// cursorShellTool is the name Cursor gives its shell tool in hook payloads.
const cursorShellTool = "Shell"

// cursorEvents mirror hookEvents in Cursor's camelCase names. Cursor applies
// additional_context on all three.
var cursorEvents = []hookEvent{
	{name: "sessionStart", subcommand: "session-start"},
	{name: "postToolUse", matcher: cursorShellTool, subcommand: "post-tool-use"},
	{name: "preToolUse", matcher: cursorShellTool, subcommand: "pre-tool-use"},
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
	if in.ToolName != cursorShellTool || !isPRCommand(in.ToolInput.Command) {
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

func cursorCallback(subcommand string) string {
	if subcommand != "session-start" {
		return callbackCommand(cursorID, subcommand)
	}
	missing, _ := marshalNoHTML(map[string]string{"additional_context": missingCLIText})
	outdated, _ := marshalNoHTML(map[string]string{"additional_context": outdatedCLIText})
	return "if command -v aviator >/dev/null 2>&1; then aviator hooks session-start --agent=" +
		cursorID + " 2>/dev/null || echo " + shellQuote(string(outdated)) +
		"; else echo " + shellQuote(string(missing)) + "; fi"
}

// outdatedCLIText covers a CLI from before Cursor support, which rejects
// --agent=cursor; Cursor drops a failed hook's output, so it would say nothing.
const outdatedCLIText = "This repository uses Aviator Verify, but the installed aviator CLI " +
	"couldn't run its Cursor hook, so this session can't get the Verify instructions. Tell the " +
	"user to update it with `brew upgrade aviator-co/tap/aviator`."

func desiredCursorEntry(ev hookEvent) cursorEntry {
	return cursorEntry{Command: cursorCallback(ev.subcommand), Matcher: ev.matcher}
}

type cursorHook struct {
	event  string
	idx    int
	entry  cursorEntry
	subcmd string
}

// installCursorHook leaves an entry of ours that already matches alone,
// replaces one that doesn't, drops duplicates, and touches nothing else.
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
	var missing []hookEvent
	kept := map[string]bool{}
	for _, h := range found {
		key := h.event + "/" + h.subcmd
		want, ok := cursorEventFor(h.event, h.subcmd)
		if ok && !kept[key] && h.entry == desiredCursorEntry(want) {
			kept[key] = true
			continue
		}
		stale = append(stale, h)
	}
	for _, ev := range cursorEvents {
		if !kept[ev.name+"/"+ev.subcommand] {
			missing = append(missing, ev)
		}
	}
	if len(stale) == 0 && len(missing) == 0 {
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
			found = append(found, cursorHook{event: name, idx: i, entry: e, subcmd: sub})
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
	sorted := append([]cursorHook(nil), hooks...)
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
