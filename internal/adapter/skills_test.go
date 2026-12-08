package adapter

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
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

func serveSkills(t *testing.T, files map[string]string) {
	t.Helper()
	body := tarball(t, files)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	old := skillsSource
	skillsSource = srv.URL
	t.Cleanup(func() { skillsSource = old })
}

func TestFetchSkillsKeepsOnlyThePluginsSkills(t *testing.T) {
	serveSkills(t, map[string]string{
		"agent-plugins-main/aviator/skills/verify-submit/SKILL.md":                  "submit",
		"agent-plugins-main/aviator/skills/verify-submit/references/criteria.md":    "rules",
		"agent-plugins-main/aviator/skills/decisions/SKILL.md":                      "decide",
		"agent-plugins-main/aviator/skills/no-skill-file/notes.md":                  "x",
		"agent-plugins-main/aviator/skills/verify-submit/../../../../../etc/passwd": "x",
		"agent-plugins-main/aviator/skills/verify-submit/" + skillMarker:            "x",
		"agent-plugins-main/av-cli/skills/av-cli/SKILL.md":                          "other plugin",
		"agent-plugins-main/README.md":                                              "readme",
	})
	skills, err := FetchSkills(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := skills.Names(); len(got) != 2 || got[0] != "decisions" || got[1] != "verify-submit" {
		t.Fatalf("names = %v, want [decisions verify-submit]", got)
	}
	if len(skills["verify-submit"]) != 2 || string(skills["verify-submit"]["references/criteria.md"]) != "rules" {
		t.Errorf("verify-submit files = %v", skills["verify-submit"])
	}
}

func TestFetchSkillsFailsWithoutSkills(t *testing.T) {
	serveSkills(t, map[string]string{"agent-plugins-main/README.md": "readme"})
	if _, err := FetchSkills(context.Background()); err == nil {
		t.Fatal("want an error for an archive with no skills")
	}
}

func TestInstallSkillsAddsUpdatesAndIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	skills := Skills{"verify-submit": {"SKILL.md": []byte("v1"), "references/a.md": []byte("a")}}

	if res, err := InstallSkills(dir, skills); err != nil || res.Change != ChangeAdded {
		t.Fatalf("first install = %+v, %v; want added", res, err)
	}
	if res, err := InstallSkills(dir, skills); err != nil || res.Change != ChangeNone {
		t.Fatalf("second install = %+v, %v; want none", res, err)
	}

	skills["verify-submit"] = map[string][]byte{"SKILL.md": []byte("v2")}
	if res, err := InstallSkills(dir, skills); err != nil || res.Change != ChangeUpdated {
		t.Fatalf("update = %+v, %v; want updated", res, err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "verify-submit", "SKILL.md"))
	if err != nil || string(got) != "v2" {
		t.Errorf("SKILL.md = %q, %v; want v2", got, err)
	}
	// A file dropped upstream goes away rather than lingering.
	if _, err := os.Stat(filepath.Join(dir, "verify-submit", "references", "a.md")); !os.IsNotExist(err) {
		t.Errorf("stale file still there: %v", err)
	}
}

func TestInstallSkillsKeepsAnotherSkillOfTheSameName(t *testing.T) {
	dir := t.TempDir()
	mine := filepath.Join(dir, "decisions", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(mine), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mine, []byte("my own decisions skill"), 0o600); err != nil {
		t.Fatal(err)
	}

	skills := Skills{
		"decisions":     {"SKILL.md": []byte("Aviator decisions")},
		"verify-submit": {"SKILL.md": []byte("submit")},
	}
	res, err := InstallSkills(dir, skills)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Kept) != 1 || res.Kept[0] != "decisions" {
		t.Errorf("kept = %v, want [decisions]", res.Kept)
	}
	if len(res.Installed) != 1 || res.Installed[0] != "verify-submit" {
		t.Errorf("installed = %v, want [verify-submit]", res.Installed)
	}
	if got, _ := os.ReadFile(mine); string(got) != "my own decisions skill" {
		t.Errorf("SKILL.md = %q, want it untouched", got)
	}
}

