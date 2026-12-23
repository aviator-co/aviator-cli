package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"emperror.dev/errors"
	"github.com/aviator-co/aviator-cli/internal/auth"
)

// newTestClient points a Client at the given test server.
func newTestClient(server *httptest.Server) *Client {
	return &Client{
		host:   server.URL,
		tokens: staticToken("test-token"),
		http:   server.Client(),
	}
}

func TestGetJSONHappyPath(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method = %s, want GET", r.Method)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer test-token" {
			t.Errorf("Authorization = %q", got)
		}
		if got := r.URL.Query().Get("fields"); got != "a,b" {
			t.Errorf("fields query = %q, want a,b", got)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"value":"ok"}`))
	}))
	defer srv.Close()

	var out struct {
		Value string `json:"value"`
	}
	err := newTestClient(srv).getJSON(
		context.Background(), "/thing", url.Values{"fields": {"a,b"}}, &out,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.Value != "ok" {
		t.Fatalf("value = %q, want ok", out.Value)
	}
}

// renewableToken is an OAuth-session-like source: the server can reject its
// token, and it can hand out a new one.
type renewableToken struct {
	current   string
	refreshes int
	err       error
}

func (r *renewableToken) Token(context.Context) (string, error) { return r.current, nil }

func (r *renewableToken) ForceRefresh(_ context.Context, rejected string) (string, error) {
	r.refreshes++
	if r.err != nil {
		return "", r.err
	}
	if rejected != r.current {
		return "", errors.Errorf("rejected %q is not the current token %q", rejected, r.current)
	}
	r.current = "token-2"
	return r.current, nil
}

// TestUnauthorizedRefreshesOnce covers a token the server revoked before it
// expired: the client renews it once and retries, and does not loop.
func TestUnauthorizedRefreshesOnce(t *testing.T) {
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		seen = append(seen, token)
		if token != "token-2" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
			return
		}
		_, _ = w.Write([]byte(`{"value":"ok"}`))
	}))
	defer srv.Close()

	tokens := &renewableToken{current: "token-1"}
	client := newTestClient(srv)
	client.tokens = tokens

	var out struct {
		Value string `json:"value"`
	}
	if err := client.getJSON(context.Background(), "/thing", nil, &out); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.Value != "ok" {
		t.Fatalf("value = %q, want ok", out.Value)
	}
	if len(seen) != 2 || seen[0] != "token-1" || seen[1] != "token-2" {
		t.Fatalf("requests carried %v, want the rejected token then the renewed one", seen)
	}
	if tokens.refreshes != 1 {
		t.Fatalf("refreshed %d times, want 1", tokens.refreshes)
	}
}

func TestUnauthorizedReportsHowToReauthenticate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"unauthorized","message":"token revoked"}`))
	}))
	defer srv.Close()

	t.Run("oauth session", func(t *testing.T) {
		client := newTestClient(srv)
		tokens := &renewableToken{current: "token-1"}
		client.tokens = tokens

		err := client.getJSON(context.Background(), "/thing", nil, nil)
		if err == nil || !strings.Contains(err.Error(), "aviator login") {
			t.Fatalf("error = %v, want it to point at `aviator login`", err)
		}
		if tokens.refreshes != 1 {
			t.Fatalf("refreshed %d times, want exactly one retry", tokens.refreshes)
		}
	})

	t.Run("expired session", func(t *testing.T) {
		client := newTestClient(srv)
		client.tokens = &renewableToken{current: "token-1", err: auth.ErrSessionExpired}

		err := client.getJSON(context.Background(), "/thing", nil, nil)
		if !errors.Is(err, auth.ErrSessionExpired) {
			t.Fatalf("error = %v, want ErrSessionExpired", err)
		}
		if !strings.Contains(err.Error(), "aviator login") {
			t.Fatalf("error = %q, want it to say how to sign in again", err)
		}
	})

	// A static token cannot be renewed, so it must not be retried.
	t.Run("static token", func(t *testing.T) {
		err := newTestClient(srv).getJSON(context.Background(), "/thing", nil, nil)
		if err == nil || strings.Contains(err.Error(), "aviator login") {
			t.Fatalf("error = %v, want it to point at the configured token", err)
		}
	})
}

