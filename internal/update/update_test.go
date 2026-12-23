package update

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aviator-co/aviator-cli/internal/config"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func setup(t *testing.T, latest string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("CI", "")
	t.Setenv("AVIATOR_NO_UPDATE_NOTIFIER", "")
	version := config.Version
	config.Version = "v0.0.40"
	t.Cleanup(func() { config.Version = version })
	client := httpClient
	t.Cleanup(func() { httpClient = client })
	httpClient = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		body := `{"tag_name":"` + latest + `"}`
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
}

func expireCache(t *testing.T) {
	t.Helper()
	old := time.Now().Add(-checkInterval - time.Minute)
	if err := os.Chtimes(filepath.Join(cacheDir(), "latest-release"), old, old); err != nil {
		t.Fatal(err)
	}
}

func TestFailedCheckKeepsTheLastKnownRelease(t *testing.T) {
	setup(t, "v0.0.41")
	if got := latestVersion(); got != "v0.0.41" {
		t.Fatalf("latestVersion() = %q, want v0.0.41", got)
	}
	expireCache(t)
	httpClient = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("offline")
	})}
	if got := latestVersion(); got != "v0.0.41" {
		t.Errorf("after a failed check latestVersion() = %q, want v0.0.41", got)
	}
}

func TestNoticesRepeatPerReleaseOnlyAfterTheirInterval(t *testing.T) {
	setup(t, "v0.0.41")
	if got := SessionNotice(); !strings.Contains(got, "v0.0.40 → v0.0.41") || !strings.Contains(got, agentNote) {
		t.Fatalf("SessionNotice() = %q", got)
	}
	if got := SessionNotice(); got != "" {
		t.Errorf("session notice for v0.0.41 repeated within %s: %q", checkInterval, got)
	}
	if !claim("agent-notice", "v0.0.41", agentNoticeInterval) {
		t.Fatal("the session notice used up the stderr notice for v0.0.41")
	}
	if claim("agent-notice", "v0.0.41", agentNoticeInterval) {
		t.Error("stderr notice for v0.0.41 repeated within a day")
	}
	if !claim("agent-notice", "v0.0.42", agentNoticeInterval) {
		t.Error("stderr notice for a newer release waited for the old one's interval")
	}
}

func TestNoNoticeWhenCurrent(t *testing.T) {
	setup(t, "v0.0.40")
	if got := SessionNotice(); got != "" {
		t.Errorf("SessionNotice() = %q, want none", got)
	}
}

func TestNightlyFollowsNightlies(t *testing.T) {
	setup(t, "")
	feed := `<link href="https://github.com/aviator-co/aviator-cli/releases/tag/v0.0.41"/>
<link href="https://github.com/aviator-co/aviator-cli/releases/tag/v0.0.41-rc2-nightly"/>
<link href="https://github.com/aviator-co/aviator-cli/releases/tag/v0.0.41-rc1-nightly"/>`
	httpClient = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(feed))}, nil
	})}
	for version, want := range map[string]bool{
		"v0.0.41-rc1-nightly": false,
		"v0.0.41-rc2-nightly": true,
		"v0.0.42-rc1-nightly": true,
	} {
		config.Version = version
		if latest, upToDate := Check(); latest != "v0.0.41-rc2-nightly" || upToDate != want {
			t.Errorf("Check() on %s = %q, %v, want v0.0.41-rc2-nightly, %v", version, latest, upToDate, want)
		}
	}
}

func TestUpgradeSkipsTheNoticeUnderAnyName(t *testing.T) {
	setup(t, "v0.0.41")
	args := os.Args
	t.Cleanup(func() { os.Args = args })
	for _, tc := range []struct {
		args []string
		want bool
	}{
		{[]string{"aviator", "update"}, false},
		{[]string{"aviator", "--debug", "upgrade"}, false},
		{[]string{"aviator", "--debug", "verify"}, true},
	} {
		os.Args = tc.args
		if got := Enabled(); got != tc.want {
			t.Errorf("Enabled() for %v = %v, want %v", tc.args[1:], got, tc.want)
		}
	}
}