// A copy that mentions Aviator but differs from the fetched one may carry the
// user's edits, so only an identical unmarked copy is adopted.
func TestInstallSkillsAdoptsOnlyAnIdenticalUnmarkedCopy(t *testing.T) {
	for _, tc := range []struct {
		existing string
		want     Change
		kept     int
	}{
		{existing: "Submit to Aviator, edited", want: ChangeNone, kept: 1},
		{existing: "Submit to Aviator", want: ChangeUpdated, kept: 0},
	} {
		dir := t.TempDir()
		p := filepath.Join(dir, "verify-submit", "SKILL.md")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(tc.existing), 0o600); err != nil {
			t.Fatal(err)
		}
		res, err := InstallSkills(dir, Skills{"verify-submit": {"SKILL.md": []byte("Submit to Aviator")}})
		if err != nil || res.Change != tc.want || len(res.Kept) != tc.kept {
			t.Errorf("existing %q: install = %+v, %v; want %v with %d kept",
				tc.existing, res, err, tc.want, tc.kept)
		}
	}
}

func TestUninstallSkillsRemovesOnlyOurs(t *testing.T) {
	dir := t.TempDir()
	if _, err := InstallSkills(dir, Skills{"verify-submit": {"SKILL.md": []byte("x")}}); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(dir, "something-else", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(other), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	if c, err := UninstallSkills(dir); err != nil || c != ChangeRemoved {
		t.Fatalf("uninstall = %v, %v; want removed", c, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "verify-submit")); !os.IsNotExist(err) {
		t.Errorf("verify-submit still there: %v", err)
	}
	if _, err := os.Stat(other); err != nil {
		t.Errorf("other skill removed: %v", err)
	}
	if c, err := UninstallSkills(filepath.Join(dir, "missing")); err != nil || c != ChangeNone {
		t.Errorf("uninstall of a missing dir = %v, %v", c, err)
	}
}

func TestHasInstalledSkillsNeedsTheMarker(t *testing.T) {
	dir := t.TempDir()
	if HasInstalledSkills(filepath.Join(dir, "missing")) {
		t.Error("a missing dir has no installed skills")
	}
	mine := filepath.Join(dir, "mine", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(mine), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mine, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if HasInstalledSkills(dir) {
		t.Error("a dir of only the user's own skills has no installed skills")
	}
	if _, err := InstallSkills(dir, Skills{"verify-submit": {"SKILL.md": []byte("x")}}); err != nil {
		t.Fatal(err)
	}
	if !HasInstalledSkills(dir) {
		t.Error("want true once the CLI installed a skill")
	}
}

func TestInstallSkillsRemovesSkillsDroppedUpstream(t *testing.T) {
	dir := t.TempDir()
	before := Skills{"old-name": {"SKILL.md": []byte("x")}, "verify-submit": {"SKILL.md": []byte("x")}}
	if _, err := InstallSkills(dir, before); err != nil {
		t.Fatal(err)
	}
	mine := filepath.Join(dir, "mine", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(mine), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mine, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Another run's staged copy, mid-install.
	staged := filepath.Join(dir, ".decisions-123", skillMarker)
	if err := os.MkdirAll(filepath.Dir(staged), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staged, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	res, err := InstallSkills(dir, Skills{"verify-submit": {"SKILL.md": []byte("x")}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Removed) != 1 || res.Removed[0] != "old-name" || res.Change != ChangeUpdated {
		t.Errorf("install = %+v; want old-name removed", res)
	}
	if _, err := os.Stat(filepath.Join(dir, "old-name")); !os.IsNotExist(err) {
		t.Errorf("old-name still there: %v", err)
	}
	if _, err := os.Stat(mine); err != nil {
		t.Errorf("the user's own skill was removed: %v", err)
	}
	if _, err := os.Stat(staged); err != nil {
		t.Errorf("another run's staged copy was removed: %v", err)
	}
}
