// Package git wraps the git commands aviator-cli needs. It shells out to the
// git binary, mirroring the av CLI's internal/git so the two can converge on a
// shared library later.
package git

import (
	"context"
	"maps"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"emperror.dev/errors"
)

// RepoRoot returns the absolute path to the working tree root
// (git rev-parse --show-toplevel). It errors when not inside a work tree.
func RepoRoot(ctx context.Context) (string, error) {
	return WorktreeRoot(ctx, ".")
}

// WorktreeRoot is RepoRoot for the working tree at dir.
func WorktreeRoot(ctx context.Context, dir string) (string, error) {
	out, err := run(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", errors.Wrap(err, "not inside a git repository")
	}
	root := strings.TrimSpace(string(out))
	if root == "" {
		return "", errors.New("could not determine repository root")
	}
	return root, nil
}

// CommonDir returns the absolute path of the git directory every worktree of
// the repository at dir shares.
func CommonDir(ctx context.Context, dir string) (string, error) {
	out, err := run(ctx, dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return "", errors.Wrap(err, "not inside a git repository")
	}
	return filepath.EvalSymlinks(strings.TrimSpace(string(out)))
}

// CurrentBranch returns the branch checked out at dir, or "" when HEAD is
// detached.
func CurrentBranch(ctx context.Context, dir string) string {
	out, err := run(ctx, dir, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// HeadCommit returns the full SHA of HEAD at dir.
func HeadCommit(ctx context.Context, dir string) (string, error) {
	out, err := run(ctx, dir, "rev-parse", "HEAD")
	return strings.TrimSpace(string(out)), err
}

func run(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...) //nolint:gosec // git with fixed subcommands; refs are checked by the callers
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && len(ee.Stderr) > 0 {
			return nil, errors.Errorf("git %s: %s", strings.Join(args, " "), strings.TrimSpace(string(ee.Stderr)))
		}
		return nil, errors.Wrapf(err, "git %s", strings.Join(args, " "))
	}
	return out, nil
}

func splitNUL(out []byte) []string {
	var paths []string
	for p := range strings.SplitSeq(string(out), "\x00") {
		if p != "" {
			paths = append(paths, p)
		}
	}
	return paths
}

// RefExists reports whether ref resolves to a commit in the repository at dir.
func RefExists(ctx context.Context, dir, ref string) bool {
	_, err := run(ctx, dir, "rev-parse", "--verify", "--quiet", "--end-of-options", ref+"^{commit}")
	return err == nil
}

// DefaultBranch returns the remote default branch origin/HEAD points at, as
// a short ref like origin/main, or "" when origin/HEAD isn't set.
func DefaultBranch(ctx context.Context, dir string) string {
	out, err := run(ctx, dir, "symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// ChangedFiles lists the repo-relative paths that differ between the merge
// base of base and HEAD and the working tree: committed, staged, unstaged,
// and untracked-not-ignored changes, deletions included, sorted and unique.
func ChangedFiles(ctx context.Context, dir, base string) ([]string, error) {
	if strings.HasPrefix(base, "-") {
		return nil, errors.Errorf("invalid base ref %q", base)
	}
	seen := map[string]bool{}
	for _, args := range [][]string{
		{"diff", "--name-only", "-z", "--no-renames", base + "...HEAD", "--"},
		{"diff", "--name-only", "-z", "--no-renames", "HEAD", "--"},
		{"ls-files", "-z", "--others", "--exclude-standard"},
	} {
		out, err := run(ctx, dir, args...)
		if err != nil {
			return nil, err
		}
		for _, p := range splitNUL(out) {
			seen[p] = true
		}
	}
	return slices.Sorted(maps.Keys(seen)), nil
}

// ListFiles lists the repo-relative paths of tracked files and untracked
// files that aren't ignored, sorted and unique.
func ListFiles(ctx context.Context, dir string) ([]string, error) {
	out, err := run(ctx, dir, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, p := range splitNUL(out) {
		seen[p] = true
	}
	return slices.Sorted(maps.Keys(seen)), nil
}
