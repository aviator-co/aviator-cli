package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/aviator-co/aviator-cli/internal/api"
)

const testGithubThread = `{"id":"gh_301","source":"github",` +
	`"anchor":{"type":"line","pr_number":12,"path":"a.go","line":40,"side":"RIGHT","outdated":true},` +
	`"resolved":true,"resolved_by":{"login":"octocat"},"can_reply":true,"can_resolve":true,` +
	`"url":"https://app.aviator.co/r/4/code?pr=12",` +
	`"comments":[{"id":"gh_301","body":"nit\nmore","user":null,"author":null,"github_user":{"login":"lint-bot"},` +
	`"author_type":"bot","minimized":true,"can_edit":false,"created_at":"c","modified_at":"m"}]}`

func TestCommentsListJSON(t *testing.T) {
	got := useTestServer(t, `{"threads":[`+testGithubThread+`],"page":2,"per_page":5,"has_more":true,`+
		`"github_synced_at":"2026-12-01T00:00:00Z"}`)
	commentsFlags.JSON = true
	t.Cleanup(func() {
		commentsFlags.JSON = false
		f := &commentsListFlags
		f.Status, f.Source, f.Page, f.Limit = "", "", 1, 20
	})
	out := runCommand(t, commentsListCmd, "r/4", "--status", "resolved", "--source", "github",
		"--page", "2", "--limit", "5")
	if want := "GET /api/v1/verify/4/comments?page=2&per_page=5&source=github&status=resolved "; (*got)[0] != want {
		t.Errorf("request = %q, want %q", (*got)[0], want)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	thread := parsed["threads"].([]any)[0].(map[string]any)
	anchor := thread["anchor"].(map[string]any)
	if parsed["id"] != "r/4" || parsed["has_more"] != true || parsed["github_synced_at"] == nil ||
		anchor["pr_number"] != 12.0 || anchor["outdated"] != true || anchor["stable_key"] != nil {
		t.Errorf("json = %s", out)
	}
	comment := thread["comments"].([]any)[0].(map[string]any)
	if comment["author_type"] != "bot" || comment["minimized"] != true ||
		comment["github_user"].(map[string]any)["login"] != "lint-bot" {
		t.Errorf("comment json = %v", comment)
	}
}

func TestCommentsListTable(t *testing.T) {
	useTestServer(t, `{"threads":[`+testGithubThread+`],"page":1,"per_page":20,"has_more":true}`)
	out := runCommand(t, commentsListCmd, "r/4")
	for _, want := range []string{
		"ID      SOURCE  STATUS    COMMENTS  ANCHOR                     FIRST COMMENT\n",
		"gh_301  github  resolved  1         PR #12 a.go:40 (outdated)  nit\n",
		"See more threads --page 2",
		githubNotSyncedWarning,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("table lacks %q:\n%s", want, out)
		}
	}
}

func TestCommentsListEmptyGithubNotSynced(t *testing.T) {
	t.Cleanup(func() { commentsListFlags.Source = "" })
	useTestServer(t, `{"threads":[],"page":1,"per_page":20,"has_more":false,"github_synced_at":null}`)
	out := runCommand(t, commentsListCmd, "r/4")
	if want := githubNotSyncedWarning + "\nNo comment threads on r/4.\n"; out != want {
		t.Errorf("out = %q, want %q", out, want)
	}
	useTestServer(t, `{"threads":[],"page":1,"per_page":20,"has_more":false,"github_synced_at":null}`)
	out = runCommand(t, commentsListCmd, "r/4", "--source", "aviator")
	if want := "No Aviator comment threads on r/4.\n"; out != want {
		t.Errorf("out = %q, want %q", out, want)
	}
}

func TestCommentsShow(t *testing.T) {
	got := useTestServer(t, `{"thread":`+testGithubThread+`}`)
	out := runCommand(t, commentsShowCmd, "r/4", "gh_302")
	if want := "GET /api/v1/verify/4/comments/gh_302 "; (*got)[0] != want {
		t.Errorf("request = %q, want %q", (*got)[0], want)
	}
	for _, want := range []string{
		"github · resolved by @octocat · you can reply and resolve\n",
		"@lint-bot (bot)",
		"(hidden on GitHub)",
		"    nit\n    more\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("show lacks %q:\n%s", want, out)
		}
	}
}

