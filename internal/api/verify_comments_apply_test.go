package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"emperror.dev/errors"
)

// TestApplyComments checks the body goes out byte for byte and both result
// shapes decode.
func TestApplyComments(t *testing.T) {
	srv, got := recordRequests(t, `{"results":[{"ok":true,"thread":`+aviatorThreadJSON+`},`+
		`{"ok":false,"error":"unconfirmed","message":"GitHub didn't answer."}]}`)
	body := `{"threads": [{"id": "av_12", "resolved": null, "comments": [{"body": "hi"}]}]}` + "\n"
	resp, err := newTestClient(srv).ApplyComments(context.Background(), 123, []byte(body))
	if err != nil || len(resp.Results) != 2 {
		t.Fatalf("resp = %+v, err = %v", resp, err)
	}
	if r := resp.Results[0]; !r.OK || r.Thread == nil || r.Thread.ID != "av_12" {
		t.Errorf("result 0 = %+v", r)
	}
	if r := resp.Results[1]; r.OK || r.Thread != nil || r.Error != "unconfirmed" {
		t.Errorf("result 1 = %+v", r)
	}
	if want := "POST /api/v1/verify/123/comments " + body; (*got)[0] != want {
		t.Errorf("request =\n%s\nwant\n%s", (*got)[0], want)
	}
}

// TestApplyCommentsWaitsPastDefaultTimeout checks apply isn't held to the
// default client's timeout, since the server answers only after the batch ran.
func TestApplyCommentsWaitsPastDefaultTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(100 * time.Millisecond)
		_, _ = w.Write([]byte(`{"results":[]}`))
	}))
	t.Cleanup(srv.Close)
	client := newTestClient(srv)
	client.http.Timeout = 20 * time.Millisecond
	if _, err := client.ApplyComments(context.Background(), 123, []byte(`{"threads":[]}`)); err != nil {
		t.Fatalf("err = %v", err)
	}
	if client.http.Timeout != 20*time.Millisecond {
		t.Errorf("default client changed: %v", client.http.Timeout)
	}
}

// TestApplyCommentsMaybeApplied checks failures after sending are marked as
// possibly applied and a 4xx refusal is not.
func TestApplyCommentsMaybeApplied(t *testing.T) {
	prev := applyCommentsTimeout
	applyCommentsTimeout = 20 * time.Millisecond
	t.Cleanup(func() { applyCommentsTimeout = prev })
	for name, c := range map[string]struct {
		status int
		delay  time.Duration
		maybe  bool
	}{
		"timeout":  {http.StatusOK, 100 * time.Millisecond, true},
		"5xx":      {http.StatusBadGateway, 0, true},
		"4xx JSON": {http.StatusBadRequest, 0, false},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			time.Sleep(c.delay)
			w.WriteHeader(c.status)
			_, _ = w.Write([]byte(`{"error":"invalid-input","message":"bad"}`))
		}))
		_, err := newTestClient(srv).ApplyComments(context.Background(), 123, []byte(`{"threads":[]}`))
		srv.Close()
		var maybe *MaybeAppliedError
		if err == nil || errors.As(err, &maybe) != c.maybe {
			t.Errorf("%s: err = %v (%T), want maybe applied %v", name, err, err, c.maybe)
		}
	}
}
