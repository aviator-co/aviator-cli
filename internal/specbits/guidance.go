// Package specbits finds a repository's specbit guidance files and works out
// which of them apply to a set of changed files.
package specbits

import (
	"bytes"
	"cmp"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"emperror.dev/errors"
	"github.com/go-git/go-git/v5/plumbing/format/gitignore"
	"go.yaml.in/yaml/v4"
)

const (
	// CentralDir holds the repository-wide guidance files.
	CentralDir = ".aviator/specbits"
	// GeneralFile is the conventional repo-wide file in CentralDir.
	GeneralFile = "general.md"
	// Suffix names a guidance file that lives next to the code it covers.
	Suffix = ".specbits.md"
)

// Guidance is one guidance file. Path is repo-relative with forward slashes.
type Guidance struct {
	Path     string
	Category string
	Paths    []string
	Body     string
}

// Central reports whether g lives in CentralDir, where its paths resolve from
// the repository root, rather than next to the code.
func (g *Guidance) Central() bool {
	return isCentral(g.Path)
}

// Dir is the repo-relative directory g's paths resolve from, "." for the
// repository root.
func (g *Guidance) Dir() string {
	if g.Central() {
		return "."
	}
	return path.Dir(g.Path)
}

// Match returns the files in changed that g applies to, in their order. With
// no paths, a central file applies to every file and one next to the code to
// every file under its directory. Paths follow .gitignore rules, resolved from
// Dir as a .gitignore in that directory would be.
func (g *Guidance) Match(changed []string) []string {
	dir := g.Dir()
	var matcher gitignore.Matcher
	if len(g.Paths) > 0 {
		var domain []string
		if dir != "." {
			domain = strings.Split(dir, "/")
		}
		patterns := make([]gitignore.Pattern, len(g.Paths))
		for i, p := range g.Paths {
			patterns[i] = gitignore.ParsePattern(p, domain)
		}
		matcher = gitignore.NewMatcher(patterns)
	}
	var out []string
	for _, f := range changed {
		var ok bool
		if matcher == nil {
			ok = dir == "." || strings.HasPrefix(f, dir+"/")
		} else {
			ok = matcher.Match(strings.Split(f, "/"), false)
		}
		if ok {
			out = append(out, f)
		}
	}
	return out
}

func isCentral(p string) bool {
	return path.Dir(p) == CentralDir && strings.HasSuffix(p, ".md") && !strings.EqualFold(path.Base(p), "README.md")
}

// IsGuidanceFile reports whether the repo-relative path p is a guidance file:
// a .md file directly in CentralDir other than its README.md, or a file named
// <name>.specbits.md anywhere else.
func IsGuidanceFile(p string) bool {
	if isCentral(p) {
		return true
	}
	return strings.HasSuffix(path.Base(p), Suffix) && !strings.HasPrefix(p, CentralDir+"/")
}

// Sort puts central files first, general.md before the rest, then the files
// next to the code from the shallowest directory down.
func Sort(gs []*Guidance) {
	slices.SortFunc(gs, func(a, b *Guidance) int {
		return cmp.Or(
			cmpBool(!a.Central(), !b.Central()),
			cmpBool(path.Base(a.Path) != GeneralFile, path.Base(b.Path) != GeneralFile),
			cmp.Compare(strings.Count(a.Path, "/"), strings.Count(b.Path, "/")),
			cmp.Compare(a.Path, b.Path),
		)
	})
}

func cmpBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case !a:
		return -1
	}
	return 1
}

type frontmatter struct {
	Category string   `yaml:"category"`
	Paths    []string `yaml:"paths"`
}

// Parse reads the guidance file at the repo-relative path p. An error means
// the file can't be used; warnings are problems it applies in spite of.
func Parse(p string, content []byte) (*Guidance, []string, error) {
	text := strings.ReplaceAll(string(bytes.TrimPrefix(content, []byte("\xef\xbb\xbf"))), "\r\n", "\n")
	lines := strings.Split(text, "\n")
	if strings.TrimSpace(lines[0]) != "---" {
		return nil, nil, errors.New("no frontmatter; the file must start with a --- line")
	}
	end := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			end = i
			break
		}
	}
	if end < 0 {
		return nil, nil, errors.New("the frontmatter has no closing --- line")
	}
	raw := []byte(strings.Join(lines[1:end], "\n"))

	var keys map[string]any
	if err := yaml.Unmarshal(raw, &keys); err != nil {
		return nil, nil, errors.Wrap(err, "invalid frontmatter")
	}
	var fm frontmatter
	if err := yaml.Unmarshal(raw, &fm); err != nil {
		return nil, nil, errors.Wrap(err, "invalid frontmatter (category is a string, paths a list of globs)")
	}
	var warnings []string
	for _, k := range slices.Sorted(maps.Keys(keys)) {
		if k != "category" && k != "paths" {
			warnings = append(warnings, fmt.Sprintf("unknown frontmatter key %q ignored", k))
		}
	}

	g := &Guidance{
		Path:     p,
		Category: strings.TrimSpace(fm.Category),
		Body:     strings.TrimSpace(strings.Join(lines[end+1:], "\n")),
	}
	if g.Category == "" {
		return nil, nil, errors.New("category is missing")
	}
	for _, pattern := range fm.Paths {
		pattern = strings.TrimSpace(pattern)
		if err := validatePattern(pattern); err != nil {
			return nil, nil, err
		}
		g.Paths = append(g.Paths, pattern)
	}
	return g, warnings, nil
}

func validatePattern(pattern string) error {
	p := strings.TrimSuffix(strings.TrimPrefix(pattern, "!"), "/")
	if strings.Trim(p, "/") == "" {
		return errors.New("paths has a blank entry")
	}
	for seg := range strings.SplitSeq(strings.TrimPrefix(p, "/"), "/") {
		if seg == "" || seg == "." || seg == ".." {
			return errors.Errorf("paths has %q, which can never match: a pattern can't have empty, . or .. parts", pattern)
		}
		if _, err := path.Match(seg, ""); err != nil {
			return errors.Errorf("paths has an invalid glob %q", pattern)
		}
	}
	return nil
}

// Load reads and parses every guidance file among files, repo-relative paths
// under root, and returns them sorted. A file that can't be read or parsed is
// left out with a warning naming it; one listed but missing from the working
// tree, like a deletion not yet committed, is skipped.
func Load(root string, files []string) ([]*Guidance, []string) {
	var out []*Guidance
	var warnings []string
	for _, p := range files {
		if !IsGuidanceFile(p) {
			continue
		}
		content, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(p)))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("%s: %v", p, err))
			continue
		}
		g, ws, err := Parse(p, content)
		for _, w := range ws {
			warnings = append(warnings, p+": "+w)
		}
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("%s: %v; skipped", p, err))
			continue
		}
		out = append(out, g)
	}
	Sort(out)
	return out, warnings
}
