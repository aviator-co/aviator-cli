package adapter

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"emperror.dev/errors"
)

// SkillsAgent is an agent that loads skills from a directory, so the CLI can
// install /verify-submit for it. Claude Code gets it through its plugin instead.
type SkillsAgent interface {
	// SkillsDir is where the CLI installs the agent's skills, or "" when it
	// doesn't.
	SkillsDir() string
}

// skillsSource is overridden in tests.
var skillsSource = "https://codeload.github.com/aviator-co/agent-plugins/tar.gz/HEAD"

const (
	skillsPrefix = "aviator/skills/"
	// skillMarker marks a skill directory the CLI wrote: uninstall removes only
	// those, and the background refresh runs only when one is present.
	skillMarker   = ".aviator-cli"
	maxSkillBytes = 4 << 20
)

// userSkillsDir is ~/.agents/skills, which Codex and Cursor both read, so one
// copy serves both.
func userSkillsDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".agents", "skills")
}

// Skills maps each skill's name to its files, by slash path within the skill.
type Skills map[string]map[string][]byte

func (s Skills) Names() []string { return slices.Sorted(maps.Keys(s)) }

// FetchSkills downloads the Aviator plugin's skills from agent-plugins.
func FetchSkills(ctx context.Context) (Skills, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, skillsSource, nil)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, errors.Wrap(err, "downloading the Aviator skills")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.Errorf("downloading the Aviator skills: %s", resp.Status)
	}
	return readSkills(resp.Body)
}

func readSkills(r io.Reader) (Skills, error) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return nil, errors.Wrap(err, "reading the Aviator skills")
	}
	tr := tar.NewReader(gz)
	skills := Skills{}
	total := 0
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, errors.Wrap(err, "reading the Aviator skills")
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		// GitHub's archive puts everything under one <repo>-<ref>/ directory.
		_, rel, ok := strings.Cut(hdr.Name, "/")
		if !ok || !strings.HasPrefix(rel, skillsPrefix) {
			continue
		}
		name, file, ok := strings.Cut(strings.TrimPrefix(rel, skillsPrefix), "/")
		if !ok || !fs.ValidPath(name) || !fs.ValidPath(file) || file == skillMarker {
			continue
		}
		total += int(hdr.Size)
		if total > maxSkillBytes {
			return nil, errors.New("the Aviator skills archive is larger than expected")
		}
		data, err := io.ReadAll(io.LimitReader(tr, hdr.Size))
		if err != nil {
			return nil, errors.Wrap(err, "reading the Aviator skills")
		}
		if skills[name] == nil {
			skills[name] = map[string][]byte{}
		}
		skills[name][file] = data
	}
	for name, files := range skills {
		if _, ok := files["SKILL.md"]; !ok {
			delete(skills, name)
		}
	}
	if len(skills) == 0 {
		return nil, errors.New("no skills found in the Aviator plugin")
	}
	return skills, nil
}

// SkillsResult is what InstallSkills did. Kept lists skills left alone because
// a directory of the same name in dir isn't one the CLI wrote.
type SkillsResult struct {
	Change    Change
	Installed []string
	Kept      []string
	Removed   []string
}

// InstallSkills writes each skill into dir, replacing an earlier copy of it.
func InstallSkills(dir string, skills Skills) (SkillsResult, error) {
	res := SkillsResult{Change: ChangeNone}
	for _, name := range skills.Names() {
		c, err := installSkill(filepath.Join(dir, name), skills[name])
		if errors.Is(err, errNotOurs) {
			res.Kept = append(res.Kept, name)
			continue
		}
		if err != nil {
			return SkillsResult{}, err
		}
		res.Installed = append(res.Installed, name)
		if c == ChangeUpdated || (c == ChangeAdded && res.Change == ChangeNone) {
			res.Change = c
		}
	}
	removed, err := pruneSkills(dir, skills)
	if err != nil {
		return SkillsResult{}, err
	}
	if len(removed) > 0 {
		res.Removed = removed
		res.Change = ChangeUpdated
	}
	return res, nil
}

// pruneSkills removes the CLI-written skills agent-plugins no longer has, which
// would otherwise linger with their old instructions.
func pruneSkills(dir string, skills Skills) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	var removed []string
	for _, e := range entries {
		if isStaging(e.Name()) {
			continue
		}
		if _, ok := skills[e.Name()]; ok {
			continue
		}
		skill := filepath.Join(dir, e.Name())
		if _, err := os.Stat(filepath.Join(skill, skillMarker)); err != nil {
			continue
		}
		if err := os.RemoveAll(skill); err != nil {
			return nil, errors.WithStack(err)
		}
		removed = append(removed, e.Name())
	}
	return removed, nil
}

