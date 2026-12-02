package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/aviator-co/aviator-cli/internal/config"
	"github.com/spf13/pflag"
)

// useScriptedServer answers each request with the next reply in order,
// repeating the last, and records "METHOD path body" for each. A reply
// starting "500 " is sent with that status.
func useScriptedServer(t *testing.T, replies ...string) *[]string {
	t.Helper()
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+r.URL.RequestURI()+" "+strings.TrimSpace(string(data)))
		reply := replies[min(len(got), len(replies))-1]
		w.Header().Set("Content-Type", "application/json")
		if rest, ok := strings.CutPrefix(reply, "500 "); ok {
			w.WriteHeader(http.StatusInternalServerError)
			reply = rest
		}
		_, _ = w.Write([]byte(reply))
	}))
	t.Cleanup(srv.Close)
	host, token := config.Av.Aviator.APIHost, config.Av.Aviator.APIToken
	config.Av.Aviator.APIHost, config.Av.Aviator.APIToken = srv.URL, "test-token"
	interval := warmPreviewPollInterval
	warmPreviewPollInterval = time.Millisecond
	t.Cleanup(func() {
		config.Av.Aviator.APIHost, config.Av.Aviator.APIToken = host, token
		warmPreviewPollInterval = interval
	})
	return &got
}

func resetVerifyFlags(t *testing.T) {
	t.Helper()
	saved := verifyFlags
	t.Cleanup(func() {
		verifyFlags = saved
		verifyCmd.Flags().VisitAll(func(f *pflag.Flag) { f.Changed = false })
	})
}

func TestWarmPreviewPollsUntilRunning(t *testing.T) {
	resetVerifyFlags(t)
	got := useScriptedServer(t,
		`{"runbook_number":7,"url":"https://app/r/7","status":"starting"}`,
		`{"runbook_number":7,"url":"https://app/r/7","status":"starting"}`,
		`{"runbook_number":7,"url":"https://app/r/7","status":"running",`+
			`"preview_url":"https://3000-x.e2b.app","expires_in_seconds":1800,"preview_config_name":"web"}`,
	)
	out := runCommand(t, verifyCmd, "r/7", "--warm-preview", "--preview", "web", "--json")
	want := []string{
		`POST /api/v1/verify/7/preview {"preview_config_name":"web"}`,
		"GET /api/v1/verify/7/preview ",
		"GET /api/v1/verify/7/preview ",
	}
	if strings.Join(*got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("requests:\n%s\nwant:\n%s", strings.Join(*got, "\n"), strings.Join(want, "\n"))
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(out), &body); err != nil {
		t.Fatalf("decode %q: %v", out, err)
	}
	assertJSONFields(t, body, map[string]any{
		"id":                  "r/7",
		"url":                 "https://app/r/7",
		"preview_url":         "https://3000-x.e2b.app",
		"expires_in_seconds":  float64(1800),
		"preview_config_name": "web",
	})
}

func TestWarmPreviewReportsLaunchFailure(t *testing.T) {
	resetVerifyFlags(t)
	useScriptedServer(t,
		`{"runbook_number":7,"url":"u","status":"starting"}`,
		`{"runbook_number":7,"url":"u","status":"failed","error":"Setup script exited with code 1"}`,
	)
	verifyCmd.SetContext(context.Background())
	if err := verifyCmd.ParseFlags([]string{"--warm-preview"}); err != nil {
		t.Fatal(err)
	}
	err := verifyCmd.RunE(verifyCmd, []string{"r/7"})
	if err == nil || !strings.Contains(err.Error(), "failed to start: Setup script exited with code 1") {
		t.Fatalf("err = %v", err)
	}
}

func TestWarmPreviewRetriesFailedPolls(t *testing.T) {
	resetVerifyFlags(t)
	got := useScriptedServer(t,
		`{"runbook_number":7,"url":"u","status":"starting"}`,
		`500 {"error":"internal","message":"boom"}`,
		`{"runbook_number":7,"url":"u","status":"running","preview_url":"https://p","preview_config_name":"web"}`,
	)
	out := runCommand(t, verifyCmd, "r/7", "--warm-preview")
	if len(*got) != 3 || !strings.Contains(out, "is running: https://p") {
		t.Fatalf("requests %v, output %q", *got, out)
	}
}

func TestWarmPreviewWarnsWhenAnotherConfigIsUp(t *testing.T) {
	resetVerifyFlags(t)
	useScriptedServer(t,
		`{"runbook_number":7,"url":"u","status":"running","preview_url":"https://p",`+
			`"preview_config_name":"api","message":"Preview is running."}`,
	)
	stderr := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = w
	out := runCommand(t, verifyCmd, "r/7", "--warm-preview", "--preview", "web")
	os.Stderr = stderr
	_ = w.Close()
	warning, _ := io.ReadAll(r)
	if !strings.Contains(string(warning), `a preview of "api" was already up, so --preview "web" wasn't started`) {
		t.Fatalf("stderr = %q", warning)
	}
	if !strings.Contains(out, "Preview is running.") || !strings.Contains(out, "Preview config: api") {
		t.Fatalf("stdout = %q", out)
	}
}