// A 403 means the token has no owner, so the fix is `aviator login` rather
// than a new token. Only a static credential can cause it, and a session that
// is already signed in shouldn't be told to sign in again.
func TestForbiddenPointsAStaticTokenAtLogin(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":"forbidden","message":"needs a user access token"}`))
	}))
	defer srv.Close()

	err := newTestClient(srv).getJSON(context.Background(), "/thing", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "aviator login") {
		t.Fatalf("error = %v, want it to point at `aviator login`", err)
	}

	client := newTestClient(srv)
	client.tokens = &renewableToken{current: "token-1"}
	err = client.getJSON(context.Background(), "/thing", nil, nil)
	if err == nil || strings.Contains(err.Error(), "aviator login") {
		t.Fatalf("error = %v, want no sign-in hint for a session that is already signed in", err)
	}
}

func TestGetJSONErrorEnvelope(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"not_found","message":"runbook missing"}`))
	}))
	defer srv.Close()

	err := newTestClient(srv).getJSON(context.Background(), "/thing", nil, nil)
	if err == nil {
		t.Fatal("expected error")
	}
	if got := err.Error(); !strings.Contains(got, "runbook missing") ||
		!strings.Contains(got, "404") {
		t.Fatalf("error = %q, want to mention message and status", got)
	}
}

// TestStatusErrorIsTyped pins the Error a non-2xx response becomes: the
// envelope's error code when the body had one, an empty code for a bare
// framework page, the request behind it, and the same text as before.
func TestStatusErrorIsTyped(t *testing.T) {
	var status int
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	client := newTestClient(srv)

	status, body = http.StatusNotFound, `{"error":"not-found","message":"Baseline invariant not found."}`
	err := client.getJSON(context.Background(), "/api/v1/invariants/42/reviews", url.Values{"page": {"2"}}, nil)
	var ae *Error
	if !errors.As(err, &ae) {
		t.Fatalf("error = %T %v, want *Error", err, err)
	}
	want := &Error{
		Status: http.StatusNotFound, Code: "not-found", Message: "Baseline invariant not found.",
		Method: http.MethodGet, Path: "/api/v1/invariants/42/reviews",
	}
	if !reflect.DeepEqual(ae, want) {
		t.Errorf("error = %+v, want %+v", ae, want)
	}
	if got := err.Error(); got != "aviator API error (404): Baseline invariant not found." {
		t.Errorf("Error() = %q", got)
	}

	status, body = http.StatusMethodNotAllowed, "<!doctype html><title>405 Method Not Allowed</title>"
	err = client.getJSON(context.Background(), "/api/v1/invariants/42", nil, nil)
	if !errors.As(err, &ae) || ae.Code != "" || ae.Status != http.StatusMethodNotAllowed || ae.Path != "/api/v1/invariants/42" {
		t.Errorf("error = %+v, want an empty code for a bare page", ae)
	}
	if got := err.Error(); !strings.HasPrefix(got, "aviator API error (405): <!doctype html>") {
		t.Errorf("Error() = %q", got)
	}
}

// A server message that already ends a sentence gets the hint as a sentence
// of its own instead of a "; " clause after its period.
func TestWithHint(t *testing.T) {
	for msg, want := range map[string]string{
		"needs a user":                 "needs a user; run `aviator login` to act as yourself",
		"Verification is not enabled.": "Verification is not enabled. Run `aviator login` to act as yourself.",
	} {
		if got := withHint(msg, "run `aviator login` to act as yourself"); got != want {
			t.Errorf("withHint(%q) = %q, want %q", msg, got, want)
		}
	}
}
