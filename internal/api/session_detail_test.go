package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGetSessionDetailFallsBackToTheLegacyPath(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if r.URL.Path != "/api/v1/runbook/123/detail" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"runbook_number": 123}`))
	}))
	defer srv.Close()

	detail, err := newTestClient(srv).GetSessionDetail(context.Background(), 123, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if detail.ReviewNumber != 123 {
		t.Errorf("runbook_number = %d", detail.ReviewNumber)
	}
	if len(paths) != 2 || paths[0] != "/api/v1/verify/123/detail" {
		t.Errorf("paths = %v", paths)
	}
}

func TestGetSessionDetail(t *testing.T) {
	const body = `{
		"runbook_number": 123,
		"url": "https://app.aviator.co/r/123",
		"runbook_version": 4,
		"runbook_state": {
			"target_branch": "main",
			"working_branch": "feature"
		},
		"acceptance_criteria": [
			{"ordinal": 1, "raw_text": "does the thing", "source": "user"}
		],
		"latest_verification": {
			"status": "failed",
			"trigger_source": "commit_push",
			"runbook_version": 4,
			"commit_sha": "abcdef1234567890",
			"criteria_total": 2,
			"criteria_passed": 1,
			"criteria_failed": 1,
			"criteria_skipped": 0,
			"criteria_waived": 0,
			"error_message": null,
			"results": [
				{"criterion": "does the thing", "is_invariant": false, "is_waived": false,
				 "status": "fail", "reason": "nope", "evidence": {}, "location": null}
			]
		}
	}`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/verify/123/detail" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if got := r.URL.Query().Get("fields"); got != "runbook_state,acceptance_criteria" {
			t.Errorf("fields = %q", got)
		}
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	detail, err := newTestClient(srv).GetSessionDetail(
		context.Background(), 123, []string{"runbook_state", "acceptance_criteria"},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if detail.ReviewNumber != 123 {
		t.Errorf("runbook_number = %d", detail.ReviewNumber)
	}
	if detail.ReviewVersion == nil || *detail.ReviewVersion != 4 {
		t.Errorf("runbook_version = %v", detail.ReviewVersion)
	}
	if detail.Branches == nil {
		t.Fatalf("runbook_state not decoded: %+v", detail.Branches)
	}
	if detail.Branches.WorkingBranch == nil || *detail.Branches.WorkingBranch != "feature" {
		t.Errorf("working_branch = %v", detail.Branches.WorkingBranch)
	}
	if len(detail.AcceptanceCriteria) != 1 || detail.AcceptanceCriteria[0].RawText != "does the thing" {
		t.Errorf("acceptance_criteria = %+v", detail.AcceptanceCriteria)
	}
	v := detail.LatestVerification
	if v == nil || v.Status != "failed" || v.CriteriaFailed != 1 {
		t.Fatalf("latest_verification = %+v", v)
	}
	if v.CommitSHA == nil || *v.CommitSHA != "abcdef1234567890" {
		t.Errorf("commit_sha = %v", v.CommitSHA)
	}
	if len(v.Results) != 1 || v.Results[0].Reason == nil ||
		*v.Results[0].Reason != "nope" {
		t.Errorf("results = %+v", v.Results)
	}
}

func TestGetSessionDetailNoFields(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "" {
			t.Errorf("expected no query string, got %q", r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`{"runbook_number": 7, "url": "u", "runbook_version": null}`))
	}))
	defer srv.Close()

	detail, err := newTestClient(srv).GetSessionDetail(context.Background(), 7, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if detail.ReviewNumber != 7 || detail.ReviewVersion != nil {
		t.Errorf("detail = %+v", detail)
	}
}

func TestGetSessionDetailVerificationAbsent(t *testing.T) {
	const body = `{"runbook_number": 5, "url": "u", "runbook_version": 1}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	detail, err := newTestClient(srv).GetSessionDetail(context.Background(), 5, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if detail.LatestVerificationPresent {
		t.Error("LatestVerificationPresent = true for a response without the key")
	}
}

func TestGetSessionDetailVerificationPresence(t *testing.T) {
	// An explicit null must register as present (no runs yet), unlike an
	// absent key.
	const body = `{"runbook_number": 5, "url": "u", "runbook_version": 1,
		"acceptance_criteria": null, "latest_verification": null}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	detail, err := newTestClient(srv).GetSessionDetail(context.Background(), 5, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !detail.LatestVerificationPresent {
		t.Error("LatestVerificationPresent = false for an explicit null")
	}
	if detail.LatestVerification != nil {
		t.Errorf("LatestVerification = %+v, want nil", detail.LatestVerification)
	}
}
