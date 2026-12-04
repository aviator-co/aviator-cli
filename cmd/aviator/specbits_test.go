package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/aviator-co/aviator-cli/internal/api"
	"github.com/aviator-co/aviator-cli/internal/config"
	"github.com/spf13/cobra"
)

const artifactSetReply = `{"artifact_set":{"id":3,"summary":"Signed webhooks","head_sha":"abc",` +
	`"author":{"role":"coding_agent","model":"claude-fable-5-1","harness":"claude-code","skills":null},"created_at":"2026-11-17T00:00:00+00:00","artifacts":[` +
	`{"id":31,"category":"Services","title":"Gate","diagram":"flowchart LR\n  a --> b",` +
	`"body":null,"references":[{"type":"file","target":"a.py:40-48"}],"pr_numbers":[12]},` +
	`{"id":32,"category":"Data model","title":"Model","diagram":null,` +
	`"body":"Adds a table.","references":[],"pr_numbers":null}]}}`

func writeSpecbitFile(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "specbits.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestArtifactsSubmitSendsFile(t *testing.T) {
	got := useTestServer(t, artifactSetReply)
	body := `{"summary": "s", "author": {"role": "coding_agent"}, "artifacts": [{"title": "gate", "x": null}]}` + "\n"
	out := runCommand(t, specbitsSubmitCmd, "r/4", "--file", writeSpecbitFile(t, body))
	if want := "PUT /api/v1/verify/4/artifacts " + body; len(*got) != 1 || (*got)[0] != want {
		t.Errorf("requests =\n%s\nwant\n%s", strings.Join(*got, "\n"), want)
	}
	if !strings.Contains(out, "r/4: 2 specbits submitted") {
		t.Errorf("output = %q", out)
	}
}

func TestArtifactsSubmitJSON(t *testing.T) {
	useTestServer(t, artifactSetReply)
	specbitsFlags.JSON = true
	t.Cleanup(func() { specbitsFlags.JSON = false })
	out := runCommand(t, specbitsSubmitCmd, "r/4", "--file", writeSpecbitFile(t, "{}"))
	var parsed struct {
		ID         string `json:"id"`
		SpecbitSet struct {
			ID        int            `json:"id"`
			Summary   string         `json:"summary"`
			Author    map[string]any `json:"author"`
			CreatedAt string         `json:"created_at"`
			Specbits  []struct {
				ID         int              `json:"id"`
				References []map[string]any `json:"references"`
			} `json:"specbits"`
		} `json:"specbit_set"`
	}
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	s := parsed.SpecbitSet
	if parsed.ID != "r/4" || s.ID != 3 || len(s.Specbits) != 2 || s.Specbits[0].ID != 31 || s.Specbits[1].ID != 32 ||
		s.Specbits[1].References == nil ||
		s.Author["role"] != "coding_agent" || s.Author["model"] != "claude-fable-5-1" ||
		s.CreatedAt != "2026-11-17T00:00:00+00:00" || s.Summary != "Signed webhooks" {
		t.Errorf("json = %s", out)
	}
}

func TestArtifactsList(t *testing.T) {
	got := useTestServer(t, artifactSetReply)
	out := runCommand(t, specbitsListCmd, "r/4")
	if want := "GET /api/v1/verify/4/artifacts "; (*got)[0] != want {
		t.Errorf("request = %q, want %q", (*got)[0], want)
	}
	for _, want := range []string{
		"r/4 Signed webhooks\n",
		"submitted 2026-11-17T00:00:00+00:00 · as coding_agent (claude-fable-5-1, claude-code) · at abc\n",
		"ID   CATEGORY    DIAGRAM  BODY  REFS  TITLE\n",
		"#31  Services    yes      no    1     Gate\n",
		"#32  Data model  no       yes   0     Model\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("list lacks %q:\n%s", want, out)
		}
	}
}

func TestArtifactsListNone(t *testing.T) {
	useTestServer(t, `{"artifact_set":null}`)
	if out := runCommand(t, specbitsListCmd, "r/4"); !strings.HasPrefix(out, "No specbits on r/4 yet.") {
		t.Errorf("output = %q", out)
	}

	specbitsFlags.JSON = true
	t.Cleanup(func() { specbitsFlags.JSON = false })
	if out := runCommand(t, specbitsListCmd, "r/4"); out != "{\n  \"id\": \"r/4\",\n  \"specbit_set\": null\n}\n" {
		t.Errorf("json = %q", out)
	}
}

