package adapter

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestIsPRCommand(t *testing.T) {
	tests := []struct {
		cmd  string
		want bool
	}{
		{"gh pr create", true},
		{"gh pr create --draft --title x", true},
		{"gh --repo owner/repo pr create", true},
		{"gh -R owner/repo pr create", true},
		{"av pr", true},
		{"av pr --force", true},
		{"av pr --all", true},
		{"cd sub && gh pr create", true},
		{"GH_TOKEN=x gh pr create", true},
		{"git push && av pr && echo done", true},

		// Stacks aren't av-specific, so Graphite's submit family counts too.
		{"gt submit", true},
		{"gt submit --stack", true},
		{"gt ss", true},
		{"gt stack submit", true},
		{"gt branch submit", true},

		{"gh pr list", false},
		{"gh pr view 12", false},
		{"gh pr list; echo pr create", false},
		{"av prune", false},
		{"nav prod", false},
		{"git push", false},

		// Pushes and syncs move commits without opening a PR; reminding there
		// would fire on most of a stacked workflow.
		{"av sync", false},
		{"gt sync", false},
		{"gt ssh-thing", false},
		{"gt log", false},
	}
	for _, tt := range tests {
		if got := isPRCommand(tt.cmd); got != tt.want {
			t.Errorf("isPRCommand(%q) = %v, want %v", tt.cmd, got, tt.want)
		}
	}
}

func TestIsCommitOrPushCommand(t *testing.T) {
	tests := []struct {
		cmd  string
		want bool
	}{
		{"git commit -m 'x'", true},
		{"git commit --amend --no-edit", true},
		{"git -C /repo commit -m x", true},
		{"git add -A && git commit -m x", true},
		{"av commit -m x", true},
		{"av commit --amend", true},

		// A push is the other point the code moves out from under criteria
		// written earlier, so it asks the same question a commit does.
		{"git push", true},
		{"git push --force-with-lease origin HEAD", true},
		{"git -C /repo push", true},
		{"av sync", true},
		{"gt create -m x", true},
		{"gt modify", true},
		{"gt c", true},
		{"gt m", true},
		{"gt commit create -m x", true},
		{"gt commit amend", true},
		{"gt branch create x", true},
		{"gt cc -m x", true},
		{"gt ca", true},
		{"gt bc x", true},
		{"gt absorb", true},
		{"gt ab", true},

		{"git log --oneline", false},
		{"gh pr create", false},
		{"git status; echo commit", false},
		{"git status; echo push", false},
		{"gt config", false},
		{"gt checkout main", false},
		{"gt branch delete x", false},
	}
	for _, tt := range tests {
		if got := isCommitOrPushCommand(tt.cmd); got != tt.want {
			t.Errorf("isCommitOrPushCommand(%q) = %v, want %v", tt.cmd, got, tt.want)
		}
	}
}

