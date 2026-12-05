package main

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/aviator-co/aviator-cli/internal/api"
)

const attentionReply = `{"pull_request":{"repository":{"org":"acme","name":"web"},"number":12},` +
	`"attention":[{"github_login":"carol","role":"author","has_attention":false,"reason":"manual"},` +
	`{"github_login":"alice","role":"reviewer","has_attention":false,"reason":"manual"},` +
	`{"github_login":"bob","role":"reviewer","has_attention":true,"reason":"manual"}]}`

func resetAttentionFlags(t *testing.T) {
	t.Helper()
	reset := func() {
		attentionFlags.Repo, attentionFlags.PR = "", 0
		attentionFlags.Set, attentionFlags.Remove = nil, nil
		attentionFlags.Author, attentionFlags.Reviewers, attentionFlags.JSON = false, false, false
		for _, name := range []string{"set", "remove"} {
			if f := attentionCmd.Flags().Lookup(name); f != nil {
				f.Changed = false
			}
		}
	}
	reset()
	t.Cleanup(reset)
}

func TestAttentionHandsOffBySession(t *testing.T) {
	resetAttentionFlags(t)
	got := useTestServer(t, attentionReply)
	out := runCommand(t, attentionCmd, "r/42", "--set", "@bob", "--remove", "me")

	want := `POST /api/v1/inbox/attention {"session":42,"give":["bob"],"done":true}`
	if len(*got) != 1 || strings.TrimSpace((*got)[0]) != want {
		t.Errorf("requests = %q, want %q", *got, want)
	}
	if !strings.Contains(out, "✓") ||
		!strings.Contains(out, "acme/web attention\n   with: bob\nwithout: carol (author), alice\n") {
		t.Errorf("output = %q", out)
	}
}

func TestAttentionByRepoAndPR(t *testing.T) {
	resetAttentionFlags(t)
	got := useTestServer(t, attentionReply)
	runCommand(t, attentionCmd, "--repo", "acme/web", "--pr", "12", "--remove", "alice,carol")

	want := `POST /api/v1/inbox/attention {"repository":{"org":"acme","name":"web"},"pull_number":12,` +
		`"remove":["alice","carol"]}`
	if len(*got) != 1 || strings.TrimSpace((*got)[0]) != want {
		t.Errorf("requests = %q, want %q", *got, want)
	}
}

func TestAttentionReadsWithNoChanges(t *testing.T) {
	resetAttentionFlags(t)
	got := useTestServer(t, attentionReply)
	out := runCommand(t, attentionCmd, "r/42")

	if len(*got) != 1 || strings.TrimSpace((*got)[0]) != "GET /api/v1/inbox/attention?session=42" {
		t.Errorf("requests = %q", *got)
	}
	if out != "acme/web attention\n   with: bob\nwithout: carol (author), alice\n" {
		t.Errorf("output = %q", out)
	}
}

func TestAttentionGivesToRoles(t *testing.T) {
	resetAttentionFlags(t)
	got := useTestServer(t, attentionReply)
	runCommand(t, attentionCmd, "r/42", "--reviewers", "--author", "--remove", "me")

	want := `POST /api/v1/inbox/attention {"session":42,"give_roles":["author","reviewers"],"done":true}`
	if len(*got) != 1 || strings.TrimSpace((*got)[0]) != want {
		t.Errorf("requests = %q, want %q", *got, want)
	}
}

func TestAttentionJSON(t *testing.T) {
	resetAttentionFlags(t)
	useTestServer(t, attentionReply)
	out := runCommand(t, attentionCmd, "r/42", "--json")
	for _, s := range []string{`"repository": "acme/web"`, `"pull_number": 12`, `"github_login": "bob"`, `"role": "author"`} {
		if !strings.Contains(out, s) {
			t.Errorf("output missing %s: %s", s, out)
		}
	}
}

func TestAttentionRejectsBadInvocations(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{nil, "pass a session (r/<number>), or both --repo and --pr"},
		{[]string{"--repo", "acme/web"}, "pass a session (r/<number>), or both --repo and --pr"},
		{[]string{"r/42", "--pr", "12"}, "pass a session or --repo and --pr, not both"},
		{[]string{"r/42", "--set", "me"}, "`me` only works with --remove; pass your GitHub login to --set"},
	}
	for _, tc := range cases {
		resetAttentionFlags(t)
		got := useTestServer(t, attentionReply)
		cmd := attentionCmd
		cmd.SetContext(context.Background())
		if err := cmd.ParseFlags(tc.args); err != nil {
			t.Fatal(err)
		}
		err := cmd.RunE(cmd, cmd.Flags().Args())
		if err == nil || err.Error() != tc.want {
			t.Errorf("%v: err = %v, want %q", tc.args, err, tc.want)
		}
		if len(*got) != 0 {
			t.Errorf("%v: sent requests: %q", tc.args, *got)
		}
	}
}

func TestAttentionErrorUnsupported(t *testing.T) {
	bare := &api.Error{Status: http.StatusNotFound, Method: http.MethodGet, Path: "/api/v1/inbox/attention"}
	want := "this Aviator backend doesn't support inbox attention yet; GET /api/v1/inbox/attention returned 404"
	if err := attentionError(bare); err == nil || err.Error() != want {
		t.Errorf("bare 404: %v", err)
	}
	notFound := &api.Error{Status: http.StatusNotFound, Code: "not-found", Message: "r/42 not found."}
	if err := attentionError(notFound); err != notFound {
		t.Errorf("JSON not-found was rewritten: %v", err)
	}
}
