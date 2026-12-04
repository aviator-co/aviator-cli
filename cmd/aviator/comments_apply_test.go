package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aviator-co/aviator-cli/internal/api"
)

// TestCommentsApplySendsFile checks apply sends the file unchanged, so the
// server sees the nulls and unknown keys a Go round trip drops.
func TestCommentsApplySendsFile(t *testing.T) {
	got := useTestServer(t, `{"results":[{"ok":true,"thread":`+testGithubThread+`}]}`)
	body := `{"threads": [{"id": "gh_301", "resolved": true, "comments": [{"body": "done"}], "extra": null}]}` + "\n"
	path := filepath.Join(t.TempDir(), "batch.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	out := runCommand(t, commentsApplyCmd, "r/4", "--file", path)
	if want := "POST /api/v1/verify/4/comments " + body; len(*got) != 1 || (*got)[0] != want {
		t.Errorf("requests =\n%s\nwant\n%s", strings.Join(*got, "\n"), want)
	}
	if !strings.Contains(out, "r/4: 1 item applied, 0 failed\n") || !strings.Contains(out, "1 gh_301") {
		t.Errorf("output:\n%s", out)
	}
}

func TestCommentResultsFailures(t *testing.T) {
	results := []api.CommentResult{
		{OK: true, Thread: &api.CommentThread{ID: "av_12", Anchor: api.CommentAnchor{Type: "intent"}}},
		{Error: "unconfirmed", Message: "GitHub didn't answer."},
		{Error: "conflict", Message: "A GitHub thread takes one reply per item."},
	}
	out := formatCommentResults(4, results)
	for _, want := range []string{
		"r/4: 1 item applied, 2 failed\n",
		"2 unconfirmed: GitHub didn't answer.\n",
		"check before sending it again",
		"3 conflict: A GitHub thread takes one reply per item.\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	// Only the unconfirmed item says not to retry.
	if n := strings.Count(out, "check before sending it again"); n != 1 {
		t.Errorf("retry warning %d times:\n%s", n, out)
	}
	if err := commentResultsError(results); err == nil || err.Error() != "2 of 3 items failed" {
		t.Errorf("err = %v", err)
	}
	if err := commentResultsError(results[:1]); err != nil {
		t.Errorf("all ok: err = %v", err)
	}

	data, err := json.Marshal(newCommentResultsJSON(4, results))
	if err != nil {
		t.Fatal(err)
	}
	if s := string(data); !strings.Contains(s, `{"ok":false,"error":"unconfirmed","message":"GitHub didn't answer."}`) ||
		!strings.Contains(s, `"id":"r/4"`) {
		t.Errorf("json = %s", s)
	}
}