func contextOf(t *testing.T, out string) (event, text string) {
	t.Helper()
	var resp struct {
		HookSpecificOutput struct {
			HookEventName     string `json:"hookEventName"`
			AdditionalContext string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
		// Cursor's response has no event name.
		CursorContext string `json:"additional_context"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		t.Fatalf("parse %q: %v", out, err)
	}
	if resp.CursorContext != "" {
		return "", resp.CursorContext
	}
	return resp.HookSpecificOutput.HookEventName, resp.HookSpecificOutput.AdditionalContext
}

func emitPre(t *testing.T, payload string) string {
	t.Helper()
	var out bytes.Buffer
	if err := emitPreToolUse(strings.NewReader(payload), &out); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func emitPost(t *testing.T, payload string) string {
	t.Helper()
	var out bytes.Buffer
	if err := emitPostToolUse(strings.NewReader(payload), &out); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func commitPayload(command string) string {
	return `{"tool_name":"Bash","tool_input":{"command":"` + command + `"}}`
}

// SessionStart is the only point we reach the agent before a PR command, since
// PreToolUse context is delivered next to the tool result.
func TestSessionStartCarriesTheStandingInstruction(t *testing.T) {
	var out bytes.Buffer
	if err := emitSessionStart(&out, "run /plugin install aviator", true, true, ""); err != nil {
		t.Fatal(err)
	}
	event, text := contextOf(t, out.String())
	if event != "SessionStart" {
		t.Errorf("hookEventName = %q, want SessionStart", event)
	}
	if !strings.Contains(text, "/verify-submit") {
		t.Errorf("instruction does not name the command: %q", text)
	}
	if !strings.Contains(text, "/aviator:verify-review") {
		t.Errorf("instruction does not name the review skill: %q", text)
	}
	if !strings.Contains(text, "run /plugin install aviator") {
		t.Errorf("instruction does not carry the agent's install hint: %q", text)
	}
}

// An agent that never plans the submission opens the PR first and backfills
// the link, so the standing instruction has to reach the plan and not only the
// moment before the PR command.
func TestSessionStartPutsVerifyInThePlan(t *testing.T) {
	var out bytes.Buffer
	if err := emitSessionStart(&out, "run /plugin install aviator", true, true, ""); err != nil {
		t.Fatal(err)
	}
	_, text := contextOf(t, out.String())
	if !strings.Contains(text, "plan that ends in a pull request") {
		t.Errorf("instruction does not reach planning: %q", text)
	}
}

// Agents kept submitting one branch for a whole stack, which the backend
// refuses. Which PRs share a review is verify-submit's call, since Stacked
// Verify is per user, so the instruction defers to it rather than fixing a rule.
func TestSessionStartDefersStackGroupingToVerifySubmit(t *testing.T) {
	var out bytes.Buffer
	if err := emitSessionStart(&out, "run /plugin install aviator", true, true, ""); err != nil {
		t.Fatal(err)
	}
	_, text := contextOf(t, out.String())
	for _, want := range []string{"/verify-submit decides which PRs share a review", "never submit one branch to cover a whole stack"} {
		if !strings.Contains(text, want) {
			t.Errorf("instruction missing %q: %q", want, text)
		}
	}
}

// Agents kept opening the PR first, so the ask moved to the commit. Asking for
// a task item let the agent order that list and put the PR ahead of it, so the
// text names the next command instead.
func TestCommitAsksForTheSubmission(t *testing.T) {
	event, text := contextOf(t, emitPost(t, commitPayload("git commit -m x")))
	if event != "PostToolUse" {
		t.Errorf("hookEventName = %q, want PostToolUse", event)
	}
	for _, want := range []string{
		"run /verify-submit",
		"before any command that opens a PR",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("directive missing %q: %q", want, text)
		}
	}
}

// Guessing at whether a branch has a session is what produced duplicate
// submissions, so both texts hand over the command that settles it.
func TestTextsNameTheLookup(t *testing.T) {
	for name, text := range map[string]string{
		"commit or push": commitOrPushText,
		"pull request":   reminderText,
	} {
		if !strings.Contains(text, "aviator sessions --repo") {
			t.Errorf("%s text does not name the lookup: %q", name, text)
		}
	}
}

// A push means the code moved; the criteria written before it may no longer
// describe it.
func TestPushGetsTheCriteriaQuestion(t *testing.T) {
	event, text := contextOf(t, emitPost(t, commitPayload("git push")))
	if event != "PostToolUse" {
		t.Errorf("hookEventName = %q, want PostToolUse", event)
	}
	if text != commitOrPushText+recordAfterCommitText {
		t.Errorf("additionalContext = %q, want the criteria question", text)
	}
}

func TestIsReviewCommand(t *testing.T) {
	tests := []struct {
		cmd  string
		want bool
	}{
		{"gh pr checkout 123", true},
		{"gh pr co 123", true},
		{"gh pr diff 123", true},
		{"gh -R owner/repo pr review 123 --approve", true},
		{"av adopt --remote origin/feature", true},
		{"gt get feature", true},
		{"gh pr view 123", false},
		{"gh pr create", false},
		{"av adopt --parent master", false},
		{"gh repo view; pr diff", false},
	}
	for _, tt := range tests {
		if got := isReviewCommand(tt.cmd); got != tt.want {
			t.Errorf("isReviewCommand(%q) = %v, want %v", tt.cmd, got, tt.want)
		}
	}
}

func TestReviewCommandGetsTheReviewHint(t *testing.T) {
	event, text := contextOf(t, emitPost(t, commitPayload("gh pr co 123")))
	if event != "PostToolUse" {
		t.Errorf("hookEventName = %q, want PostToolUse", event)
	}
	if text != reviewText {
		t.Errorf("additionalContext = %q, want the review hint", text)
	}
}

// Anything else must produce no output, or the hook would inject noise after
// every shell command an agent runs.
func TestPostToolUseStaysSilent(t *testing.T) {
	tests := []struct {
		name    string
		payload string
	}{
		{"unrelated command", commitPayload("go test ./...")},
		{"non-shell tool", `{"tool_name":"Read","tool_input":{"command":"git commit"}}`},
		{"missing tool_input", `{"tool_name":"Bash"}`},
		{"unparseable", `not json`},
		{"empty", ``},
	}
	for _, tt := range tests {
		if got := emitPost(t, tt.payload); got != "" {
			t.Errorf("%s: emitted %q, want no output", tt.name, got)
		}
	}
}

// By the PR call the agent has usually submitted, so an unconditional "submit
// now" here is what puts two sessions on one branch.
func TestReminderIsConditionalRemediation(t *testing.T) {
	for _, want := range []string{
		"Review:",
		"/verify-submit",
		"if the branch doesn't have one",
		"out of order",
	} {
		if !strings.Contains(reminderText, want) {
			t.Errorf("reminder missing %q: %q", want, reminderText)
		}
	}
	if strings.Contains(reminderText, "aviator edit") {
		t.Errorf("reminder points at an edit the agent can't perform: %q", reminderText)
	}
}

// The whole reason the hook passes --agent: each one gets /verify-submit
// differently, so the instruction has to differ too.
func TestSessionStartIsAgentSpecific(t *testing.T) {
	texts := map[string]string{}
	for _, a := range All() {
		var out bytes.Buffer
		if err := a.EmitSessionStart(&out, true, true, noNotice); err != nil {
			t.Fatal(err)
		}
		_, text := contextOf(t, out.String())
		if text == "" {
			t.Fatalf("%s emitted no instruction", a.ID())
		}
		texts[a.ID()] = text
	}
	distinct := map[string]bool{}
	for _, text := range texts {
		distinct[text] = true
	}
	if len(distinct) != len(All()) {
		t.Error("two agents got identical instructions, so --agent buys nothing")
	}
}

func noNotice() string { return "" }

func TestSessionStartPassesOnTheUpdateNotice(t *testing.T) {
	const notice = "A new version of aviator is available."
	for _, a := range All() {
		var out bytes.Buffer
		if err := a.EmitSessionStart(&out, true, true, func() string { return notice }); err != nil {
			t.Fatal(err)
		}
		if _, text := contextOf(t, out.String()); !strings.Contains(text, notice) {
			t.Errorf("%s dropped the update notice: %q", a.ID(), text)
		}
	}
}

func TestPRCommandsGetTheReminder(t *testing.T) {
	tests := []struct {
		name    string
		payload string
	}{
		{"shell", `{"tool_name":"Bash","tool_input":{"command":"gh pr create"}}`},
		{"github mcp", `{"tool_name":"mcp__github__create_pull_request","tool_input":{}}`},
	}
	for _, tt := range tests {
		event, text := contextOf(t, emitPre(t, tt.payload))
		if event != "PreToolUse" {
			t.Errorf("%s: hookEventName = %q, want PreToolUse", tt.name, event)
		}
		if text != reminderText {
			t.Errorf("%s: additionalContext = %q, want the reminder", tt.name, text)
		}
	}
}

// Anything else must produce no output, or the hook would inject noise before
// every shell command an agent runs.
func TestPreToolUseStaysSilent(t *testing.T) {
	tests := []struct {
		name    string
		payload string
	}{
		{"unrelated command", `{"tool_name":"Bash","tool_input":{"command":"go test ./..."}}`},
		{"non-shell tool", `{"tool_name":"Read","tool_input":{"command":"gh pr create"}}`},
		{"unrelated mcp tool", `{"tool_name":"mcp__github__list_issues"}`},
		{"missing tool_input", `{"tool_name":"Bash"}`},
		{"unparseable", `not json`},
		{"empty", ``},
	}
	for _, tt := range tests {
		if got := emitPre(t, tt.payload); got != "" {
			t.Errorf("%s: emitted %q, want no output", tt.name, got)
		}
	}
}
