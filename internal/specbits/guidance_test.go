package specbits

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	for _, tc := range []struct {
		name     string
		content  string
		want     *Guidance
		warnings []string
		err      string
	}{
		{
			name:    "category, paths, and body",
			content: "---\ncategory: \"Data model\"\npaths: [\"migrations/**\", \"src/**/models.py\"]\n---\nThe table before and after.\n\nAnd backfills.\n",
			want: &Guidance{
				Category: "Data model", Paths: []string{"migrations/**", "src/**/models.py"},
				Body: "The table before and after.\n\nAnd backfills.",
			},
		},
		{
			name:    "block list paths, CRLF, and a BOM",
			content: "\ufeff---\r\ncategory: API\r\npaths:\r\n  - api/**\r\n---\r\nEndpoints.\r\n",
			want:    &Guidance{Category: "API", Paths: []string{"api/**"}, Body: "Endpoints."},
		},
		{
			name:    "no paths",
			content: "---\ncategory: General\n---\nAlways.",
			want:    &Guidance{Category: "General", Body: "Always."},
		},
		{
			name:    "empty body",
			content: "---\ncategory: General\n---\n",
			want:    &Guidance{Category: "General"},
		},
		{
			name:     "unknown keys warn but apply",
			content:  "---\ncategory: General\npath: src/**\ntitle: x\n---\nBody",
			want:     &Guidance{Category: "General", Body: "Body"},
			warnings: []string{`unknown frontmatter key "path" ignored`, `unknown frontmatter key "title" ignored`},
		},
		{name: "no frontmatter", content: "# Data model\n\nProse.", err: "no frontmatter; the file must start with a --- line"},
		{name: "unclosed frontmatter", content: "---\ncategory: General\nBody", err: "the frontmatter has no closing --- line"},
		{name: "missing category", content: "---\npaths: [\"src/**\"]\n---\nBody", err: "category is missing"},
		{name: "blank category", content: "---\ncategory: \"  \"\n---\nBody", err: "category is missing"},
		{name: "empty frontmatter", content: "---\n---\nBody", err: "category is missing"},
		{name: "invalid yaml", content: "---\ncategory: [unclosed\n---\n", err: "invalid frontmatter"},
		{name: "frontmatter not a mapping", content: "---\n- a\n---\n", err: "invalid frontmatter"},
		{name: "paths not a list", content: "---\ncategory: A\npaths: src/**\n---\n", err: "paths a list of globs"},
		{
			name:    "patterns are kept as written",
			content: "---\ncategory: A\npaths: [\" /src/api/** \", \"!tests/\", \"*.py\"]\n---\n",
			want:    &Guidance{Category: "A", Paths: []string{"/src/api/**", "!tests/", "*.py"}},
		},
		{name: "blank glob", content: "---\ncategory: A\npaths: [\"\"]\n---\n", err: "paths has a blank entry"},
		{name: "bare slash", content: "---\ncategory: A\npaths: [\"/\"]\n---\n", err: "paths has a blank entry"},
		{name: "bare bang", content: "---\ncategory: A\npaths: [\"!\"]\n---\n", err: "paths has a blank entry"},
		{name: "bad glob", content: "---\ncategory: A\npaths: [\"src/[\"]\n---\n", err: `paths has an invalid glob "src/["`},
		{name: "parent directory", content: "---\ncategory: A\npaths: [\"../shared/*.ts\"]\n---\n", err: `paths has "../shared/*.ts", which can never match`},
		{name: "double slash", content: "---\ncategory: A\npaths: [\"//x\"]\n---\n", err: `paths has "//x", which can never match`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, warnings, err := Parse(".aviator/specbits/x.md", []byte(tc.content))
			if tc.err != "" {
				if err == nil || !strings.Contains(err.Error(), tc.err) {
					t.Fatalf("err = %v, want %q", err, tc.err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if g.Category != tc.want.Category || g.Body != tc.want.Body || !slices.Equal(g.Paths, tc.want.Paths) {
				t.Errorf("got %+v, want %+v", g, tc.want)
			}
			if !slices.Equal(warnings, tc.warnings) {
				t.Errorf("warnings = %q, want %q", warnings, tc.warnings)
			}
		})
	}
}

func TestIsGuidanceFile(t *testing.T) {
	for p, want := range map[string]bool{
		".aviator/specbits/general.md":           true,
		".aviator/specbits/data-model.md":        true,
		".aviator/specbits/README.md":            false,
		".aviator/specbits/readme.md":            false,
		".aviator/specbits/ReadMe.MD":            false,
		"src/README.md.specbits.md":              true,
		".aviator/specbits/nested/x.md":          false,
		".aviator/specbits/notes.txt":            false,
		".aviator/specbits/api.specbits.md":      true,
		".aviator/specbits/nested/a.specbits.md": false,
		"src/payments/payments.specbits.md":      true,
		"root.specbits.md":                       true,
		"src/README.md":                          false,
		"src/specbits.md":                        false,
		"docs/.aviator/specbits/general.md":      false,
	} {
		if got := IsGuidanceFile(p); got != want {
			t.Errorf("IsGuidanceFile(%q) = %v, want %v", p, got, want)
		}
	}
}

func TestMatch(t *testing.T) {
	changed := []string{
		"README.md",
		"migrations/0001_init.sql",
		"migrations/2026/0002_add.sql",
		"src/models.py",
		"src/payments/models.py",
		"src/payments/refunds/flow.py",
		"src/payments/x.py",
		"src/paymentsx/y.py",
		"web/app.tsx",
	}
	for _, tc := range []struct {
		name  string
		g     Guidance
		want  []string
		empty bool
	}{
		{
			name: "central without paths applies to every change",
			g:    Guidance{Path: ".aviator/specbits/general.md"},
			want: changed,
		},
		{
			name: "central globs are relative to the root, ** spans directories",
			g:    Guidance{Path: ".aviator/specbits/data.md", Paths: []string{"migrations/**", "src/**/models.py"}},
			want: []string{"migrations/0001_init.sql", "migrations/2026/0002_add.sql", "src/models.py", "src/payments/models.py"},
		},
		{
			name: "central single star stays in one directory",
			g:    Guidance{Path: ".aviator/specbits/data.md", Paths: []string{"migrations/*.sql"}},
			want: []string{"migrations/0001_init.sql"},
		},
		{
			name: "central pattern without a slash matches at any depth",
			g:    Guidance{Path: ".aviator/specbits/python.md", Paths: []string{"*.py"}},
			want: []string{"src/models.py", "src/payments/models.py", "src/payments/refunds/flow.py", "src/payments/x.py", "src/paymentsx/y.py"},
		},
		{
			name: "central leading ** matches at any depth",
			g:    Guidance{Path: ".aviator/specbits/data.md", Paths: []string{"**/models.py"}},
			want: []string{"src/models.py", "src/payments/models.py"},
		},
		{
			name: "central trailing slash means everything under it",
			g:    Guidance{Path: ".aviator/specbits/web.md", Paths: []string{"web/"}},
			want: []string{"web/app.tsx"},
		},
		{
			name: "trailing slash without a leading one matches the directory at any depth",
			g:    Guidance{Path: ".aviator/specbits/refunds.md", Paths: []string{"refunds/"}},
			want: []string{"src/payments/refunds/flow.py"},
		},
		{
			name: "a pattern with a slash in the middle is anchored",
			g:    Guidance{Path: ".aviator/specbits/payments.md", Paths: []string{"payments/*.py", "src/payments"}},
			want: []string{"src/payments/models.py", "src/payments/refunds/flow.py", "src/payments/x.py"},
		},
		{
			name: "! excludes, and the last pattern that matches wins",
			g: Guidance{
				Path:  ".aviator/specbits/payments.md",
				Paths: []string{"src/", "!src/payments/", "src/payments/x.py", "!src/models.py"},
			},
			want: []string{"src/payments/x.py", "src/paymentsx/y.py"},
		},
		{
			name:  "only ! patterns match nothing",
			g:     Guidance{Path: ".aviator/specbits/data.md", Paths: []string{"!migrations/"}},
			empty: true,
		},
		{
			name: "next to code without paths covers its directory recursively",
			g:    Guidance{Path: "src/payments/payments.specbits.md"},
			want: []string{"src/payments/models.py", "src/payments/refunds/flow.py", "src/payments/x.py"},
		},
		{
			name: "next to code globs are relative to its directory",
			g:    Guidance{Path: "src/payments/payments.specbits.md", Paths: []string{"**/*.py"}},
			want: []string{"src/payments/models.py", "src/payments/refunds/flow.py", "src/payments/x.py"},
		},
		{
			name: "next to code pattern without a slash matches only under its directory",
			g:    Guidance{Path: "src/payments/payments.specbits.md", Paths: []string{"*.py"}},
			want: []string{"src/payments/models.py", "src/payments/refunds/flow.py", "src/payments/x.py"},
		},
		{
			name: "next to code leading slash anchors to its directory",
			g:    Guidance{Path: "src/payments/payments.specbits.md", Paths: []string{"/*.py"}},
			want: []string{"src/payments/models.py", "src/payments/x.py"},
		},
		{
			name: "next to code trailing slash",
			g:    Guidance{Path: "src/payments/payments.specbits.md", Paths: []string{"refunds/"}},
			want: []string{"src/payments/refunds/flow.py"},
		},
		{
			name: "next to code never matches outside its directory",
			g:    Guidance{Path: "src/payments/payments.specbits.md", Paths: []string{"models.py", "web/", "**/*.sql"}},
			want: []string{"src/payments/models.py"},
		},
		{
			name: "next to code at the root covers everything",
			g:    Guidance{Path: "root.specbits.md"},
			want: changed,
		},
		{
			name:  "nothing matches",
			g:     Guidance{Path: "docs/docs.specbits.md"},
			empty: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.g.Match(changed)
			if tc.empty {
				if len(got) != 0 {
					t.Errorf("got %q, want none", got)
				}
				return
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("got %q\nwant %q", got, tc.want)
			}
		})
	}
}