func TestArtifactsShow(t *testing.T) {
	useTestServer(t, artifactSetReply)
	out := runCommand(t, specbitsShowCmd, "r/4", "31")
	for _, want := range []string{
		"#31 Gate\n  Services · PRs #12\n" +
			"  submitted 2026-11-17T00:00:00+00:00 · as coding_agent (claude-fable-5-1, claude-code) · at abc\n",
		"References:\n  a.py:40-48\n",
		"Diagram:\n```mermaid\nflowchart LR\n  a --> b\n```\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("show lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Body:") {
		t.Errorf("show has a body for a null one:\n%s", out)
	}

	specbitsFlags.JSON = true
	t.Cleanup(func() { specbitsFlags.JSON = false })
	var parsed struct {
		ID        string            `json:"id"`
		HeadSHA   string            `json:"head_sha"`
		Author    map[string]string `json:"author"`
		CreatedAt string            `json:"created_at"`
		Specbit   struct {
			ID        int    `json:"id"`
			Body      string `json:"body"`
			PRNumbers []int  `json:"pr_numbers"`
		} `json:"specbit"`
	}
	out = runCommand(t, specbitsShowCmd, "r/4", "#32")
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	if parsed.ID != "r/4" || parsed.Specbit.ID != 32 || parsed.Specbit.Body != "Adds a table." ||
		parsed.HeadSHA != "abc" || parsed.Author["role"] != "coding_agent" ||
		parsed.CreatedAt != "2026-11-17T00:00:00+00:00" {
		t.Errorf("json = %s", out)
	}
}

// TestArtifactsShowJSONNullHeadSHA checks show --json leaves out a set's null
// head_sha, like list --json does.
func TestArtifactsShowJSONNullHeadSHA(t *testing.T) {
	useTestServer(t, strings.Replace(artifactSetReply, `"head_sha":"abc"`, `"head_sha":null`, 1))
	specbitsFlags.JSON = true
	t.Cleanup(func() { specbitsFlags.JSON = false })
	out := runCommand(t, specbitsShowCmd, "r/4", "31")
	if strings.Contains(out, `"head_sha"`) || !strings.Contains(out, `"created_at"`) {
		t.Errorf("json = %s", out)
	}
}

// TestArtifactsShowUnknownID checks an id that isn't in the set, or isn't a
// number, fails with the ids and titles there are.
func TestArtifactsShowUnknownID(t *testing.T) {
	useTestServer(t, artifactSetReply)
	cmd := specbitsShowCmd
	cmd.SetContext(context.Background())
	const known = ". The specbits on r/4 are:\n  #31  Gate\n  #32  Model"
	for arg, want := range map[string]string{
		"99":   "no specbit #99" + known,
		"gate": `invalid specbit ID "gate", expected a positive number` + known,
		"0":    `invalid specbit ID "0", expected a positive number` + known,
		"#-3":  `invalid specbit ID "#-3", expected a positive number` + known,
	} {
		if err := cmd.RunE(cmd, []string{"r/4", arg}); err == nil || err.Error() != want {
			t.Errorf("show %s: err = %v, want %q", arg, err, want)
		}
	}
}

func TestArtifactsErrorUnsupported(t *testing.T) {
	bare := &api.Error{Status: http.StatusNotFound, Method: http.MethodPut, Path: "/api/v1/verify/4/artifacts"}
	want := "this Aviator backend doesn't support specbits yet; PUT /api/v1/verify/4/artifacts returned 404"
	if err := specbitsError(bare); err == nil || err.Error() != want {
		t.Errorf("bare 404: %v", err)
	}
	notFound := &api.Error{Status: http.StatusNotFound, Code: "not-found", Message: "Runbook not found."}
	if err := specbitsError(notFound); err != notFound {
		t.Errorf("JSON not-found was rewritten: %v", err)
	}
}

// TestArtifactsSubmitForbidden checks a 403 for a credential that may not
// write reaches the user with the server's message.
func TestArtifactsSubmitForbidden(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error": "forbidden", "message": "Artifacts are written from the Aviator web app, ` +
			`aviator-cli or a user access token."}`))
	}))
	t.Cleanup(srv.Close)
	host, token := config.Av.Aviator.APIHost, config.Av.Aviator.APIToken
	config.Av.Aviator.APIHost, config.Av.Aviator.APIToken = srv.URL, "test-token"
	t.Cleanup(func() { config.Av.Aviator.APIHost, config.Av.Aviator.APIToken = host, token })

	cmd := specbitsSubmitCmd
	cmd.SetContext(context.Background())
	if err := cmd.ParseFlags([]string{"--file", writeSpecbitFile(t, "{}")}); err != nil {
		t.Fatal(err)
	}
	err := cmd.RunE(cmd, []string{"r/4"})
	if err == nil || !strings.Contains(err.Error(), "Artifacts are written from the Aviator web app") {
		t.Errorf("err = %v", err)
	}
}

