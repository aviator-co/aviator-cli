package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/aviator-co/aviator-cli/internal/config"
)

func draftRepo(t *testing.T) string {
	t.Helper()
	t.Setenv("AVIATOR_HOME", t.TempDir())
	t.Setenv("CLAUDECODE", "")
	repo := t.TempDir()
	gitIn(t, repo, "init", "-q", "-b", "feature")
	gitIn(t, repo, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "x")
	t.Chdir(repo)
	return repo
}

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	if out, err := exec.CommandContext(t.Context(), "git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil { //nolint:gosec // fixed git commands in a test repo
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func draft(t *testing.T, args ...string) (string, error) {
	t.Helper()
	cmd := newDecisionsDraftCmd()
	cmd.SilenceErrors, cmd.SilenceUsage = true, true
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs(args)
	err := cmd.ExecuteContext(t.Context())
	return out.String(), err
}

func mustDraft(t *testing.T, args ...string) string {
	t.Helper()
	out, err := draft(t, args...)
	if err != nil {
		t.Fatalf("draft %v: %v", args, err)
	}
	return out
}

func addDraft(t *testing.T, title string) {
	t.Helper()
	mustDraft(t, "add", title, "--type", "choice", "--by", "person")
}

// fakeReview keeps decisions the way the server does. When drop is set it
// records the batch and then fails, like a lost response.
type fakeReview struct {
	mu        sync.Mutex
	decisions []map[string]any
	posts     []string
	status    int
	drop      bool
}

func serveReview(t *testing.T) *fakeReview {
	t.Helper()
	f := &fakeReview{}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	previous := config.Av.Aviator
	t.Cleanup(func() { config.Av.Aviator = previous })
	config.Av.Aviator.APIHost, config.Av.Aviator.APIToken = srv.URL, "test-token"
	return f
}

func (f *fakeReview) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Method == http.MethodGet {
		if !strings.HasSuffix(r.URL.Path, "/decisions") {
			_ = writeJSON(w, f.decisions[0])
			return
		}
		_ = writeJSON(w, map[string]any{"decisions": f.decisions})
		return
	}
	body, _ := io.ReadAll(r.Body)
	f.posts = append(f.posts, string(body))
	if f.status != 0 {
		w.WriteHeader(f.status)
		_, _ = w.Write([]byte(`{"message":"no"}`))
		return
	}
	var batch struct{ Decisions []map[string]any }
	_ = json.Unmarshal(body, &batch)
	reply := []map[string]any{}
	for _, item := range batch.Decisions {
		if id, ok := item["id"].(float64); ok {
			existing := f.decisions[int(id)-1]
			for k, v := range item {
				existing[k] = v
			}
			reply = append(reply, existing)
			continue
		}
		item["id"] = len(f.decisions) + 1
		f.decisions = append(f.decisions, item)
		reply = append(reply, item)
	}
	if f.drop {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	_ = writeJSON(w, map[string]any{"decisions": reply})
}

func TestDraftsBelongToTheirBranch(t *testing.T) {
	repo := draftRepo(t)
	addDraft(t, "on feature")
	worktree := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "other", worktree)

	if out := mustDraft(t, "-C", worktree, "list"); !strings.Contains(out, "No drafts on other") {
		t.Errorf("other branch lists: %s", out)
	}
	if out := mustDraft(t, "-C", worktree, "--branch", "feature", "list"); !strings.Contains(out, "on feature") {
		t.Errorf("feature isn't visible from another worktree: %s", out)
	}
	mustDraft(t, "move", "1", "--to", "other")
	if out := mustDraft(t, "list"); !strings.Contains(out, "No drafts") {
		t.Errorf("moved draft is still listed: %s", out)
	}
	if out := mustDraft(t, "-C", worktree, "list"); !strings.Contains(out, "on feature") {
		t.Errorf("moved draft is missing: %s", out)
	}
}

func TestDraftNumbersAreNotReused(t *testing.T) {
	draftRepo(t)
	addDraft(t, "first")
	addDraft(t, "second")
	mustDraft(t, "remove", "2")
	addDraft(t, "third")
	if out := mustDraft(t, "list"); strings.Contains(out, "second") || !strings.Contains(out, "\n3 ") {
		t.Errorf("list = %s", out)
	}
}

