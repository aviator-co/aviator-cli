package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/aviator-co/aviator-cli/internal/api"
	"github.com/aviator-co/aviator-cli/internal/config"
)

func TestEditJSON(t *testing.T) {
	version := 5
	preview := "docs"
	got := decodeJSON(t, newEditJSON(&api.VerifySession{
		RunbookNumber:     123,
		URL:               "https://app.aviator.co/r/123",
		Intent:            "new intent",
		Version:           &version,
		PreviewConfigName: &preview,
		KeepPreviewWarm:   ptr(false),
	}))
	assertJSONFields(t, got, map[string]any{
		"id":                  "r/123",
		"url":                 "https://app.aviator.co/r/123",
		"intent":              "new intent",
		"version":             float64(5),
		"preview_config_name": "docs",
		"keep_preview_warm":   false,
	})
}

func TestEditKeepWarm(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"on", []string{"--keep-warm"}, `{"keep_preview_warm":true}`},
		{"off", []string{"--keep-warm=false"}, `{"keep_preview_warm":false}`},
		{"not passed", []string{"--intent", "i"}, `{"intent":"i"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := useTestServer(t, `{"runbook_number":5,"keep_preview_warm":false}`)
			resetFlags(t, editCmd, &editFlags, editFlags)
			runCommand(t, editCmd, append(tc.args, "r/5")...)
			if want := "PATCH /api/v1/verify/5 " + tc.want; len(*got) != 1 || (*got)[0] != want {
				t.Errorf("requests = %q, want %q", *got, want)
			}
		})
	}
}

func TestEditKeepWarmOnlyOlderBackend(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid-input","message":"Provide intent, acceptance_criteria, or preview_config_name."}`))
	}))
	t.Cleanup(srv.Close)
	host, token := config.Av.Aviator.APIHost, config.Av.Aviator.APIToken
	config.Av.Aviator.APIHost, config.Av.Aviator.APIToken = srv.URL, "test-token"
	t.Cleanup(func() { config.Av.Aviator.APIHost, config.Av.Aviator.APIToken = host, token })
	resetFlags(t, editCmd, &editFlags, editFlags)

	editCmd.SetContext(context.Background())
	if err := editCmd.ParseFlags([]string{"--keep-warm"}); err != nil {
		t.Fatal(err)
	}
	err := editCmd.RunE(editCmd, []string{"r/5"})
	if err == nil || err.Error() != keepWarmUnsupported(true) {
		t.Errorf("err = %v, want %q", err, keepWarmUnsupported(true))
	}
}
