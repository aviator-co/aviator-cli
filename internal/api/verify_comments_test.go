package api

import (
	"context"
	"testing"
)

const githubThreadJSON = `{"id":"gh_301","source":"github",` +
	`"anchor":{"type":"line","pr_number":12,"path":"a.go","line":40,"side":"RIGHT","outdated":false},` +
	`"resolved":true,"resolved_by":{"login":"octocat"},"can_reply":true,"can_resolve":true,` +
	`"url":"https://app.aviator.co/r/4/code?pr=12",` +
	`"comments":[{"id":"gh_301","body":"nit","user":null,"author":null,"github_user":{"login":"octocat"},` +
	`"author_type":"human","minimized":false,"can_edit":false,` +
	`"created_at":"2026-12-01T00:00:00Z","modified_at":"2026-12-01T00:00:00Z"}]}`

const aviatorThreadJSON = `{"id":"av_12","source":"aviator",` +
	`"anchor":{"type":"criterion","stable_key":"3f2a","baseline_invariant_id":null,"label":"Shows the badge"},` +
	`"resolved":false,"resolved_by":null,"can_reply":true,"can_resolve":true,` +
	`"url":"https://app.aviator.co/r/4?thread=12",` +
	`"comments":[{"id":"av_12","body":"why","user":{"id":7,"name":"Theo","email":"t@x"},` +
	`"author":{"role":null,"model":null,"harness":null,"skills":null},"github_user":null,"can_edit":true,` +
	`"created_at":"2026-12-01T00:00:00Z","modified_at":"2026-12-01T00:00:00Z"}]}`

func TestListComments(t *testing.T) {
	srv, got := recordRequests(t, `{"threads":[`+aviatorThreadJSON+`,`+githubThreadJSON+`],`+
		`"page":2,"per_page":5,"has_more":true,"github_synced_at":null}`)
	resp, err := newTestClient(srv).ListComments(context.Background(), 123,
		ListCommentsParams{Status: "open", Source: "github", Page: 2, PerPage: 5})
	if err != nil || len(resp.Threads) != 2 || !resp.HasMore || resp.GithubSyncedAt != nil {
		t.Fatalf("resp = %+v, err = %v", resp, err)
	}
	gh := resp.Threads[1]
	if gh.ResolvedBy == nil || gh.ResolvedBy.Login != "octocat" || gh.Anchor.Outdated == nil ||
		gh.Anchor.Line != 40 || gh.Comments[0].GithubUser.Login != "octocat" {
		t.Errorf("github thread = %+v", gh)
	}
	if av := resp.Threads[0]; av.Anchor.StableKey == nil || *av.Anchor.StableKey != "3f2a" ||
		av.Anchor.BaselineInvariantID != nil || av.Comments[0].User.Name != "Theo" {
		t.Errorf("aviator thread = %+v", av)
	}
	if want := "GET /api/v1/verify/123/comments?page=2&per_page=5&source=github&status=open "; (*got)[0] != want {
		t.Errorf("request = %q, want %q", (*got)[0], want)
	}

	// Left-out params leave the defaults to the server.
	if _, err := newTestClient(srv).ListComments(context.Background(), 123, ListCommentsParams{}); err != nil {
		t.Fatal(err)
	}
	if want := "GET /api/v1/verify/123/comments "; (*got)[1] != want {
		t.Errorf("request = %q, want %q", (*got)[1], want)
	}
}

func TestGetCommentThread(t *testing.T) {
	srv, got := recordRequests(t, `{"thread":`+githubThreadJSON+`}`)
	thread, err := newTestClient(srv).GetCommentThread(context.Background(), 123, "gh_302")
	if err != nil || thread.ID != "gh_301" || len(thread.Comments) != 1 {
		t.Fatalf("thread = %+v, err = %v", thread, err)
	}
	if want := "GET /api/v1/verify/123/comments/gh_302 "; (*got)[0] != want {
		t.Errorf("request = %q, want %q", (*got)[0], want)
	}
}
