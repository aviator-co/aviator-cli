package api

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestListSessionsFallsBackToTheLegacyPath(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if r.URL.Path != "/api/v1/runbook/" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"runbooks": [{"runbook_number": 7}], "has_more": false}`))
	}))
	defer srv.Close()

	sessions, _, err := newTestClient(srv).ListSessions(
		context.Background(), ListSessionsParams{Repository: Repository{Org: "acme", Name: "web"}},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(sessions) != 1 || sessions[0].ReviewNumber != 7 {
		t.Errorf("sessions = %+v", sessions)
	}
	if len(paths) != 2 || paths[0] != "/api/v1/verify/sessions" {
		t.Errorf("paths = %v", paths)
	}
}

func TestListSessions(t *testing.T) {
	const body = `{
		"sessions": [
			{
				"runbook_number": 42,
				"url": "https://app.aviator.co/r/42",
				"working_branch": "feature/banner",
				"target_branch": "main",
				"status": "active",
				"intent": "Gate the banner behind the beta flag",
				"created_at": "2026-08-25T15:11:10Z",
				"runbook_version": 3,
				"pull_requests": [{"number": 1201, "url": "https://github.com/acme/web/pull/1201"}]
			},
			{
				"runbook_number": 41,
				"url": "https://app.aviator.co/r/41",
				"working_branch": null,
				"target_branch": null,
				"status": "active",
				"intent": null,
				"created_at": "2026-08-24T09:00:00Z",
				"runbook_version": null,
				"pull_requests": []
			}
		],
		"page": 1,
		"per_page": 20,
		"has_more": true
	}`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/verify/sessions" {
			t.Errorf("path = %q", r.URL.Path)
		}
		q := r.URL.Query()
		for param, want := range map[string]string{
			"org":            "acme",
			"repo":           "web",
			"working_branch": "feature/banner",
			"status":         "active",
			"page":           "1",
			"per_page":       "2",
		} {
			if got := q.Get(param); got != want {
				t.Errorf("%s = %q, want %q", param, got, want)
			}
		}
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	sessions, hasMore, err := newTestClient(srv).ListSessions(
		context.Background(), ListSessionsParams{
			Repository:    Repository{Org: "acme", Name: "web"},
			WorkingBranch: "feature/banner",
			Status:        "active",
			Limit:         2,
		})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(sessions) != 2 {
		t.Fatalf("sessions = %+v", sessions)
	}
	if !hasMore {
		t.Error("has_more = false, want true")
	}

	first := sessions[0]
	if first.ReviewNumber != 42 || first.WorkingBranch != "feature/banner" {
		t.Errorf("first session = %+v", first)
	}
	if first.ReviewVersion == nil || *first.ReviewVersion != 3 {
		t.Errorf("runbook_version = %v", first.ReviewVersion)
	}

	// A session with no branch, intent or review version yet comes back as
	// JSON nulls, which must not fail the decode.
	second := sessions[1]
	if second.WorkingBranch != "" || second.Intent != "" || second.ReviewVersion != nil {
		t.Errorf("second session = %+v", second)
	}
}

// A page is one request for the same page number, and a limit past the API's
// page size is capped rather than walked, so every page stays reachable.
func TestListSessionsAsksForThePageDirectly(t *testing.T) {
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		q := r.URL.Query()
		if q.Get("page") != "3" || q.Get("per_page") != fmt.Sprint(maxPageSize) {
			t.Errorf("page = %q, per_page = %q, want 3 and %d",
				q.Get("page"), q.Get("per_page"), maxPageSize)
		}
		_, _ = w.Write([]byte(`{"sessions":[{"runbook_number":9}],"has_more":false}`))
	}))
	defer srv.Close()

	sessions, hasMore, err := newTestClient(srv).ListSessions(
		context.Background(), ListSessionsParams{
			Repository: Repository{Org: "acme", Name: "web"},
			Page:       3,
			Limit:      2000,
		})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if requests != 1 || len(sessions) != 1 || hasMore {
		t.Errorf("requests = %d, sessions = %d, hasMore = %v", requests, len(sessions), hasMore)
	}
}

func TestListSessionsAsksTheServerForAPullRequestAcrossUsers(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("pr_number") != "12" || q.Get("all_users") != "true" {
			t.Errorf("pr_number = %q, all_users = %q", q.Get("pr_number"), q.Get("all_users"))
		}
		_, _ = w.Write([]byte(`{"sessions":[{"runbook_number":8}],"has_more":false}`))
	}))
	defer srv.Close()

	sessions, _, err := newTestClient(srv).ListSessions(
		context.Background(), ListSessionsParams{
			Repository: Repository{Org: "acme", Name: "web"},
			PRNumber:   12,
			AllUsers:   true,
		})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(sessions) != 1 || sessions[0].ReviewNumber != 8 {
		t.Errorf("sessions = %+v", sessions)
	}
}
