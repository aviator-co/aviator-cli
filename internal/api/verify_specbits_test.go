package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"emperror.dev/errors"
)

const specbitSetJSON = `{"specbit_set":{"id":3,"summary":"Signed webhooks","head_sha":null,` +
	`"author":{"role":"coding_agent","model":"claude-fable-5-1","harness":"claude-code","skills":null},"created_at":"2026-11-17T00:00:00+00:00","specbits":[` +
	`{"id":31,"category":"Services","title":"Gate","diagram":"flowchart LR\n  a --> b",` +
	`"body":null,"references":[{"type":"file","target":"a.py:40-48"}],"pr_numbers":null}]}}`

// artifactSetJSON is specbitSetJSON as a backend that only has /artifacts
// answers it.
var artifactSetJSON = strings.NewReplacer(`"specbit_set"`, `"artifact_set"`, `"specbits"`, `"artifacts"`).
	Replace(specbitSetJSON)

type routeReply struct {
	status int
	body   string
}

// routeRequests serves replies by "METHOD path" and answers anything else
// the way a backend without the route does: a plain-text 404 with no JSON
// error code.
func routeRequests(t *testing.T, replies map[string]routeReply) (*httptest.Server, *[]string) {
	t.Helper()
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+r.URL.RequestURI()+" "+string(data))
		reply, ok := replies[r.Method+" "+r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("Page not found"))
			return
		}
		w.WriteHeader(reply.status)
		_, _ = w.Write([]byte(reply.body))
	}))
	t.Cleanup(srv.Close)
	return srv, &got
}

func checkSpecbitSet(t *testing.T, resp *SpecbitSetResponse) {
	t.Helper()
	if resp == nil || resp.SpecbitSet == nil || len(resp.SpecbitSet.Specbits) != 1 {
		t.Fatalf("resp = %+v", resp)
	}
	set := resp.SpecbitSet
	if set.ID != 3 || set.Summary == nil || *set.Summary != "Signed webhooks" || set.Author == nil ||
		set.Author.Harness != "claude-code" || set.CreatedAt == "" {
		t.Errorf("set = %+v", set)
	}
	s := set.Specbits[0]
	if s.ID != 31 || s.Body != nil || s.Diagram == nil || s.References[0].Target != "a.py:40-48" || s.PRNumbers != nil {
		t.Errorf("specbit = %+v", s)
	}
}

