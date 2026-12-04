package main

import (
	"context"
	"strings"
	"testing"
)

const inboxReply = `{"sections":[` +
	`{"name":"needs_your_review","count":3,"pull_requests":[` +
	`{"repository":{"org":"acme","name":"web"},"number":812,"title":"Fix flaky retry","url":"https://github.com/acme/web/pull/812",` +
	`"author":"alice","session":{"number":2301,"url":"https://app.aviator.co/r/2301"},"has_attention":true,"reason":"review_requested","updated_at":"2026-12-03T10:00:00+00:00"},` +
	`{"repository":{"org":"acme","name":"api"},"number":77,"title":"Add rate limit","url":"https://github.com/acme/api/pull/77",` +
	`"author":"bob","session":null,"has_attention":true,"reason":"manual","updated_at":"2026-12-02T10:00:00+00:00"}]},` +
	`{"name":"returned_to_you","count":2,"pull_requests":null},` +
	`{"name":"approved","count":0,"pull_requests":null},` +
	`{"name":"approved_by_me","count":0,"pull_requests":null},` +
	`{"name":"waiting_for_reviewers","count":4,"pull_requests":null},` +
	`{"name":"drafts","count":0,"pull_requests":null},` +
	`{"name":"queued","count":0,"pull_requests":null}]}`

func resetAttentionListFlags(t *testing.T) {
	t.Helper()
	reset := func() {
		attentionListFlags.Sections, attentionListFlags.Limit, attentionListFlags.JSON = nil, 0, false
		for _, name := range []string{"section", "limit"} {
			if f := attentionListCmd.Flags().Lookup(name); f != nil {
				f.Changed = false
			}
		}
	}
	reset()
	t.Cleanup(reset)
}

func TestAttentionListShowsWhatNeedsYourReview(t *testing.T) {
	resetAttentionListFlags(t)
	got := useTestServer(t, inboxReply)
	out := runCommand(t, attentionListCmd)

	if len(*got) != 1 || strings.TrimSpace((*got)[0]) != "GET /api/v1/inbox?sections=needs_your_review" {
		t.Errorf("requests = %q", *got)
	}
	want := "Needs your review (3)\n" +
		"  acme/web#812  alice  r/2301  Fix flaky retry\n" +
		"  acme/api#77   bob            Add rate limit\n" +
		"  and 1 more\n" +
		"\n" +
		"also: 2 returned to you · 4 waiting for reviewers\n"
	if out != want {
		t.Errorf("output =\n%s\nwant\n%s", out, want)
	}
}

func TestAttentionListSections(t *testing.T) {
	resetAttentionListFlags(t)
	got := useTestServer(t, inboxReply)
	runCommand(t, attentionListCmd, "--section", "approved,returned-to-you", "--limit", "25")

	want := "GET /api/v1/inbox?limit=25&sections=returned_to_you%2Capproved"
	if len(*got) != 1 || strings.TrimSpace((*got)[0]) != want {
		t.Errorf("requests = %q, want %q", *got, want)
	}
}

func TestAttentionListJSON(t *testing.T) {
	resetAttentionListFlags(t)
	got := useTestServer(t, inboxReply)
	out := runCommand(t, attentionListCmd, "--json")

	if len(*got) != 1 || strings.TrimSpace((*got)[0]) != "GET /api/v1/inbox" {
		t.Errorf("requests = %q", *got)
	}
	for _, s := range []string{
		`"repository": "acme/web"`,
		`"has_more": true`,
		`"id": "r/2301"`,
		`"url": "https://app.aviator.co/r/2301"`,
		`"name": "queued",` + "\n" + `      "count": 0` + "\n" + `    }`,
	} {
		if !strings.Contains(out, s) {
			t.Errorf("output missing %s: %s", s, out)
		}
	}
	if strings.Count(out, `"session"`) != 1 {
		t.Errorf("a PR without a session should leave session out: %s", out)
	}
}

func TestAttentionListRejectsBadFlags(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"--section", "everything"}, `unknown section "everything"; pick from ` + inboxSectionNames()},
		{[]string{"--limit", "0"}, "--limit must be between 1 and 50"},
		{[]string{"--limit", "51"}, "--limit must be between 1 and 50"},
	}
	for _, tc := range cases {
		resetAttentionListFlags(t)
		got := useTestServer(t, inboxReply)
		cmd := attentionListCmd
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
