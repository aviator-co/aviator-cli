package main

import (
	"testing"

	"github.com/aviator-co/aviator-cli/internal/api"
)

func TestEditJSON(t *testing.T) {
	version := 5
	preview := "docs"
	got := decodeJSON(t, newEditJSON(&api.VerifySession{
		ReviewNumber:      123,
		URL:               "https://app.aviator.co/r/123",
		Intent:            "new intent",
		Title:             ptr("Short title"),
		Version:           &version,
		PreviewConfigName: &preview,
	}))
	assertJSONFields(t, got, map[string]any{
		"id":                  "r/123",
		"url":                 "https://app.aviator.co/r/123",
		"intent":              "new intent",
		"title":               "Short title",
		"version":             float64(5),
		"preview_config_name": "docs",
	})
}