// TestArtifactsJSONOmitsAbsentFields checks a field the server sent as null
// is left out of --json, while references stays an array and fields with a
// value stay in.
func TestArtifactsJSONOmitsAbsentFields(t *testing.T) {
	reply := strings.Replace(artifactSetReply, `"head_sha":"abc"`, `"head_sha":null`, 1)
	useTestServer(t, strings.Replace(reply, `"summary":"Signed webhooks"`, `"summary":null`, 1))
	specbitsFlags.JSON = true
	t.Cleanup(func() { specbitsFlags.JSON = false })
	out := runCommand(t, specbitsSubmitCmd, "r/4", "--file", writeSpecbitFile(t, "{}"))
	var parsed struct {
		SpecbitSet struct {
			Specbits []map[string]any `json:"specbits"`
		} `json:"specbit_set"`
	}
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	for _, key := range []string{`"head_sha"`, `"summary"`} {
		if strings.Contains(out, key) {
			t.Errorf("null %s printed:\n%s", key, out)
		}
	}
	diagramOnly, textOnly := parsed.SpecbitSet.Specbits[0], parsed.SpecbitSet.Specbits[1]
	for key, present := range map[string]bool{"diagram": true, "body": false, "pr_numbers": true} {
		if _, ok := diagramOnly[key]; ok != present {
			t.Errorf("diagram-only artifact has %s = %v, want %v:\n%s", key, ok, present, out)
		}
	}
	for key, present := range map[string]bool{"diagram": false, "body": true, "pr_numbers": false} {
		if _, ok := textOnly[key]; ok != present {
			t.Errorf("text-only artifact has %s = %v, want %v:\n%s", key, ok, present, out)
		}
	}
	if refs, ok := textOnly["references"].([]any); !ok || len(refs) != 0 {
		t.Errorf("empty references = %v, want []", textOnly["references"])
	}
}

// TestArtifactsReadVerifyNotEnabled checks list and show fail with the
// server's message when the account doesn't have Verify.
func TestArtifactsReadVerifyNotEnabled(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":"verify-not-enabled","message":"Verification is not enabled."}`))
	}))
	t.Cleanup(srv.Close)
	host, token := config.Av.Aviator.APIHost, config.Av.Aviator.APIToken
	config.Av.Aviator.APIHost, config.Av.Aviator.APIToken = srv.URL, "test-token"
	t.Cleanup(func() { config.Av.Aviator.APIHost, config.Av.Aviator.APIToken = host, token })

	for _, tc := range []struct {
		cmd  *cobra.Command
		args []string
	}{
		{specbitsListCmd, []string{"r/4"}},
		{specbitsShowCmd, []string{"r/4", "31"}},
	} {
		tc.cmd.SetContext(context.Background())
		err := tc.cmd.RunE(tc.cmd, tc.args)
		if err == nil || !strings.Contains(err.Error(), "(403): Verification is not enabled.") {
			t.Errorf("%s: err = %v", tc.cmd.Name(), err)
		}
	}
}

func TestArtifactsListWithoutSummary(t *testing.T) {
	useTestServer(t, strings.Replace(artifactSetReply, `"summary":"Signed webhooks"`, `"summary":null`, 1))
	out := runCommand(t, specbitsListCmd, "r/4")
	if want := "r/4\n  submitted 2026-11-17T00:00:00+00:00 · "; !strings.HasPrefix(out, want) {
		t.Errorf("list without a summary:\n%s", out)
	}
	if !strings.Contains(out, "#31  Services    yes      no    1     Gate\n") {
		t.Errorf("list lost its table:\n%s", out)
	}
}

func TestArtifactsListMultilineSummary(t *testing.T) {
	useTestServer(t, strings.Replace(artifactSetReply, `"summary":"Signed webhooks"`,
		`"summary":"Signed webhooks.\nThe queue never sees a bad one."`, 1))
	out := runCommand(t, specbitsListCmd, "r/4")
	if want := "r/4 Signed webhooks.\n  The queue never sees a bad one.\n  submitted "; !strings.HasPrefix(out, want) {
		t.Errorf("multi-line summary:\n%s", out)
	}
}

