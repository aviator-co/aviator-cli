// Package update tells users, and the agents running aviator for them, when a newer release is available.
package update

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/aviator-co/aviator-cli/internal/config"
	"github.com/mattn/go-isatty"
	"golang.org/x/mod/semver"
)

const (
	latestReleaseURL    = "https://api.github.com/repos/aviator-co/aviator-cli/releases/latest"
	releasesURL         = "https://github.com/aviator-co/aviator-cli/releases"
	releaseURLPrefix    = releasesURL + "/tag/"
	nightlySuffix       = "-nightly"
	checkInterval       = 4 * time.Hour
	agentNoticeInterval = 24 * time.Hour
	agentNote           = "AI agents: tell the user about this update and offer to upgrade, " +
		"but don't upgrade without their go-ahead."
)

var httpClient = &http.Client{Timeout: 3 * time.Second}

var nightlyTag = regexp.MustCompile(`/releases/tag/([^"]+` + nightlySuffix + `)"`)

// skippedCommands never print a notice: nobody reads completion's stderr, the hooks carry their own,
// and upgrade is the fix.
var skippedCommands = []string{"completion", "__complete", "__completeNoDesc", "hooks", "upgrade", "update"}

// Enabled reports whether this invocation should check for a newer release.
func Enabled() bool {
	if !allowed() {
		return false
	}
	for _, arg := range os.Args[1:] {
		if !strings.HasPrefix(arg, "-") {
			return !slices.Contains(skippedCommands, arg)
		}
	}
	return true
}

func allowed() bool {
	return config.Version != config.VersionDev && os.Getenv("AVIATOR_NO_UPDATE_NOTIFIER") == "" && os.Getenv("CI") == ""
}

// Notice returns the message to print on stderr when a newer release exists, or "".
func Notice() string {
	latest := newerRelease()
	if latest == "" {
		return ""
	}
	msg := message(latest, "\n")
	if isatty.IsTerminal(os.Stdout.Fd()) && isatty.IsTerminal(os.Stderr.Fd()) {
		return msg
	}
	if !claim("agent-notice", latest, agentNoticeInterval) {
		return ""
	}
	return msg + "\n" + agentNote
}

// SessionNotice returns the line an agent's session-start hook adds when a newer release exists, at most once per
// checkInterval for each release, or "".
func SessionNotice() string {
	if !allowed() {
		return ""
	}
	latest := newerRelease()
	if latest == "" || !claim("session-notice", latest, checkInterval) {
		return ""
	}
	return message(latest, " ") + " " + agentNote
}

func message(latest, sep string) string {
	return fmt.Sprintf("A new version of aviator is available: %s → %s.%sTo upgrade, %s.",
		config.Version, latest, sep, instructions(detect(), latest))
}

func instructions(m method, latest string) string {
	switch {
	case m.command == "" && latest == "":
		return "download it from " + releasesURL + "/latest"
	case m.command == "":
		return "download it from " + releaseURLPrefix + latest
	case m.lags:
		return "run `" + m.command + "` (" + m.name + " can take a day or two to get a new release)"
	default:
		return "run `" + m.command + "`"
	}
}

// newerRelease returns the latest release tag when it is newer than this binary, or "".
func newerRelease() string {
	if latest := latestVersion(); newer(latest) {
		return latest
	}
	return ""
}

// Check asks GitHub now, skipping the cache, for the latest release tag ("" on failure) and whether this binary is on it.
func Check() (latest string, upToDate bool) {
	latest = fetchLatestVersion()
	if latest == "" {
		return "", false
	}
	if dir := cacheDir(); os.MkdirAll(dir, 0o755) == nil {
		_ = os.WriteFile(filepath.Join(dir, "latest-release"), []byte(latest), 0o600)
	}
	return latest, semver.IsValid(latest) && !newer(latest)
}

func newer(latest string) bool {
	return semver.IsValid(latest) && semver.Compare(config.Version, latest) < 0
}

func cacheDir() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "aviator")
}

// latestVersion returns the newest release tag, asking GitHub at most once per checkInterval and keeping the
// last tag it got when a check fails.
func latestVersion() string {
	dir := cacheDir()
	if dir == "" {
		return ""
	}
	cacheFile := filepath.Join(dir, "latest-release")
	cached, _ := os.ReadFile(cacheFile)
	if stat, err := os.Stat(cacheFile); err == nil && time.Since(stat.ModTime()) < checkInterval {
		return string(cached)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return string(cached)
	}
	if now := time.Now(); os.Chtimes(cacheFile, now, now) != nil && os.WriteFile(cacheFile, nil, 0o600) != nil {
		return string(cached)
	}
	latest := fetchLatestVersion()
	if latest == "" {
		return string(cached)
	}
	_ = os.WriteFile(cacheFile, []byte(latest), 0o600)
	return latest
}

// claim reports whether the notice recorded in the cache file name is due for latest, recording it if so.
func claim(name, latest string, interval time.Duration) bool {
	dir := cacheDir()
	if dir == "" {
		return false
	}
	file := filepath.Join(dir, name)
	shown, _ := os.ReadFile(file)
	if stat, err := os.Stat(file); err == nil && string(shown) == latest && time.Since(stat.ModTime()) < interval {
		return false
	}
	return os.WriteFile(file, []byte(latest), 0o600) == nil
}

type release struct {
	TagName string `json:"tag_name"`
}

func isNightly() bool {
	return strings.HasSuffix(config.Version, nightlySuffix)
}

// fetchLatestVersion returns the newest tag in this build's channel, stable or nightly.
func fetchLatestVersion() string {
	if isNightly() {
		if m := nightlyTag.FindSubmatch(fetch(releasesURL + ".atom")); m != nil {
			return string(m[1])
		}
		return ""
	}
	var latest release
	_ = json.Unmarshal(fetch(latestReleaseURL), &latest)
	return latest.TagName
}

func fetch(url string) []byte {
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	if err != nil {
		return nil
	}
	res, err := httpClient.Do(req)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil
	}
	body, _ := io.ReadAll(res.Body)
	return body
}