// TestSubmitSpecbits checks the body goes out byte for byte, since unknown
// keys are the server's to reject.
func TestSubmitSpecbits(t *testing.T) {
	srv, got := recordRequests(t, specbitSetJSON)
	body := `{"summary": "s", "author": {"role": "coding_agent"}, "specbits": [], "extra": null}` + "\n"
	resp, err := newTestClient(srv).SubmitSpecbits(context.Background(), 123, []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	checkSpecbitSet(t, resp)
	if want := "PUT /api/v1/verify/123/specbits " + body; len(*got) != 1 || (*got)[0] != want {
		t.Errorf("requests = %q, want %q", *got, want)
	}
}

func TestSpecbitSetNullSummary(t *testing.T) {
	var resp SpecbitSetResponse
	if err := json.Unmarshal([]byte(`{"specbit_set":{"id":3,"summary":null,"specbits":[]}}`), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.SpecbitSet == nil || resp.SpecbitSet.Summary != nil {
		t.Errorf("set = %+v", resp.SpecbitSet)
	}
}

func TestGetSpecbits(t *testing.T) {
	srv, got := recordRequests(t, specbitSetJSON)
	resp, err := newTestClient(srv).GetSpecbits(context.Background(), 123)
	if err != nil {
		t.Fatal(err)
	}
	checkSpecbitSet(t, resp)
	if want := "GET /api/v1/verify/123/specbits "; len(*got) != 1 || (*got)[0] != want {
		t.Errorf("requests = %q, want %q", *got, want)
	}

	srv, _ = recordRequests(t, `{"specbit_set":null}`)
	resp, err = newTestClient(srv).GetSpecbits(context.Background(), 123)
	if err != nil || resp.SpecbitSet != nil {
		t.Errorf("resp = %+v, err = %v", resp, err)
	}
}

// TestSpecbitsFallBackToArtifacts checks a backend without /specbits is
// asked at /artifacts under the old keys, and its answer read the same way.
func TestSpecbitsFallBackToArtifacts(t *testing.T) {
	for _, missing := range []routeReply{
		{http.StatusNotFound, "Page not found"},
		{http.StatusMethodNotAllowed, "<!doctype html><title>405 Method Not Allowed</title>"},
	} {
		srv, got := routeRequests(t, map[string]routeReply{
			"GET /api/v1/verify/123/specbits":  missing,
			"PUT /api/v1/verify/123/specbits":  missing,
			"GET /api/v1/verify/123/artifacts": {http.StatusOK, artifactSetJSON},
			"PUT /api/v1/verify/123/artifacts": {http.StatusOK, artifactSetJSON},
		})
		client := newTestClient(srv)

		resp, err := client.GetSpecbits(context.Background(), 123)
		if err != nil {
			t.Fatalf("%d: %v", missing.status, err)
		}
		checkSpecbitSet(t, resp)

		body := `{"summary": "<s>", "specbits": [{"title": "gate"}], "author": {"role": "coding_agent"}}`
		resp, err = client.SubmitSpecbits(context.Background(), 123, []byte(body))
		if err != nil {
			t.Fatalf("%d: %v", missing.status, err)
		}
		checkSpecbitSet(t, resp)

		if len(*got) != 4 {
			t.Fatalf("%d: requests = %q", missing.status, *got)
		}
		for i, want := range []string{
			"GET /api/v1/verify/123/specbits ",
			"GET /api/v1/verify/123/artifacts ",
			"PUT /api/v1/verify/123/specbits " + body,
		} {
			if (*got)[i] != want {
				t.Errorf("%d: request %d = %q, want %q", missing.status, i, (*got)[i], want)
			}
		}
		const prefix = "PUT /api/v1/verify/123/artifacts "
		sent, ok := strings.CutPrefix((*got)[3], prefix)
		if !ok {
			t.Fatalf("%d: request 3 = %q", missing.status, (*got)[3])
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal([]byte(sent), &fields); err != nil {
			t.Fatal(err)
		}
		if _, ok := fields["specbits"]; ok || string(fields["artifacts"]) != `[{"title":"gate"}]` ||
			string(fields["summary"]) != `"<s>"` || len(fields) != 3 {
			t.Errorf("%d: sent %s", missing.status, sent)
		}
	}

	srv, _ := routeRequests(t, map[string]routeReply{
		"GET /api/v1/verify/123/artifacts": {http.StatusOK, `{"artifact_set":null}`},
	})
	resp, err := newTestClient(srv).GetSpecbits(context.Background(), 123)
	if err != nil || resp.SpecbitSet != nil {
		t.Errorf("null set: resp = %+v, err = %v", resp, err)
	}
}

// TestSpecbitsNoFallBack checks an error from the /specbits route itself,
// coded or not a 404 or 405, is returned without trying /artifacts.
func TestSpecbitsNoFallBack(t *testing.T) {
	for name, reply := range map[string]routeReply{
		"review not found": {http.StatusNotFound, `{"error":"not-found","message":"Runbook not found."}`},
		"validation":       {http.StatusBadRequest, `{"error":"invalid-input","message":"specbits: Field required"}`},
		"bare 400":         {http.StatusBadRequest, "Bad Request"},
		"forbidden":        {http.StatusForbidden, `{"error":"forbidden","message":"No."}`},
		"server error":     {http.StatusInternalServerError, "Internal Server Error"},
	} {
		srv, got := routeRequests(t, map[string]routeReply{
			"GET /api/v1/verify/123/specbits":  reply,
			"PUT /api/v1/verify/123/specbits":  reply,
			"GET /api/v1/verify/123/artifacts": {http.StatusOK, artifactSetJSON},
			"PUT /api/v1/verify/123/artifacts": {http.StatusOK, artifactSetJSON},
		})
		client := newTestClient(srv)
		_, getErr := client.GetSpecbits(context.Background(), 123)
		_, putErr := client.SubmitSpecbits(context.Background(), 123, []byte(`{"specbits": []}`))
		for _, err := range []error{getErr, putErr} {
			var ae *Error
			if !errors.As(err, &ae) || ae.Status != reply.status || !strings.HasSuffix(ae.Path, "/specbits") {
				t.Errorf("%s: err = %v", name, err)
			}
		}
		if len(*got) != 2 {
			t.Errorf("%s: requests = %q", name, *got)
		}
	}
}

// TestSpecbitsMissingEverywhere checks a backend with neither route reports
// the /artifacts request it tried last.
func TestSpecbitsMissingEverywhere(t *testing.T) {
	srv, got := routeRequests(t, nil)
	_, err := newTestClient(srv).GetSpecbits(context.Background(), 123)
	var ae *Error
	if !IsMissingRoute(err) || !errors.As(err, &ae) || ae.Path != "/api/v1/verify/123/artifacts" {
		t.Errorf("err = %v", err)
	}
	if len(*got) != 2 {
		t.Errorf("requests = %q", *got)
	}
}

func TestSpecbitsKeyToArtifacts(t *testing.T) {
	for in, want := range map[string]string{
		`{"artifacts": []}`: `{"artifacts": []}`,
		`[1]`:               `[1]`,
		`not json`:          `not json`,
		`{"specbits": [1]}`: "{\"artifacts\":[1]}\n",
	} {
		got, err := specbitsKeyToArtifacts([]byte(in))
		if err != nil || string(got) != want {
			t.Errorf("%s: got %q, %v, want %q", in, got, err, want)
		}
	}
}
