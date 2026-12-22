// Package skills fetches the Aviator plugin's agent skills, for agents that
// don't have the plugin installed, and the onboarding walkthroughs that sit
// beside them in the same repository.
package skills

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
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

var source = "https://codeload.github.com/aviator-co/agent-plugins/tar.gz/HEAD"

const (
	skillsPrefix = "aviator/skills/"
	// The walkthroughs aren't plugin skills, so nothing installs them: they're
	// stored under a dot directory that isn't listed as a skill.
	onboardingPrefix = "onboarding/"
	onboardingDir    = ".onboarding"
	maxBytes         = 4 << 20
	etagFile         = ".etag"
	// keepFor is how long a superseded copy survives, so a session still
	// reading one isn't cut off when another session fetches a newer one.
	keepFor = 24 * time.Hour
)

// Skill is a fetched skill on disk.
type Skill struct {
	Dir string
	// FetchErr is set when the download failed and Dir is an earlier copy.
	FetchErr error
}

// Find returns where the named skill is, downloading the skills again only
// when they changed since the last download, and falling back to that copy
// when the download fails.
func Find(ctx context.Context, name string) (Skill, error) {
	root, err := cacheRoot()
	if err != nil {
		return Skill{}, err
	}
	return find(ctx, root, name)
}

// Walkthrough is a fetched onboarding walkthrough on disk.
type Walkthrough struct {
	Path string
	// FetchErr is set when the download failed and Path is in an earlier copy.
	FetchErr error
}

// FindWalkthrough returns where the named onboarding walkthrough is, fetched
// the same way as the skills.
func FindWalkthrough(ctx context.Context, name string) (Walkthrough, error) {
	root, err := cacheRoot()
	if err != nil {
		return Walkthrough{}, err
	}
	return findWalkthrough(ctx, root, name)
}

func cacheRoot() (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", errors.WithStack(err)
	}
	return filepath.Join(cache, "aviator", "skills"), nil
}

// Name turns the way a skill is written in another skill, such as
// /aviator:decisions, into its name.
func Name(arg string) string {
	return strings.TrimPrefix(strings.TrimPrefix(arg, "/"), "aviator:")
}

func find(ctx context.Context, root, name string) (Skill, error) {
	dir, fetchErr, err := current(ctx, root, false)
	if err != nil {
		return Skill{}, err
	}
	res := Skill{Dir: dir, FetchErr: fetchErr}
	if _, err := os.Stat(filepath.Join(res.Dir, name, "SKILL.md")); err != nil {
		if res.FetchErr != nil {
			return Skill{}, errors.Errorf("no Aviator skill named %q in the last downloaded copy, "+
				"which may be out of date (%v); available: %s",
				name, res.FetchErr, strings.Join(names(res.Dir), ", "))
		}
		return Skill{}, errors.Errorf("no Aviator skill named %q; available: %s",
			name, strings.Join(names(res.Dir), ", "))
	}
	res.Dir = filepath.Join(res.Dir, name)
	return res, nil
}

func findWalkthrough(ctx context.Context, root, name string) (Walkthrough, error) {
	rel := filepath.Join(onboardingDir, name+".md")
	dir, fetchErr, err := current(ctx, root, false)
	if err != nil {
		return Walkthrough{}, err
	}
	// A copy stored before the CLI kept walkthroughs has no .onboarding
	// directory, while its ETag still matches, so download it again whole.
	// Every copy stored since has the directory, even when upstream has no
	// walkthroughs, so this happens once.
	if _, statErr := os.Stat(filepath.Join(dir, onboardingDir)); statErr != nil && fetchErr == nil {
		dir, fetchErr, err = current(ctx, root, true)
		if err != nil {
			return Walkthrough{}, err
		}
	}
	path := filepath.Join(dir, rel)
	if _, err := os.Stat(path); err != nil {
		if fetchErr != nil {
			return Walkthrough{}, errors.Errorf("no Aviator onboarding walkthrough named %q in the last "+
				"downloaded copy, which may be out of date (%v)", name, fetchErr)
		}
		return Walkthrough{}, errors.Errorf("no Aviator onboarding walkthrough named %q", name)
	}
	return Walkthrough{Path: path, FetchErr: fetchErr}, nil
}

// current returns the newest stored copy, downloading it again first when it
// changed, or always when force is set. fetchErr is set when the download
// failed and dir is an earlier copy.
func current(ctx context.Context, root string, force bool) (dir string, fetchErr, err error) {
	latest := newest(root)
	var etag string
	if latest != "" && !force {
		data, _ := os.ReadFile(filepath.Join(latest, etagFile))
		etag = string(data)
	}
	files, version, newEtag, err := fetch(ctx, etag)
	switch {
	case err != nil && latest == "":
		return "", nil, err
	case err != nil:
		touch(latest)
		return latest, err, nil
	case files == nil:
		touch(latest)
		return latest, nil, nil
	}
	stored, err := store(root, version, newEtag, files)
	switch {
	case err != nil && latest == "":
		return "", nil, err
	case err != nil:
		touch(latest)
		return latest, err, nil
	}
	prune(root, stored)
	return stored, nil, nil
}

