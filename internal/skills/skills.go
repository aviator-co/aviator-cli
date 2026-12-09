// Package skills fetches the Aviator plugin's agent skills, for agents that
// don't have the plugin installed.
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
	maxBytes     = 4 << 20
	etagFile     = ".etag"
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
	cache, err := os.UserCacheDir()
	if err != nil {
		return Skill{}, errors.WithStack(err)
	}
	return find(ctx, filepath.Join(cache, "aviator", "skills"), name)
}

// Name turns the way a skill is written in another skill, such as
// /aviator:decisions, into its name.
func Name(arg string) string {
	return strings.TrimPrefix(strings.TrimPrefix(arg, "/"), "aviator:")
}

func find(ctx context.Context, root, name string) (Skill, error) {
	var res Skill
	latest := newest(root)
	var etag string
	if latest != "" {
		data, _ := os.ReadFile(filepath.Join(latest, etagFile))
		etag = string(data)
	}
	files, version, newEtag, err := fetch(ctx, etag)
	switch {
	case err != nil && latest == "":
		return Skill{}, err
	case err != nil:
		res.FetchErr = err
		res.Dir = latest
		touch(latest)
	case files == nil:
		res.Dir = latest
		touch(latest)
	default:
		dir, err := store(root, version, newEtag, files)
		switch {
		case err != nil && latest == "":
			return Skill{}, err
		case err != nil:
			res.FetchErr = err
			res.Dir = latest
			touch(latest)
		default:
			res.Dir = dir
			prune(root, dir)
		}
	}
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

// read returns the skills' files by slash path under aviator/skills/, and a
// version that changes whenever any of them does.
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
		if !ok || !strings.HasPrefix(rel, skillsPrefix) {
			continue
		}
		path := strings.TrimPrefix(rel, skillsPrefix)
		if !fs.ValidPath(path) || !strings.Contains(path, "/") {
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
	for _, path := range slices.Sorted(maps.Keys(files)) {
		skill, _, _ := strings.Cut(path, "/")
		if _, ok := files[skill+"/SKILL.md"]; !ok {
			delete(files, path)
			continue
		}
		h.Write([]byte(path))
		h.Write([]byte{0})
		h.Write(files[path])
		h.Write([]byte{0})
	}
	if len(files) == 0 {
		return nil, "", errors.New("no skills found in the Aviator plugin")
	}
	return files, hex.EncodeToString(h.Sum(nil))[:16], nil
}

// store writes files into root/version, whose skill files are never rewritten
// once it exists, so a session reading them can't see a half-written copy.
func store(root, version, etag string, files map[string][]byte) (string, error) {
	dir := filepath.Join(root, version)
	if _, err := os.Stat(dir); err == nil {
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
		if e.IsDir() {
			out = append(out, e.Name())
		}
	}
	return out
}
