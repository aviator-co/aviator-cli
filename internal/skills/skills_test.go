package skills

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func tarball(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func serve(t *testing.T, files map[string]string, up *bool) *int {
	t.Helper()
	body := tarball(t, files)
	downloads := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case !*up:
			w.WriteHeader(http.StatusServiceUnavailable)
		case r.Header.Get("If-None-Match") == `"v1"`:
			w.WriteHeader(http.StatusNotModified)
		default:
			downloads++
			w.Header().Set("ETag", `"v1"`)
			_, _ = w.Write(body)
		}
	}))
	t.Cleanup(srv.Close)
	old := source
	source = srv.URL
	t.Cleanup(func() { source = old })
	return &downloads
}

var plugin = map[string]string{
	"agent-plugins-main/aviator/skills/verify-submit/SKILL.md":                  "submit",
	"agent-plugins-main/aviator/skills/verify-submit/references/criteria.md":    "rules",
	"agent-plugins-main/aviator/skills/decisions/SKILL.md":                      "decide",
	"agent-plugins-main/aviator/skills/no-skill-file/notes.md":                  "x",
	"agent-plugins-main/aviator/skills/verify-submit/../../../../../etc/passwd": "x",
	"agent-plugins-main/av-cli/skills/av-cli/SKILL.md":                          "other plugin",
	"agent-plugins-main/README.md":                                              "readme",
	"agent-plugins-main/onboarding/author.md":                                   "author steps",
	"agent-plugins-main/onboarding/drafts/old.md":                               "x",
	"agent-plugins-main/onboarding/notes.txt":                                   "x",
}

func TestFindWritesOnlyThePluginsSkills(t *testing.T) {
	up := true
	serve(t, plugin, &up)
	root := t.TempDir()

	skill, err := find(context.Background(), root, "verify-submit")
	if err != nil {
		t.Fatal(err)
	}
	if skill.FetchErr != nil {
		t.Errorf("FetchErr = %v, want nil", skill.FetchErr)
	}
	got, err := os.ReadFile(filepath.Join(skill.Dir, "references", "criteria.md"))
	if err != nil || string(got) != "rules" {
		t.Errorf("references/criteria.md = %q, %v; want rules", got, err)
	}
	if got := names(filepath.Dir(skill.Dir)); strings.Join(got, ",") != "decisions,verify-submit" {
		t.Errorf("skills = %v, want [decisions verify-submit]", got)
	}
}

func TestFindDownloadsOnlyWhenTheSkillsChanged(t *testing.T) {
	up := true
	downloads := serve(t, plugin, &up)
	root := t.TempDir()
	first, err := find(context.Background(), root, "decisions")
	if err != nil {
		t.Fatal(err)
	}
	again, err := find(context.Background(), root, "verify-submit")
	if err != nil {
		t.Fatal(err)
	}
	if *downloads != 1 || filepath.Dir(again.Dir) != filepath.Dir(first.Dir) {
		t.Errorf("downloads = %d, dirs %s and %s; want one download into one copy", *downloads, first.Dir, again.Dir)
	}
}

func TestFindFallsBackToTheEarlierCopy(t *testing.T) {
	up := true
	serve(t, plugin, &up)
	root := t.TempDir()
	first, err := find(context.Background(), root, "decisions")
	if err != nil {
		t.Fatal(err)
	}

	up = false
	again, err := find(context.Background(), root, "decisions")
	if err != nil {
		t.Fatal(err)
	}
	if again.FetchErr == nil || again.Dir != first.Dir {
		t.Errorf("got %+v, want %s with a fetch error", again, first.Dir)
	}
}

func TestFindKeepsTheCopyItFallsBackToFromPruning(t *testing.T) {
	up := true
	serve(t, plugin, &up)
	root := t.TempDir()
	first, err := find(context.Background(), root, "decisions")
	if err != nil {
		t.Fatal(err)
	}
	copyDir := filepath.Dir(first.Dir)
	old := time.Now().Add(-2 * keepFor)
	if err := os.Chtimes(copyDir, old, old); err != nil {
		t.Fatal(err)
	}

	up = false
	if _, err := find(context.Background(), root, "decisions"); err != nil {
		t.Fatal(err)
	}
	prune(root, filepath.Join(root, "a-newer-copy"))
	if _, err := os.Stat(first.Dir); err != nil {
		t.Errorf("the copy in use was pruned: %v", err)
	}
}

