package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/aviator-co/aviator-cli/internal/adapter"
	"github.com/aviator-co/aviator-cli/internal/config"
)

const skillsRefreshInterval = 24 * time.Hour

// refreshSkillsInBackground starts `init --skills-only` detached, at most once
// per skillsRefreshInterval; the agent gets the new skills from its next session.
func refreshSkillsInBackground(ctx context.Context, a adapter.Adapter) {
	sa, ok := a.(adapter.SkillsAgent)
	if !ok || sa.SkillsDir() == "" || !skillsRefreshEnabled() ||
		!adapter.HasInstalledSkills(sa.SkillsDir()) || !skillsRefreshDue() {
		return
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	cmd := exec.CommandContext(context.WithoutCancel(ctx), exe, "init", "--skills-only")
	cmd.SysProcAttr = detachedProcAttr()
	_ = cmd.Start()
}

// skillsRefreshEnabled skips dev builds, which would otherwise rewrite the
// developer's own skills, and lets users turn the refresh off.
func skillsRefreshEnabled() bool {
	return config.Version != config.VersionDev && os.Getenv("CI") == "" &&
		os.Getenv("AVIATOR_NO_SKILLS_REFRESH") == ""
}

// skillsRefreshDue claims the next refresh by touching the stamp before
// starting it, so a refresh that never finishes isn't retried within the
// interval. Sessions starting at the same moment may both refresh, which
// installs tolerate.
func skillsRefreshDue() bool {
	stamp := skillsRefreshStamp()
	if stamp == "" {
		return false
	}
	if info, err := os.Stat(stamp); err == nil && time.Since(info.ModTime()) < skillsRefreshInterval {
		return false
	}
	return touchSkillsRefreshStamp()
}

// touchSkillsRefreshStamp records a fresh download, so an install doesn't set
// off a refresh in the very next session.
func touchSkillsRefreshStamp() bool {
	stamp := skillsRefreshStamp()
	if stamp == "" || os.MkdirAll(filepath.Dir(stamp), 0o755) != nil {
		return false
	}
	if err := os.WriteFile(stamp, nil, 0o600); err != nil {
		return false
	}
	now := time.Now()
	return os.Chtimes(stamp, now, now) == nil
}

func skillsRefreshStamp() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "aviator", "skills-refreshed")
}