func TestFormatCommentAnchor(t *testing.T) {
	no := false
	for want, a := range map[string]api.CommentAnchor{
		"decision #7":      {Type: "decision", DecisionID: 7},
		"step #3":          {Type: "step", ScenarioStepID: 3},
		"intent":           {Type: "intent"},
		"PR #12":           {Type: "issue_comment", PRNumber: 12},
		"PR #12 a.go":      {Type: "file", PRNumber: 12, Path: "a.go", Outdated: &no},
		"PR #12 a.go:40":   {Type: "line", PRNumber: 12, Path: "a.go", Line: 40, Outdated: &no},
		"evidence #900001": {Type: "evidence", EvidenceID: 900001},
	} {
		if got := formatCommentAnchor(&a); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestFormatCommentAnchorCell(t *testing.T) {
	for want, a := range map[string]api.CommentAnchor{
		"criterion: Login redirects to the…": {
			Type: "criterion", StableKey: ptr("3f2a"), Label: "Login redirects to the dashboard after sign in",
		},
		"criterion":   {Type: "criterion", BaselineInvariantID: ptr(42)},
		"decision #7": {Type: "decision", DecisionID: 7, Label: "Keep the cache"},
	} {
		if got := formatCommentAnchorCell(&a); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestFormatThreadCommentBy(t *testing.T) {
	for want, c := range map[string]api.ThreadComment{
		"Theo as coding_agent (m)": {
			User: &api.DecisionUser{Name: "Theo"}, Author: &api.DecisionAuthor{Role: "coding_agent", Model: "m"},
		},
		// A null role, which the server sends for comments written without one.
		"Theo":                        {User: &api.DecisionUser{Name: "Theo"}, Author: &api.DecisionAuthor{}},
		"@octocat":                    {GithubUser: &api.GithubUser{Login: "octocat"}, AuthorType: "human"},
		"a deleted GitHub account":    {AuthorType: "human"},
		"@aviator-app[bot] (aviator)": {GithubUser: &api.GithubUser{Login: "aviator-app[bot]"}, AuthorType: "aviator"},
	} {
		if got := formatThreadCommentBy(&c); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestFirstLine(t *testing.T) {
	for want, s := range map[string]string{
		"first":  "\n\n  first  \nsecond",
		"abcde…": "abcdefgh",
		"":       "  \n ",
		"héllo":  "héllo",
	} {
		if got := firstLine(s, 5); got != want {
			t.Errorf("firstLine(%q) = %q, want %q", s, got, want)
		}
	}
}

func TestParseCommentID(t *testing.T) {
	for _, c := range []struct{ arg, want string }{{"av_12", "av_12"}, {" gh_3 ", "gh_3"}} {
		if got, err := parseCommentID(c.arg); err != nil || got != c.want {
			t.Errorf("parseCommentID(%q) = %q, %v", c.arg, got, err)
		}
	}
	for _, arg := range []string{"12", "av_", "av_0", "xx_1", "gh_1a", "#12"} {
		if _, err := parseCommentID(arg); err == nil {
			t.Errorf("parseCommentID(%q) accepted", arg)
		}
	}
	want := `invalid comment ID "#23", expected av_<number> or gh_<number>; a decision comment #23 is av_23`
	if _, err := parseCommentID("#23"); err == nil || err.Error() != want {
		t.Errorf("parseCommentID(#23) = %v, want %q", err, want)
	}
}

func TestCommentsErrorUnsupported(t *testing.T) {
	bare := &api.Error{Status: http.StatusNotFound, Method: http.MethodGet, Path: "/api/v1/verify/4/comments"}
	want := "this Aviator backend doesn't support comments yet; GET /api/v1/verify/4/comments returned 404"
	if err := commentsError(bare); err == nil || err.Error() != want {
		t.Errorf("bare 404: %v", err)
	}
	notFound := &api.Error{Status: http.StatusNotFound, Code: "not-found", Message: "Comment not found."}
	if err := commentsError(notFound); err != notFound {
		t.Errorf("JSON not-found was rewritten: %v", err)
	}
}
