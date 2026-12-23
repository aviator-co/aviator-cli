// Package api is a thin REST client for the Aviator API.
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"time"

	"emperror.dev/errors"
	"github.com/aviator-co/aviator-cli/internal/auth"
	"github.com/aviator-co/aviator-cli/internal/config"
)

var userAgent = fmt.Sprintf("aviator-cli/%s (%s/%s)", config.Version, runtime.GOOS, runtime.GOARCH)

// Client talks to the Aviator REST API.
type Client struct {
	host   string
	tokens TokenSource
	http   *http.Client
}

// NewClient builds a Client from the loaded configuration.
func NewClient() (*Client, error) {
	tokens, err := resolveTokenSource()
	if err != nil {
		return nil, err
	}
	return &Client{
		host:   strings.TrimRight(config.Av.Aviator.APIHost, "/"),
		tokens: tokens,
		http:   &http.Client{Timeout: 30 * time.Second},
	}, nil
}

type apiError struct {
	Err     string   `json:"error"`
	Message string   `json:"message"`
	Issues  []string `json:"issues,omitempty"`
}

// Error is a non-2xx response. Code is the `error` field of the API's
// {error, message} envelope, and empty when the body had none, which is how
// a bare framework 404 or 405 from a backend without the route is told apart
// from a JSON not-found. Message is the text after the status, hints
// included, and Issues the validation problems it lists, if any. Method and
// Path name the request, Path without its query.
type Error struct {
	Status  int
	Code    string
	Message string
	Issues  []string
	Method  string
	Path    string
}

func (e *Error) Error() string {
	return fmt.Sprintf("aviator API error (%d): %s", e.Status, e.Message)
}

// IsMissingRoute reports whether err is the bare 404 or 405 a backend
// answers for a path or method it has no route for. A JSON error with a code,
// such as a not-found for an unknown session, is not one.
func IsMissingRoute(err error) bool {
	var ae *Error
	return errors.As(err, &ae) && ae.Code == "" &&
		(ae.Status == http.StatusNotFound || ae.Status == http.StatusMethodNotAllowed)
}

// postJSON sends body as JSON to path and decodes a successful response into
// out (which may be nil). Non-2xx responses are turned into an error using the
// API's {error, message} envelope when present.
func (c *Client) postJSON(ctx context.Context, path string, body, out any) error {
	return c.doJSON(ctx, http.MethodPost, path, body, out)
}

// patchJSON sends body as JSON to path via PATCH and decodes a successful
// response into out (which may be nil).
func (c *Client) patchJSON(ctx context.Context, path string, body, out any) error {
	return c.doJSON(ctx, http.MethodPatch, path, body, out)
}

// deleteJSON issues a DELETE to path and decodes a successful response into
// out (which may be nil).
func (c *Client) deleteJSON(ctx context.Context, path string, out any) error {
	return c.doJSON(ctx, http.MethodDelete, path, nil, out)
}

// getJSON issues a GET to path with the given query and decodes a successful
// response into out (which may be nil).
func (c *Client) getJSON(ctx context.Context, path string, query url.Values, out any) error {
	if len(query) > 0 {
		path += "?" + query.Encode()
	}
	return c.doJSON(ctx, http.MethodGet, path, nil, out)
}

// doJSON sends body (when non-nil) as JSON to path using method and decodes a
// successful response into out (which may be nil). Non-2xx responses are turned
// into an error using the API's {error, message} envelope when present.
func (c *Client) doJSON(ctx context.Context, method, path string, body, out any) error {
	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			return errors.Wrap(err, "failed to encode request")
		}
	}
	return c.doPayload(ctx, method, path, payload, out)
}

// doPayload sends payload (when non-nil), already-encoded JSON, to path using
// method, and handles the response like doJSON.
func (c *Client) doPayload(ctx context.Context, method, path string, payload []byte, out any) error {
	status, _, data, err := c.do(ctx, c.http, method, path, payload)
	if err != nil {
		return err
	}
	if status >= 400 {
		return c.statusError(method, path, status, data)
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return errors.Wrap(err, "failed to decode response")
		}
	}
	return nil
}

