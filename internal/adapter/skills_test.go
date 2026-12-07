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

	if c, _, err := InstallSkills(dir, skills); err != nil || c != ChangeAdded {
		t.Fatalf("first install = %v, %v; want added", c, err)
	}
	if c, _, err := InstallSkills(dir, skills); err != nil || c != ChangeNone {
		t.Fatalf("second install = %v, %v; want none", c, err)
	}

	skills["verify-submit"] = map[string][]byte{"SKILL.md": []byte("v2")}
	if c, _, err := InstallSkills(dir, skills); err != nil || c != ChangeUpdated {
		t.Fatalf("update = %v, %v; want updated", c, err)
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

	skills := Skills{"decisions": {"SKILL.md": []byte("Aviator decisions")}}
	_, kept, err := InstallSkills(dir, skills)
	if err != nil {
		t.Fatal(err)
	}
	if len(kept) != 1 || kept[0] != "decisions" {
		t.Errorf("kept = %v, want [decisions]", kept)
	}
	if got, _ := os.ReadFile(mine); string(got) != "my own decisions skill" {
		t.Errorf("SKILL.md = %q, want it untouched", got)
	}
}

func TestInstallSkillsReplacesAHandCopiedAviatorSkill(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "verify-submit", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(old), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(old, []byte("Submit to Aviator (old copy)"), 0o600); err != nil {
		t.Fatal(err)
	}

	c, kept, err := InstallSkills(dir, Skills{"verify-submit": {"SKILL.md": []byte("new")}})
	if err != nil || c != ChangeUpdated || len(kept) != 0 {
		t.Fatalf("install = %v, %v, %v; want updated", c, kept, err)
	}
}

func TestUninstallSkillsRemovesOnlyOurs(t *testing.T) {
	dir := t.TempDir()
	if _, _, err := InstallSkills(dir, Skills{"verify-submit": {"SKILL.md": []byte("x")}}); err != nil {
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
