package main

import (
	"context"
	"strings"
	"testing"

	"github.com/spf13/pflag"
)

const attentionPR12 = `{"repository":{"org":"acme","name":"web"},"number":12,"url":"https://github.com/acme/web/pull/12",` +
	`"attention":[{"github_login":"carol","role":"author","has_attention":false,"reason":"manual"},` +
	`{"github_login":"alice","role":"reviewer","has_attention":false,"reason":"manual"},` +
	`{"github_login":"bob","role":"reviewer","has_attention":true,"reason":"manual"}]}`

const attentionReply = `{"pull_requests":[` + attentionPR12 + `]}`

const attentionStackReply = `{"pull_requests":[` + attentionPR12 + `,` +
	`{"repository":{"org":"acme","name":"web"},"number":13,"url":"https://github.com/acme/web/pull/13",` +
	`"attention":[{"github_login":"carol","role":"author","has_attention":true,"reason":"fallback"}]}]}`

func resetAttentionFlags(t *testing.T) {
	t.Helper()
	reset := func() {
		attentionFlags.Repo, attentionFlags.PRs = "", nil
		attentionFlags.Set, attentionFlags.Remove = nil, nil
		attentionFlags.Author, attentionFlags.Reviewers, attentionFlags.JSON = false, false, false
		attentionCmd.Flags().VisitAll(func(f *pflag.Flag) { f.Changed = false })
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
		!strings.Contains(out, "acme/web#12 attention\n   with: bob\nwithout: carol (author), alice\n") {
		t.Errorf("output = %q", out)
	}
}

func TestAttentionShowsEveryPullRequestInASession(t *testing.T) {
	resetAttentionFlags(t)
	useTestServer(t, attentionStackReply)
	out := runCommand(t, attentionCmd, "r/42")

	want := "acme/web#12 attention\n   with: bob\nwithout: carol (author), alice\n" +
		"\n" +
		"acme/web#13 attention\n   with: carol (author)\n"
	if out != want {
		t.Errorf("output =\n%s\nwant\n%s", out, want)
	}
}

func TestAttentionByRepoAndPRs(t *testing.T) {
	resetAttentionFlags(t)
	got := useTestServer(t, attentionStackReply)
	runCommand(t, attentionCmd, "--repo", "acme/web", "--pr", "12", "--pr", "13", "--remove", "alice,carol")

	want := `POST /api/v1/inbox/attention {"pull_requests":[` +
		`{"repository":{"org":"acme","name":"web"},"number":12},` +
		`{"repository":{"org":"acme","name":"web"},"number":13}],` +
		`"remove":["alice","carol"]}`
	if len(*got) != 1 || strings.TrimSpace((*got)[0]) != want {
		t.Errorf("requests = %q, want %q", *got, want)
	}
}

func TestAttentionReadsWithNoChanges(t *testing.T) {
	resetAttentionFlags(t)
	got := useTestServer(t, attentionReply)
	out := runCommand(t, attentionCmd, "--repo", "acme/web", "--pr", "12,13")

	want := "GET /api/v1/inbox/attention?org=acme&pull_number=12%2C13&repo=web"
	if len(*got) != 1 || strings.TrimSpace((*got)[0]) != want {
		t.Errorf("requests = %q, want %q", *got, want)
	}
	if out != "acme/web#12 attention\n   with: bob\nwithout: carol (author), alice\n" {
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
	for _, s := range []string{
		`"repository": "acme/web"`,
		`"number": 12`,
		`"url": "https://github.com/acme/web/pull/12"`,
		`"github_login": "bob"`,
		`"role": "author"`,
	} {
		if !strings.Contains(out, s) {
			t.Errorf("output missing %s: %s", s, out)
		}
	}
	if strings.Contains(out, "pull_number") {
		t.Errorf("output still has pull_number: %s", out)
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
		{[]string{"--repo", "acme/web", "--pr", "0"}, "invalid --pr 0, expected a pull request number"},
		{[]string{"r/42", "--set", "me"}, "`me` only works with --remove; pass your GitHub login to --set"},
		{[]string{"r/42", "--set", ""}, "--set needs a GitHub login"},
		{[]string{"r/42", "--set", "bob,@"}, "--set needs a GitHub login"},
		{[]string{"r/42", "--remove", " "}, "--remove needs a GitHub login"},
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