var errNotOurs = errors.Sentinel("not an Aviator skill")

func installSkill(target string, files map[string][]byte) (Change, error) {
	want := maps.Clone(files)
	want[skillMarker] = nil
	have, err := readTree(target)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return ChangeNone, err
	case treesEqual(have, want):
		return ChangeNone, nil
	case !ownSkill(have, files):
		return ChangeNone, errNotOurs
	}

	parent := filepath.Dir(target)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return ChangeNone, errors.WithStack(err)
	}
	staged, err := os.MkdirTemp(parent, "."+filepath.Base(target)+"-")
	if err != nil {
		return ChangeNone, errors.WithStack(err)
	}
	defer func() { _ = os.RemoveAll(staged) }()
	for file, data := range want {
		p := filepath.Join(staged, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return ChangeNone, errors.WithStack(err)
		}
		if err := os.WriteFile(p, data, 0o600); err != nil {
			return ChangeNone, errors.WithStack(err)
		}
	}
	if err := os.Chmod(staged, 0o755); err != nil {
		return ChangeNone, errors.WithStack(err)
	}

	change := ChangeAdded
	if have != nil {
		change = ChangeUpdated
		if err := os.RemoveAll(target); err != nil {
			return ChangeNone, errors.WithStack(err)
		}
	}
	if err := os.Rename(staged, target); err != nil {
		// Another run, such as the background refresh, may have just written
		// the same skill here.
		if now, rerr := readTree(target); rerr == nil && treesEqual(now, want) {
			return change, nil
		}
		return ChangeNone, errors.WithStack(err)
	}
	return change, nil
}

// ownSkill accepts a copy the CLI wrote, or one identical to the fetched
// skill, so a user's own skill of the same name is never replaced.
func ownSkill(have, files map[string][]byte) bool {
	if _, ok := have[skillMarker]; ok {
		return true
	}
	return treesEqual(have, files)
}

// OldSkillCopies lists the copies of verify-submit that earlier setup
// instructions put in Codex's and Cursor's own skills directories, user-level
// or in the repo, which now duplicate the one in userSkillsDir.
func OldSkillCopies(repoRoot string) []string {
	var dirs []string
	if home, err := os.UserHomeDir(); err == nil {
		codex := filepath.Join(home, ".codex")
		if v := os.Getenv("CODEX_HOME"); v != "" {
			codex = v
		}
		dirs = append(dirs, codex, filepath.Join(home, ".cursor"))
	}
	if repoRoot != "" {
		dirs = append(dirs, filepath.Join(repoRoot, ".cursor"))
	}
	var found []string
	for _, dir := range dirs {
		p := filepath.Join(dir, "skills", "verify-submit")
		if info, err := os.Stat(p); err == nil && info.IsDir() { //nolint:gosec // CODEX_HOME is the user's own setting
			found = append(found, p)
		}
	}
	return found
}

// HasInstalledSkills reports whether dir holds a skill the CLI wrote.
func HasInstalledSkills(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if isStaging(e.Name()) {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, e.Name(), skillMarker)); err == nil {
			return true
		}
	}
	return false
}

// UninstallSkills removes the skills the CLI wrote into dir.
func UninstallSkills(dir string) (Change, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return ChangeNone, nil
	}
	if err != nil {
		return ChangeNone, errors.WithStack(err)
	}
	result := ChangeNone
	for _, e := range entries {
		if isStaging(e.Name()) {
			continue
		}
		skill := filepath.Join(dir, e.Name())
		if _, err := os.Stat(filepath.Join(skill, skillMarker)); err != nil {
			continue
		}
		if err := os.RemoveAll(skill); err != nil {
			return ChangeNone, errors.WithStack(err)
		}
		result = ChangeRemoved
	}
	return result, nil
}

// isStaging matches the dot-prefixed dirs installSkill stages a skill in, which
// carry the marker before they're renamed into place; skill names never start
// with a dot.
func isStaging(name string) bool { return strings.HasPrefix(name, ".") }

func readTree(dir string) (map[string][]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	tree := map[string][]byte{}
	err = fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := root.ReadFile(p)
		if err != nil {
			return err
		}
		tree[p] = data
		return nil
	})
	return tree, errors.WithStack(err)
}

func treesEqual(a, b map[string][]byte) bool {
	return maps.EqualFunc(a, b, bytes.Equal)
}
