package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/aviator-co/aviator-cli/internal/drafts"
)

func TestStatsCountWhenDecisionsWereRecorded(t *testing.T) {
	isolateHooks(t)
	draftRepo(t)
	hooksFlags.Agent = "claude"
	t.Setenv("CLAUDE_CODE_SESSION_ID", "s1")
	commit := func(session string) string {
		return `{"session_id":"` + session + `","tool_name":"Bash","tool_input":{"command":"git commit -m x"}}`
	}

	runHook(t, hooksPostToolUseCmd, commit("another session"))
	addDraft(t, "during")
	if out := runHook(t, hooksPostToolUseCmd, commit("s1")); !strings.Contains(out, "decisions draft add") {
		t.Errorf("commit reminder: %s", out)
	}
	addDraft(t, "after commit")
	if out := mustDraft(t, "check"); !strings.Contains(out, "during") || !strings.Contains(out, "ask which to post") {
		t.Errorf("check = %s", out)
	}
	addDraft(t, "before PR")
	mustDraft(t, "remove", "3")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	addDraft(t, "elsewhere")
	serveReview(t)
	mustDraft(t, "submit", "r/4", "1")

	decisionsFlags.JSON = true
	t.Cleanup(func() { decisionsFlags.JSON = false })
	var got struct {
		Counts map[drafts.Moment]drafts.Count
	}
	if err := json.Unmarshal([]byte(mustDraft(t, "stats")), &got); err != nil {
		t.Fatal(err)
	}
	want := map[drafts.Moment]drafts.Count{
		drafts.DuringWork:  {Recorded: 1, Posted: 1},
		drafts.AfterCommit: {Recorded: 1, Waiting: 1},
		drafts.BeforePR:    {Recorded: 1, Removed: 1},
		drafts.Unknown:     {Recorded: 1, Waiting: 1},
	}
	for m, c := range want {
		if got.Counts[m] != c {
			t.Errorf("%s = %+v, want %+v", m, got.Counts[m], c)
		}
	}
}

func TestEveryAgentIsToldToRecordDecisions(t *testing.T) {
	isolateHooks(t)
	for agent, shell := range map[string]string{"claude": "Bash", "codex": "Bash", "cursor": "Shell"} {
		hooksFlags.Agent = agent
		if out := runHook(t, hooksSessionStartCmd, ""); !strings.Contains(out, "aviator decisions draft check") {
			t.Errorf("%s session start: %s", agent, out)
		}
		out := runHook(t, hooksPostToolUseCmd, `{"tool_name":"`+shell+`","tool_input":{"command":"git commit -m x"}}`)
		if !strings.Contains(out, "record it now") {
			t.Errorf("%s commit: %s", agent, out)
		}
	}
}