// do sends one authenticated request through hc and reads its whole response.
func (c *Client) do(
	ctx context.Context, hc *http.Client, method, path string, payload []byte,
) (int, http.Header, []byte, error) {
	token, err := c.tokens.Token(ctx)
	if err != nil {
		return 0, nil, nil, err
	}
	status, header, data, err := c.send(ctx, hc, method, path, payload, token)
	if err != nil {
		return 0, nil, nil, err
	}

	// The server can revoke a token before it expires, so a 401 is the first
	// sign the stored session is stale. Renew it once and retry; a credential
	// that can't be renewed (a static token) falls through to the caller.
	if status == http.StatusUnauthorized {
		if source, ok := c.tokens.(refresher); ok {
			refreshed, err := source.ForceRefresh(ctx, token)
			if errors.Is(err, auth.ErrSessionExpired) {
				return 0, nil, nil, &renewError{err}
			}
			if err != nil {
				return 0, nil, nil, &renewError{errors.Wrap(err, "could not renew the Aviator session")}
			}
			return c.send(ctx, hc, method, path, payload, refreshed)
		}
	}
	return status, header, data, nil
}

// renewError is a 401 whose session couldn't be renewed, so the server
// refused the request and nothing it asked for happened.
type renewError struct {
	err error
}

func (e *renewError) Error() string { return e.err.Error() }

func (e *renewError) Unwrap() error { return e.err }

// send performs one request and reads its whole response.
func (c *Client) send(
	ctx context.Context, hc *http.Client, method, path string, payload []byte, token string,
) (int, http.Header, []byte, error) {
	var reader io.Reader
	if payload != nil {
		reader = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.host+path, reader)
	if err != nil {
		return 0, nil, nil, errors.Wrap(err, "failed to build request")
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("User-Agent", userAgent)

	resp, err := hc.Do(req)
	if err != nil {
		return 0, nil, nil, errors.Wrap(err, "request failed")
	}
	defer func() { _ = resp.Body.Close() }()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, nil, nil, errors.Wrap(err, "failed to read response")
	}
	return resp.StatusCode, resp.Header, data, nil
}

func (c *Client) statusError(method, path string, status int, data []byte) error {
	var ae apiError
	_ = json.Unmarshal(data, &ae)
	msg := ae.Message
	if msg == "" {
		msg = ae.Err
	}
	if msg == "" {
		msg = strings.TrimSpace(string(data))
	}
	if len(ae.Issues) > 0 {
		msg += ": " + strings.Join(ae.Issues, "; ")
	}
	if status == http.StatusUnauthorized {
		msg = withHint(msg, c.reauthHint())
	}
	// Account-scoped tokens have no owner, so endpoints that act as the caller
	// reject them. That is a configured credential, not an expired one.
	if _, ok := c.tokens.(refresher); status == http.StatusForbidden && !ok {
		msg = withHint(msg, "run `aviator login` to act as yourself")
	}
	path, _, _ = strings.Cut(path, "?")
	return &Error{Status: status, Code: ae.Err, Message: msg, Issues: ae.Issues, Method: method, Path: path}
}

// withHint adds hint to msg as a clause, or as its own sentence when msg
// already ends one.
func withHint(msg, hint string) string {
	if strings.HasSuffix(msg, ".") || strings.HasSuffix(msg, "!") || strings.HasSuffix(msg, "?") {
		return msg + " " + strings.ToUpper(hint[:1]) + hint[1:] + "."
	}
	return msg + "; " + hint
}

func (c *Client) reauthHint() string {
	if _, ok := c.tokens.(refresher); ok {
		return "run `aviator login` to sign in again"
	}
	return "check the Aviator API token you configured"
}

// Repository identifies a connected GitHub repository.
type Repository struct {
	Org  string `json:"org"`
	Name string `json:"name"`
}

// SpecFile is an optional spec document attached to a submission.
type SpecFile struct {
	Filename string `json:"filename"`
	Content  string `json:"content"`
}