// TestSpecbitsSubmitRenamesSpecbitsKey checks a file that uses the specbits
// key reaches the server as artifacts with its values intact.
func TestSpecbitsSubmitRenamesSpecbitsKey(t *testing.T) {
	got := useTestServer(t, artifactSetReply)
	body := `{"summary": "s",` + "\n" + `  "specbits" : [{"title": "<gate>", "x": null}], "author": {"role": "coding_agent"}}` + "\n"
	runCommand(t, specbitsSubmitCmd, "r/4", "--file", writeSpecbitFile(t, body))
	const prefix = "PUT /api/v1/verify/4/artifacts "
	if len(*got) != 1 || !strings.HasPrefix((*got)[0], prefix) {
		t.Fatalf("requests = %q", *got)
	}
	sent := strings.TrimPrefix((*got)[0], prefix)
	assertSameJSON(t, sent, `{"summary": "s", "artifacts": [{"title": "<gate>", "x": null}], "author": {"role": "coding_agent"}}`)
	if !strings.Contains(sent, "<gate>") {
		t.Errorf("HTML characters were escaped: %s", sent)
	}
}

func assertSameJSON(t *testing.T, got, want string) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal([]byte(got), &g); err != nil {
		t.Fatalf("%v: %s", err, got)
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(g, w) {
		t.Errorf("got %s\nwant %s", got, want)
	}
}

func TestSpecbitsToWire(t *testing.T) {
	for _, tc := range []struct {
		name, in, want, err string
		exact               bool
	}{
		{name: "old key only goes out as written", in: "{\"artifacts\": [ ],  \"specbit\": 1}\n", want: "{\"artifacts\": [ ],  \"specbit\": 1}\n", exact: true},
		{name: "renamed", in: `{"specbits":[{"specbits":1}], "a": {"specbits": [1, "x"]}}`, want: `{"artifacts":[{"specbits":1}], "a": {"specbits": [1, "x"]}}`},
		{name: "escaped key", in: `{"spec\u0062its": []}`, want: `{"artifacts": []}`},
		{name: "both keys", in: `{"artifacts": [], "specbits": []}`, err: "the file has both specbits and artifacts; put every specbit under specbits"},
		{name: "array", in: `[1]`, err: "the file isn't a JSON object"},
		{name: "null", in: `null`, err: "the file isn't a JSON object"},
		{name: "bare word", in: `specbits`, err: "the file isn't valid JSON: invalid character 's' looking for beginning of value (at byte 1)"},
		{name: "empty", in: ``, err: "the file isn't valid JSON: unexpected end of JSON input (at byte 0)"},
		{name: "truncated", in: `{"specbits": [`, err: "the file isn't valid JSON: unexpected end of JSON input (at byte 14)"},
		{name: "trailing comma", in: `{"specbits": [], }`, err: "the file isn't valid JSON: invalid character '}' looking for beginning of object key string (at byte 18)"},
		{name: "data after the object", in: `{"specbits": []} {}`, err: "the file isn't valid JSON: invalid character '{' after top-level value (at byte 18)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := specbitsToWire([]byte(tc.in))
			if tc.err != "" {
				if err == nil || err.Error() != tc.err {
					t.Errorf("err = %v, want %q", err, tc.err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tc.exact {
				if string(got) != tc.want {
					t.Errorf("got %q, want %q", got, tc.want)
				}
				return
			}
			assertSameJSON(t, string(got), tc.want)
		})
	}
}

// TestSpecbitsRoundTrip checks the specbit_set list --json prints can be
// submitted again once the ids are dropped.
func TestSpecbitsRoundTrip(t *testing.T) {
	got := useTestServer(t, artifactSetReply)
	specbitsFlags.JSON = true
	t.Cleanup(func() { specbitsFlags.JSON = false })
	var listed struct {
		SpecbitSet map[string]any `json:"specbit_set"`
	}
	if err := json.Unmarshal([]byte(runCommand(t, specbitsListCmd, "r/4")), &listed); err != nil {
		t.Fatal(err)
	}
	set := listed.SpecbitSet
	delete(set, "id")
	delete(set, "created_at")
	for _, s := range set["specbits"].([]any) {
		delete(s.(map[string]any), "id")
	}
	body, err := json.Marshal(set)
	if err != nil {
		t.Fatal(err)
	}
	runCommand(t, specbitsSubmitCmd, "r/4", "--file", writeSpecbitFile(t, string(body)))
	var sent map[string]any
	if err := json.Unmarshal([]byte(strings.TrimPrefix((*got)[1], "PUT /api/v1/verify/4/artifacts ")), &sent); err != nil {
		t.Fatal(err)
	}
	if _, ok := sent["specbits"]; ok {
		t.Errorf("sent specbits: %v", sent)
	}
	if sb, ok := sent["artifacts"].([]any); !ok || len(sb) != 2 {
		t.Errorf("sent artifacts = %v", sent["artifacts"])
	}
}