// fetch returns nil files when the skills still match etag.
func fetch(ctx context.Context, etag string) (files map[string][]byte, version, newEtag string, err error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return nil, "", "", errors.WithStack(err)
	}
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, "", "", errors.Wrap(err, "downloading the Aviator skills")
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusNotModified:
		return nil, "", "", nil
	case http.StatusOK:
	default:
		return nil, "", "", errors.Errorf("downloading the Aviator skills: %s", resp.Status)
	}
	files, version, err = read(io.LimitReader(resp.Body, maxBytes))
	return files, version, resp.Header.Get("ETag"), err
}

// read returns the skills' files by slash path under aviator/skills/, the
// walkthroughs under .onboarding/, and a version that changes whenever any of
// them does.
func read(r io.Reader) (map[string][]byte, string, error) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return nil, "", errors.Wrap(err, "reading the Aviator skills")
	}
	tr := tar.NewReader(gz)
	files := map[string][]byte{}
	total := 0
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, "", errors.Wrap(err, "reading the Aviator skills")
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		// GitHub's archive puts everything under one <repo>-<ref>/ directory.
		_, rel, ok := strings.Cut(hdr.Name, "/")
		if !ok {
			continue
		}
		var path string
		switch {
		case strings.HasPrefix(rel, skillsPrefix):
			path = strings.TrimPrefix(rel, skillsPrefix)
			if !fs.ValidPath(path) || !strings.Contains(path, "/") || strings.HasPrefix(path, ".") {
				continue
			}
		case strings.HasPrefix(rel, onboardingPrefix):
			name := strings.TrimPrefix(rel, onboardingPrefix)
			if !fs.ValidPath(name) || strings.Contains(name, "/") || !strings.HasSuffix(name, ".md") {
				continue
			}
			path = onboardingDir + "/" + name
		default:
			continue
		}
		total += int(hdr.Size)
		if total > maxBytes {
			return nil, "", errors.New("the Aviator skills archive is larger than expected")
		}
		data, err := io.ReadAll(io.LimitReader(tr, hdr.Size))
		if err != nil {
			return nil, "", errors.Wrap(err, "reading the Aviator skills")
		}
		files[path] = data
	}
	h := sha256.New()
	hasSkill := false
	for _, path := range slices.Sorted(maps.Keys(files)) {
		skill, _, _ := strings.Cut(path, "/")
		if skill != onboardingDir {
			if _, ok := files[skill+"/SKILL.md"]; !ok {
				delete(files, path)
				continue
			}
			hasSkill = true
		}
		h.Write([]byte(path))
		h.Write([]byte{0})
		h.Write(files[path])
		h.Write([]byte{0})
	}
	if !hasSkill {
		return nil, "", errors.New("no skills found in the Aviator plugin")
	}
	return files, hex.EncodeToString(h.Sum(nil))[:16], nil
}

// store writes files into root/version, whose skill files are never rewritten
// once it exists, so a session reading them can't see a half-written copy.
func store(root, version, etag string, files map[string][]byte) (string, error) {
	dir := filepath.Join(root, version)
	if _, err := os.Stat(dir); err == nil {
		_ = os.MkdirAll(filepath.Join(dir, onboardingDir), 0o755)
		_ = os.WriteFile(filepath.Join(dir, etagFile), []byte(etag), 0o600)
		touch(dir)
		return dir, nil
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", errors.WithStack(err)
	}
	tmp, err := os.MkdirTemp(root, ".tmp-")
	if err != nil {
		return "", errors.WithStack(err)
	}
	if err := os.MkdirAll(filepath.Join(tmp, onboardingDir), 0o755); err != nil {
		_ = os.RemoveAll(tmp)
		return "", errors.WithStack(err)
	}
	for path, data := range files {
		target := filepath.Join(tmp, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			_ = os.RemoveAll(tmp)
			return "", errors.WithStack(err)
		}
		if err := os.WriteFile(target, data, 0o600); err != nil {
			_ = os.RemoveAll(tmp)
			return "", errors.WithStack(err)
		}
	}
	if err := os.WriteFile(filepath.Join(tmp, etagFile), []byte(etag), 0o600); err != nil {
		_ = os.RemoveAll(tmp)
		return "", errors.WithStack(err)
	}
	if err := os.Rename(tmp, dir); err != nil {
		_ = os.RemoveAll(tmp)
		if _, statErr := os.Stat(dir); statErr != nil {
			return "", errors.WithStack(err)
		}
	}
	return dir, nil
}

func touch(dir string) {
	now := time.Now()
	_ = os.Chtimes(dir, now, now)
}

func prune(root, keep string) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, e := range entries {
		dir := filepath.Join(root, e.Name())
		info, err := e.Info()
		if dir == keep || err != nil || time.Since(info.ModTime()) < keepFor {
			continue
		}
		_ = os.RemoveAll(dir)
	}
}

func newest(root string) string {
	entries, err := os.ReadDir(root)
	if err != nil {
		return ""
	}
	var dir string
	var latest time.Time
	for _, e := range entries {
		info, err := e.Info()
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") || err != nil || !info.ModTime().After(latest) {
			continue
		}
		dir, latest = filepath.Join(root, e.Name()), info.ModTime()
	}
	return dir
}

func names(dir string) []string {
	entries, _ := os.ReadDir(dir)
	var out []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			out = append(out, e.Name())
		}
	}
	return out
}