func TestName(t *testing.T) {
	for arg, want := range map[string]string{
		"decisions":          "decisions",
		"aviator:decisions":  "decisions",
		"/aviator:decisions": "decisions",
		"/verify-submit":     "verify-submit",
	} {
		if got := Name(arg); got != want {
			t.Errorf("Name(%q) = %q, want %q", arg, got, want)
		}
	}
}

func TestFindFailsWithNothingToFallBackOn(t *testing.T) {
	up := false
	serve(t, plugin, &up)
	if _, err := find(context.Background(), t.TempDir(), "decisions"); err == nil {
		t.Fatal("want an error when the download fails and nothing is cached")
	}
}

func TestFindNamesTheAvailableSkillsForAnUnknownOne(t *testing.T) {
	up := true
	serve(t, plugin, &up)
	_, err := find(context.Background(), t.TempDir(), "nope")
	if err == nil || !strings.Contains(err.Error(), "decisions, verify-submit") {
		t.Fatalf("err = %v, want it to list decisions, verify-submit", err)
	}
}

func TestFindFailsForAnArchiveWithoutSkills(t *testing.T) {
	up := true
	serve(t, map[string]string{"agent-plugins-main/README.md": "readme"}, &up)
	if _, err := find(context.Background(), t.TempDir(), "decisions"); err == nil {
		t.Fatal("want an error for an archive with no skills")
	}
}

func TestFindWalkthrough(t *testing.T) {
	up := true
	serve(t, plugin, &up)
	root := t.TempDir()

	w, err := findWalkthrough(context.Background(), root, "author")
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(w.Path)
	if err != nil || string(got) != "author steps" {
		t.Errorf("author.md = %q, %v; want author steps", got, err)
	}
	if _, err := findWalkthrough(context.Background(), root, "notes"); err == nil {
		t.Error("want an error for a walkthrough that isn't markdown")
	}
	if _, err := findWalkthrough(context.Background(), root, "old"); err == nil {
		t.Error("want an error for a walkthrough in a subdirectory")
	}
}

func TestFindWalkthroughDownloadsACopyStoredWithoutWalkthroughsAgain(t *testing.T) {
	withoutWalkthroughs := map[string]string{}
	for name, body := range plugin {
		if !strings.Contains(name, "/onboarding/") {
			withoutWalkthroughs[name] = body
		}
	}
	up := true
	serve(t, withoutWalkthroughs, &up)
	root := t.TempDir()
	if _, err := find(context.Background(), root, "decisions"); err != nil {
		t.Fatal(err)
	}
	// What a CLI from before walkthroughs left behind.
	stored, _ := filepath.Glob(filepath.Join(root, "*", onboardingDir))
	for _, d := range stored {
		if err := os.RemoveAll(d); err != nil {
			t.Fatal(err)
		}
	}

	// Same ETag, so only a download that ignores it finds the walkthrough.
	downloads := serve(t, plugin, &up)
	w, err := findWalkthrough(context.Background(), root, "author")
	if err != nil {
		t.Fatal(err)
	}
	if *downloads != 1 || w.FetchErr != nil {
		t.Errorf("downloads = %d, FetchErr = %v; want one download and no error", *downloads, w.FetchErr)
	}
}

func TestFindWalkthroughMissingUpstreamDoesNotDownloadEveryTime(t *testing.T) {
	withoutWalkthroughs := map[string]string{}
	for name, body := range plugin {
		if !strings.Contains(name, "/onboarding/") {
			withoutWalkthroughs[name] = body
		}
	}
	up := true
	downloads := serve(t, withoutWalkthroughs, &up)
	root := t.TempDir()
	for range 3 {
		if _, err := findWalkthrough(context.Background(), root, "author"); err == nil {
			t.Fatal("want an error for a walkthrough upstream doesn't have")
		}
	}
	if *downloads != 1 {
		t.Errorf("downloads = %d; want 1", *downloads)
	}
}

func TestReadRejectsAnArchiveWithWalkthroughsButNoSkills(t *testing.T) {
	archive := tarball(t, map[string]string{"agent-plugins-main/onboarding/author.md": "author steps"})
	if _, _, err := read(bytes.NewReader(archive)); err == nil {
		t.Error("want an error for an archive with no skills")
	}
}