// TestLoadAdditiveAndSorted checks every file that applies is kept, nested
// ones included, in the order central (general.md first) then shallowest
// first, and that broken files are warnings, not failures.
func TestLoadAdditiveAndSorted(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		".aviator/specbits/zeta.md":         "---\ncategory: Zeta\n---\nZ",
		".aviator/specbits/general.md":      "---\ncategory: General\n---\nG",
		".aviator/specbits/broken.md":       "no frontmatter",
		".aviator/specbits/README.md":       "# What goes here\n\nNo frontmatter, and no warning.",
		"src/payments/payments.specbits.md": "---\ncategory: Payments\n---\nP",
		"src/src.specbits.md":               "---\ncategory: Services\npaths: [\"**/*.py\"]\n---\nS",
		"src/odd.specbits.md":               "---\ncategory: A\nowner: x\n---\nO",
		"src/README.md":                     "not guidance",
	}
	var paths []string
	for p, content := range files {
		full := filepath.Join(root, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	paths = append(paths, "src/deleted.specbits.md")
	slices.Sort(paths)

	gs, warnings := Load(root, paths)
	var got []string
	for _, g := range gs {
		got = append(got, g.Path)
	}
	want := []string{
		".aviator/specbits/general.md",
		".aviator/specbits/zeta.md",
		"src/odd.specbits.md",
		"src/src.specbits.md",
		"src/payments/payments.specbits.md",
	}
	if !slices.Equal(got, want) {
		t.Errorf("loaded %q\nwant %q", got, want)
	}
	wantWarnings := []string{
		".aviator/specbits/broken.md: no frontmatter; the file must start with a --- line; skipped",
		`src/odd.specbits.md: unknown frontmatter key "owner" ignored`,
	}
	if !slices.Equal(warnings, wantWarnings) {
		t.Errorf("warnings = %q\nwant %q", warnings, wantWarnings)
	}

	var applied []string
	for _, g := range gs {
		if len(g.Match([]string{"src/payments/x.py"})) > 0 {
			applied = append(applied, g.Path)
		}
	}
	wantApplied := []string{
		".aviator/specbits/general.md", ".aviator/specbits/zeta.md",
		"src/odd.specbits.md", "src/src.specbits.md", "src/payments/payments.specbits.md",
	}
	if !slices.Equal(applied, wantApplied) {
		t.Errorf("applied to src/payments/x.py: %q\nwant %q", applied, wantApplied)
	}
}

// TestMatchGlobCharactersInDirectory checks a directory name with glob
// characters, as Next.js routes have, is matched literally and only the
// file's own paths are globs.
func TestMatchGlobCharactersInDirectory(t *testing.T) {
	for _, tc := range []struct {
		dir     string
		paths   []string
		changed []string
		want    []string
	}{
		{
			dir:     "frontend/app/[id]",
			paths:   []string{"*.tsx"},
			changed: []string{"frontend/app/[id]/page.tsx", "frontend/app/[id]/util.ts", "frontend/app/i/page.tsx"},
			want:    []string{"frontend/app/[id]/page.tsx"},
		},
		{
			dir:     "frontend/app/[...slug]",
			paths:   []string{"**/*.tsx"},
			changed: []string{"frontend/app/[...slug]/page.tsx", "frontend/app/[...slug]/a/b.tsx", "frontend/app/s/page.tsx"},
			want:    []string{"frontend/app/[...slug]/page.tsx", "frontend/app/[...slug]/a/b.tsx"},
		},
		{
			dir:     "frontend/app/[[...slug]]",
			paths:   []string{"page.tsx", "layout.ts*"},
			changed: []string{"frontend/app/[[...slug]]/page.tsx", "frontend/app/[[...slug]]/layout.ts", "frontend/app/[[...slug]]/x.tsx"},
			want:    []string{"frontend/app/[[...slug]]/page.tsx", "frontend/app/[[...slug]]/layout.ts"},
		},
		{
			dir:     "src/{x}",
			paths:   []string{"*.go"},
			changed: []string{"src/{x}/a.go", "src/x/a.go"},
			want:    []string{"src/{x}/a.go"},
		},
		{
			dir:     "src/odd[dir",
			paths:   []string{"*.go"},
			changed: []string{"src/odd[dir/a.go", "src/oddxdir/a.go"},
			want:    []string{"src/odd[dir/a.go"},
		},
		{
			dir:     `src/back\slash*?`,
			paths:   []string{"*.go"},
			changed: []string{`src/back\slash*?/a.go`, "src/backslash/a.go"},
			want:    []string{`src/back\slash*?/a.go`},
		},
	} {
		t.Run(tc.dir, func(t *testing.T) {
			content := "---\ncategory: Routes\npaths: [" + `"` + strings.Join(tc.paths, `", "`) + `"` + "]\n---\nBody"
			g, _, err := Parse(tc.dir+"/route.specbits.md", []byte(content))
			if err != nil {
				t.Fatal(err)
			}
			if got := g.Match(tc.changed); !slices.Equal(got, tc.want) {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// TestMatchLeadingSlash checks a leading / anchors a pattern to the
// repository root for a central file and to the file's directory for one next
// to the code, and that without it the same pattern matches at any depth.
func TestMatchLeadingSlash(t *testing.T) {
	changed := []string{"src/api/a.go", "svc/src/api/b.go", "svc/c.go"}
	for _, tc := range []struct {
		path, pattern string
		want          []string
	}{
		{path: ".aviator/specbits/api.md", pattern: "/src/api/", want: []string{"src/api/a.go"}},
		{path: "svc/svc.specbits.md", pattern: "/src/api/", want: []string{"svc/src/api/b.go"}},
		{path: ".aviator/specbits/api.md", pattern: "api/", want: []string{"src/api/a.go", "svc/src/api/b.go"}},
		{path: ".aviator/specbits/api.md", pattern: "/*.go"},
		{path: "svc/svc.specbits.md", pattern: "/*.go", want: []string{"svc/c.go"}},
	} {
		t.Run(tc.path+" "+tc.pattern, func(t *testing.T) {
			g, _, err := Parse(tc.path, []byte("---\ncategory: API\npaths: [\""+tc.pattern+"\"]\n---\n"))
			if err != nil {
				t.Fatal(err)
			}
			if got := g.Match(changed); !slices.Equal(got, tc.want) {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}