func TestConcurrentAddsAreAllKept(t *testing.T) {
	draftRepo(t)
	var wg sync.WaitGroup
	for i := range 10 {
		wg.Go(func() {
			if _, err := draft(t, "add", fmt.Sprint("n", i), "--type", "risk", "--by", "agent"); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if out := mustDraft(t, "list"); strings.Count(out, "\n") != 11 {
		t.Errorf("list = %s", out)
	}
}

func TestDraftRejectsBadInput(t *testing.T) {
	draftRepo(t)
	for _, args := range [][]string{
		{"add", "x", "--type", "idea", "--by", "person"},
		{"add", "x", "--type", "risk", "--by", "me"},
		{"add", " ", "--type", "risk", "--by", "person"},
		{"add", "x", "--type", "risk", "--by", "person", "--outcome", "fixed"},
		{"add", "x", "--type", "risk", "--by", "person", "--start", "3"},
		{"settle", "9", "--outcome", "fixed", "--resolution", "y", "--by", "person"},
	} {
		if _, err := draft(t, args...); err == nil {
			t.Errorf("%v was accepted", args)
		}
	}
	if out := mustDraft(t, "list"); !strings.Contains(out, "No drafts") {
		t.Errorf("list = %s", out)
	}
}

func TestDraftSubmitPostsOnlyWhatIsNamedAndOnlyOnce(t *testing.T) {
	draftRepo(t)
	review := serveReview(t)
	addDraft(t, "one")
	addDraft(t, "two")
	mustDraft(t, "submit", "r/4", "2", "2")
	if out := mustDraft(t, "submit", "r/4", "2"); !strings.Contains(out, "Nothing new") {
		t.Errorf("second submit: %s", out)
	}
	if len(review.posts) != 1 || strings.Contains(review.posts[0], "one") || len(review.decisions) != 1 {
		t.Errorf("posts = %v", review.posts)
	}

	mustDraft(t, "settle", "2", "--outcome", "decided", "--resolution", "because", "--by", "person")
	mustDraft(t, "comment", "2", "why", "--by", "agent", "--model", "m")
	mustDraft(t, "submit", "r/4", "2")
	want := `{"decisions":[{"author":{"role":"person"},"comments":[{"author":{"role":"coding_agent","model":"m"},"body":"why"}],` +
		`"id":1,"outcome":"decided","reopen":false,"resolution":"because"}]}`
	if got := review.posts[1]; got != want {
		t.Errorf("update sent\n%s\nwant\n%s", got, want)
	}
}

func TestDraftSubmitAfterALostReplyDoesNotRepeat(t *testing.T) {
	draftRepo(t)
	review := serveReview(t)
	addDraft(t, "one")
	review.drop = true
	if _, err := draft(t, "submit", "r/4", "1"); err == nil {
		t.Fatal("a lost reply was reported as posted")
	}
	if _, err := draft(t, "edit", "1", "--title", "renamed"); err == nil {
		t.Error("a draft that may be posted could be renamed")
	}
	review.drop = false
	mustDraft(t, "submit", "r/4", "1")
	if len(review.decisions) != 1 {
		t.Errorf("review has %d decisions, want 1", len(review.decisions))
	}

	mustDraft(t, "comment", "1", "note", "--by", "person")
	review.drop = true
	if _, err := draft(t, "submit", "r/4", "1"); err == nil {
		t.Fatal("a lost reply was reported as posted")
	}
	review.drop = false
	mustDraft(t, "submit", "r/4", "1")
	if len(review.posts) != 2 {
		t.Errorf("sent %d batches, want 2:\n%s", len(review.posts), strings.Join(review.posts, "\n"))
	}
}

func TestDraftRejectedByTheReviewStaysEditable(t *testing.T) {
	draftRepo(t)
	review := serveReview(t)
	addDraft(t, "one")
	review.status = http.StatusBadRequest
	if _, err := draft(t, "submit", "r/4", "1"); err == nil {
		t.Fatal("a rejected batch was reported as posted")
	}
	mustDraft(t, "edit", "1", "--title", "better")
	review.status = 0
	if out := mustDraft(t, "submit", "r/4", "1"); !strings.Contains(out, "better") {
		t.Errorf("submit = %s", out)
	}
}
