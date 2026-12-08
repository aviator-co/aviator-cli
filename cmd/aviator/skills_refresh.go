package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/aviator-co/aviator-cli/internal/adapter"
)

const skillsRefreshInterval = 24 * time.Hour

// refreshSkillsInBackground keeps skills init installed current, the way the
// Claude Code plugin updates itself. It starts `init --skills-only` detached at
// most once per interval, so the session doesn't wait on the download and the
// agent gets the new skills from its next session on.
func refreshSkillsInBackground(ctx context.Context, a adapter.Adapter) {
	sa, ok := a.(adapter.SkillsAgent)
	if !ok || sa.SkillsDir() == "" || os.Getenv("CI") != "" ||
		!adapter.HasInstalledSkills(sa.SkillsDir()) || !skillsRefreshDue() {
		return
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	// Not cancelled with the hook: the refresh is meant to outlive it.
	cmd := exec.CommandContext(context.WithoutCancel(ctx), exe, "init", "--skills-only")
	cmd.SysProcAttr = detachedProcAttr()
	_ = cmd.Start()
}

// skillsRefreshDue claims the next refresh by touching a stamp file first, so
// concurrent sessions, or a refresh that never finishes, don't retry within
// the interval.
func skillsRefreshDue() bool {
	dir, err := os.UserCacheDir()
	if err != nil {
		return false
	}
	stamp := filepath.Join(dir, "aviator", "skills-refreshed")
	if info, err := os.Stat(stamp); err == nil && time.Since(info.ModTime()) < skillsRefreshInterval {
		return false
	}
	if err := os.MkdirAll(filepath.Dir(stamp), 0o755); err != nil {
		return false
	}
	return os.WriteFile(stamp, nil, 0o600) == nil
}
