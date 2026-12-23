package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"emperror.dev/errors"
)

// SessionDetail is the response from GET /api/v1/verify/<n>/detail. The
// per-field sections are only populated when requested (or when no fields are
// specified, in which case all are returned).
type SessionDetail struct {
	ReviewNumber       int               `json:"runbook_number"`
	URL                string            `json:"url"`
	ReviewVersion      *int              `json:"runbook_version"`
	Title              *string           `json:"title,omitempty"`
	Intent             *string           `json:"intent,omitempty"`
	SpecFiles          []DetailSpecFile  `json:"spec_files,omitempty"`
	Branches           *SessionBranches  `json:"runbook_state,omitempty"`
	AcceptanceCriteria []DetailCriterion `json:"acceptance_criteria,omitempty"`
	LatestVerification *VerificationRun  `json:"latest_verification,omitempty"`
	// WaitingSubmission is the submitted evidence no run has started yet.
	WaitingSubmission *WaitingSubmission  `json:"waiting_submission,omitempty"`
	PullRequests      []LinkedPullRequest `json:"pull_requests,omitempty"`
	// PreviewConfigName is the preview config the session's runs use; the
	// latest run's config is on LatestVerification.
	PreviewConfigName *string `json:"preview_config_name"`
	// State (draft, active, archived) and Members are set only for stacked
	// sessions; older backends and unstacked sessions leave them out.
	State   *string         `json:"state,omitempty"`
	Members []SessionMember `json:"members,omitempty"`
	// StackProblem says why a stacked session's PRs don't form one stack.
	StackProblem *string `json:"stack_problem,omitempty"`
	// SplitFrom is the session this one was split from (add --new --from), and
	// SplitInto the sessions split from this one.
	SplitFrom *int  `json:"split_from,omitempty"`
	SplitInto []int `json:"split_into,omitempty"`
	// LatestVerificationPresent distinguishes a response that carried an
	// explicit null latest_verification (no runs yet) from one where the
	// server omitted the key entirely.
	LatestVerificationPresent bool `json:"-"`
}

// WaitingSubmission is evidence submitted since the latest run that no run
// has started. Complete means every file is uploaded.
type WaitingSubmission struct {
	RunID       int     `json:"run_id"`
	CommitSHA   *string `json:"commit_sha"`
	SubmittedAt string  `json:"submitted_at"`
	Complete    bool    `json:"complete"`
}

// DetailSpecFile is a spec document attached to a review.
type DetailSpecFile struct {
	Filename string `json:"filename"`
	Content  string `json:"content"`
	MimeType string `json:"mime_type"`
}

// SessionBranches describes the branches of a session.
type SessionBranches struct {
	TargetBranch  *string `json:"target_branch"`
	WorkingBranch *string `json:"working_branch"`
}

// DetailCriterion is one acceptance criterion.
type DetailCriterion struct {
	Ordinal   int     `json:"ordinal"`
	RawText   string  `json:"raw_text"`
	Source    string  `json:"source"`
	StableKey *string `json:"stable_key"`
}

// VerificationRun is one verification run. The run listing leaves out
// Results.
type VerificationRun struct {
	ID                int               `json:"id"`
	Status            string            `json:"status"`
	TriggerSource     string            `json:"trigger_source"`
	EvaluatorOnly     bool              `json:"evaluator_only"`
	ReviewVersion     *int              `json:"runbook_version"`
	CommitSHA         *string           `json:"commit_sha"`
	CriteriaTotal     int               `json:"criteria_total"`
	CriteriaPassed    int               `json:"criteria_passed"`
	CriteriaFailed    int               `json:"criteria_failed"`
	CriteriaSkipped   int               `json:"criteria_skipped"`
	CriteriaWaived    int               `json:"criteria_waived"`
	ErrorMessage      *string           `json:"error_message"`
	CreatedAt         string            `json:"created_at"`
	StartedAt         *string           `json:"started_at"`
	CompletedAt       *string           `json:"completed_at"`
	Results           []CriterionResult `json:"results"`
	PreviewConfigName *string           `json:"preview_config_name"`
	PreviewMethod     *string           `json:"preview_method"`
}

// CriterionResult is one criterion's verdict within a verification.
type CriterionResult struct {
	Criterion           string          `json:"criterion"`
	StableKey           *string         `json:"stable_key"`
	BaselineInvariantID *int            `json:"baseline_invariant_id"`
	IsInvariant         bool            `json:"is_invariant"`
	IsWaived            bool            `json:"is_waived"`
	Status              string          `json:"status"`
	Reason              *string         `json:"reason"`
	Evidence            json.RawMessage `json:"evidence"`
	EvidenceIDs         []int           `json:"evidence_ids"`
	Location            json.RawMessage `json:"location"`
}

// GetSessionDetail fetches a session's detail. When fields is non-empty, only
// those sections are requested via the fields query parameter.
func (c *Client) GetSessionDetail(
	ctx context.Context, reviewNumber int, fields []string,
) (*SessionDetail, error) {
	var raw json.RawMessage
	query := sessionDetailQuery(fields)
	err := c.getJSON(ctx, fmt.Sprintf("/api/v1/verify/%d/detail", reviewNumber), query, &raw)
	// TODO: drop the fallback once self-managed backends have the /verify/<n>/detail route.
	if IsMissingRoute(err) {
		err = c.getJSON(ctx, fmt.Sprintf("/api/v1/runbook/%d/detail", reviewNumber), query, &raw)
	}
	if err != nil {
		return nil, err
	}
	var out SessionDetail
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, errors.Wrap(err, "failed to decode session detail")
	}
	var keys map[string]json.RawMessage
	_ = json.Unmarshal(raw, &keys)
	_, out.LatestVerificationPresent = keys["latest_verification"]
	return &out, nil
}

func sessionDetailQuery(fields []string) url.Values {
	if len(fields) == 0 {
		return nil
	}
	return url.Values{"fields": {strings.Join(fields, ",")}}
}
