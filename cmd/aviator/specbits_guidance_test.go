package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// newGuidanceRepo makes a git repository with a master commit holding files
// and changes into it.
func newGuidanceRepo(t *testing.T, files map[string]string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	gitRun(t, "init", "-q", "-b", "master")
	gitRun(t, "config", "user.email", "test@example.com")
	gitRun(t, "config", "user.name", "Test")
	writeFiles(t, files)
	gitRun(t, "add", "-A")
	gitRun(t, "commit", "-q", "-m", "base")
}

func gitRun(t *testing.T, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(context.Background(), "git", args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

func writeFiles(t *testing.T, files map[string]string) {
	t.Helper()
	for p, content := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.FromSlash(p)), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.FromSlash(p), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func guidancePaths(out *guidanceResultJSON) []string {
	var paths []string
	for _, g := range out.Guidance {
		paths = append(paths, g.Path)
	}
	return paths
}

func TestCollectGuidance(t *testing.T) {
	newGuidanceRepo(t, map[string]string{
		".gitignore":                        "node_modules/\n",
		".aviator/specbits/general.md":      "---\ncategory: General\n---\nWhat changed and why.",
		".aviator/specbits/data-model.md":   "---\ncategory: \"Data model\"\npaths: [\"migrations/**\", \"src/**/models.py\"]\n---\nTables before and after.",
		".aviator/specbits/broken.md":       "---\npaths: [\"**\"]\n---\nNo category.",
		"src/src.specbits.md":               "---\ncategory: Services\n---\nService boundaries.",
		"src/payments/payments.specbits.md": "---\ncategory: Payments\npaths: [\"*.py\"]\n---\nMoney flows.",
		"web/web.specbits.md":               "---\ncategory: Frontend\n---\nScreens.",
		"src/payments/x.py":                 "x = 1\n",
		"README.md":                         "readme\n",
	})
	gitRun(t, "checkout", "-q", "-b", "feature")
	writeFiles(t, map[string]string{"src/payments/x.py": "x = 2\n"})
	gitRun(t, "commit", "-q", "-am", "change x")
	writeFiles(t, map[string]string{
		"migrations/0001.sql":                      "create table t ();\n",
		"node_modules/pkg/pkg.specbits.md":         "---\ncategory: Ignored\n---\nNever read.",
		"node_modules/pkg/index.js":                "",
		"src/payments/refunds/refunds.specbits.md": "---\ncategory: Refunds\n---\nRefund states.",
	})
	if err := os.WriteFile("README.md", []byte("edited\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	out, err := collectGuidance(context.Background(), "", false)
	if err != nil {
		t.Fatal(err)
	}
	if out.Base != "master" {
		t.Errorf("base = %q, want master", out.Base)
	}
	if want := []string{
		"README.md", "migrations/0001.sql",
		"src/payments/refunds/refunds.specbits.md", "src/payments/x.py",
	}; !slices.Equal(out.ChangedFiles, want) {
		t.Errorf("changed_files = %q\nwant %q", out.ChangedFiles, want)
	}
	wantPaths := []string{
		".aviator/specbits/general.md",
		".aviator/specbits/data-model.md",
		"src/src.specbits.md",
		"src/payments/payments.specbits.md",
		"src/payments/refunds/refunds.specbits.md",
	}
	if got := guidancePaths(out); !slices.Equal(got, wantPaths) {
		t.Errorf("guidance = %q\nwant %q", got, wantPaths)
	}
	wantWarnings := []string{
		"origin/HEAD isn't set, so changes are against master; pass --base to choose",
		".aviator/specbits/broken.md: category is missing; skipped",
	}
	if !slices.Equal(out.Warnings, wantWarnings) {
		t.Errorf("warnings = %q\nwant %q", out.Warnings, wantWarnings)
	}
	if got, want := out.Guidance[0].MatchedFiles, []string{
		"README.md", "migrations/0001.sql", "src/payments/refunds/refunds.specbits.md", "src/payments/x.py",
	}; !slices.Equal(got, want) {
		t.Errorf("general.md matched %q, want %q", got, want)
	}
	if got := out.Guidance[1].MatchedFiles; !slices.Equal(got, []string{"migrations/0001.sql"}) {
		t.Errorf("data-model.md matched %q", got)
	}
	if got := out.Guidance[3].MatchedFiles; !slices.Equal(got, []string{"src/payments/x.py"}) {
		t.Errorf("payments.specbits.md matched %q", got)
	}

	gitRun(t, "update-ref", "refs/remotes/origin/master", "master")
	gitRun(t, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/master")
	out, err = collectGuidance(context.Background(), "", false)
	if err != nil {
		t.Fatal(err)
	}
	if out.Base != "origin/master" || len(out.Warnings) != 1 {
		t.Errorf("with origin/HEAD: base = %q, warnings = %q", out.Base, out.Warnings)
	}

	out, err = collectGuidance(context.Background(), "", true)
	if err != nil {
		t.Fatal(err)
	}
	wantAll := []string{
		".aviator/specbits/general.md",
		".aviator/specbits/data-model.md",
		"src/src.specbits.md",
		"web/web.specbits.md",
		"src/payments/payments.specbits.md",
		"src/payments/refunds/refunds.specbits.md",
	}
	if got := guidancePaths(out); !slices.Equal(got, wantAll) {
		t.Errorf("--all = %q\nwant %q", got, wantAll)
	}
	data, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), `"base"`) || strings.Contains(string(data), `"changed_files"`) || !strings.Contains(string(data), `"matched_files":[]`) {
		t.Errorf("--all json = %s", data)
	}

	if _, err := collectGuidance(context.Background(), "nope", false); err == nil ||
		err.Error() != `--base "nope" isn't a commit in this repository` {
		t.Errorf("unknown base: %v", err)
	}
}

func TestCollectGuidanceNoneApply(t *testing.T) {
	newGuidanceRepo(t, map[string]string{
		".aviator/specbits/data-model.md": "---\ncategory: \"Data model\"\npaths: [\"migrations/**\"]\n---\nTables.",
		"README.md":                       "readme\n",
	})
	out, err := collectGuidance(context.Background(), "master", false)
	if err != nil {
		t.Fatal(err)
	}
	if got := formatGuidance(out, false); got != "No files changed against master, so no specbit guidance applies.\n" {
		t.Errorf("no changes: %q", got)
	}
	if data, err := json.Marshal(out); err != nil || !strings.Contains(string(data), `"changed_files":[]`) {
		t.Errorf("no changes json = %s, %v", data, err)
	}

	writeFiles(t, map[string]string{"README.md": "edited\n"})
	if out, err = collectGuidance(context.Background(), "master", false); err != nil {
		t.Fatal(err)
	}
	if got := formatGuidance(out, false); got != "No specbit guidance applies to the 1 file changed against master.\n" {
		t.Errorf("none apply: %q", got)
	}
}

func TestFormatGuidance(t *testing.T) {
	out := &guidanceResultJSON{
		Base:         "origin/master",
		ChangedFiles: []string{"a", "b", "c", "d", "e", "f", "g"},
		Guidance: []guidanceJSON{
			{
				Path: ".aviator/specbits/general.md", Category: "General", Paths: []string{},
				MatchedFiles: []string{"a", "b", "c", "d", "e", "f", "g"}, Body: "Line one.\nLine two.",
			},
			{
				Path: "src/src.specbits.md", Category: "Services", Paths: []string{"**/*.py"},
				MatchedFiles: []string{"src/a.py"},
			},
		},
	}
	want := "2 specbit guidance files for the 7 files changed against origin/master\n" +
		"\n.aviator/specbits/general.md\n" +
		"  Category: General\n" +
		"  Matches:  a, b, c, d, e and 2 more\n" +
		"\n  Line one.\n  Line two.\n" +
		"\nsrc/src.specbits.md\n" +
		"  Category: Services\n" +
		"  Paths:    **/*.py\n" +
		"  Matches:  src/a.py\n"
	if got := formatGuidance(out, false); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestCollectGuidanceOutsideRepo(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(t.TempDir()))
	if _, err := collectGuidance(context.Background(), "", false); err == nil ||
		!strings.HasPrefix(err.Error(), "aviator specbits guidance: not inside a git repository: ") ||
		!strings.Contains(err.Error(), "not a git repository") {
		t.Errorf("err = %v", err)
	}
}
