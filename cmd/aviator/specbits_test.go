package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"io"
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

const specbitSetReply = `{"specbit_set":{"id":3,"summary":"Signed webhooks","head_sha":"abc",` +
	`"author":{"role":"coding_agent","model":"claude-fable-5-1","harness":"claude-code","skills":null},"created_at":"2026-11-17T00:00:00+00:00","specbits":[` +
	`{"id":31,"key":"gate","category":"Services","title":"Gate","diagram":"flowchart LR\n  a --> b",` +
	`"body":null,"references":[{"type":"file","target":"a.py:40-48"}],"pr_numbers":[12],` +
	`"image":{"sha256":"9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08",` +
	`"alt":"The gate","content_type":"image/png","width":640,"height":480}},` +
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

func TestSpecbitsSubmitSendsFile(t *testing.T) {
	got := useTestServer(t, specbitSetReply)
	body := `{"summary": "s", "author": {"role": "coding_agent"}, "specbits": [{"title": "gate", "x": null}]}` + "\n"
	out := runCommand(t, specbitsSubmitCmd, "r/4", "--file", writeSpecbitFile(t, body))
	if want := "PUT /api/v1/verify/4/specbits " + body; len(*got) != 1 || (*got)[0] != want {
		t.Errorf("requests =\n%s\nwant\n%s", strings.Join(*got, "\n"), want)
	}
	if !strings.Contains(out, "r/4: 2 specbits submitted") {
		t.Errorf("output = %q", out)
	}
}

func TestSpecbitsSubmitJSON(t *testing.T) {
	useTestServer(t, specbitSetReply)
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

func TestSpecbitsList(t *testing.T) {
	got := useTestServer(t, specbitSetReply)
	out := runCommand(t, specbitsListCmd, "r/4")
	if want := "GET /api/v1/verify/4/specbits "; (*got)[0] != want {
		t.Errorf("request = %q, want %q", (*got)[0], want)
	}
	for _, want := range []string{
		"r/4 Signed webhooks\n",
		"submitted 2026-11-17T00:00:00+00:00 · as coding_agent (claude-fable-5-1, claude-code) · at abc\n",
		"ID   CATEGORY    DIAGRAM  BODY  IMAGE  REFS  TITLE\n",
		"#31  Services    yes      no    yes    1     Gate\n",
		"#32  Data model  no       yes   no     0     Model\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("list lacks %q:\n%s", want, out)
		}
	}
}

func TestSpecbitsListNone(t *testing.T) {
	useTestServer(t, `{"specbit_set":null}`)
	if out := runCommand(t, specbitsListCmd, "r/4"); !strings.HasPrefix(out, "No specbits on r/4 yet.") {
		t.Errorf("output = %q", out)
	}

	specbitsFlags.JSON = true
	t.Cleanup(func() { specbitsFlags.JSON = false })
	if out := runCommand(t, specbitsListCmd, "r/4"); out != "{\n  \"id\": \"r/4\",\n  \"specbit_set\": null\n}\n" {
		t.Errorf("json = %q", out)
	}
}

func TestSpecbitsShow(t *testing.T) {
	useTestServer(t, specbitSetReply)
	out := runCommand(t, specbitsShowCmd, "r/4", "31")
	for _, want := range []string{
		"#31 Gate\n  Services · key gate · PRs #12\n" +
			"  submitted 2026-11-17T00:00:00+00:00 · as coding_agent (claude-fable-5-1, claude-code) · at abc\n",
		"References:\n  a.py:40-48\n",
		"\nImage:\n  The gate\n  image/png · 640x480 · sha256 9f86d08\n",
		"Diagram:\n```mermaid\nflowchart LR\n  a --> b\n```\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("show lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Body:") {
		t.Errorf("show has a body for a null one:\n%s", out)
	}
	if out := runCommand(t, specbitsShowCmd, "r/4", "32"); strings.Contains(out, "Image:") {
		t.Errorf("show has an image for a null one:\n%s", out)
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

// TestSpecbitsShowJSONNullHeadSHA checks show --json leaves out a set's null
// head_sha, like list --json does.
func TestSpecbitsShowJSONNullHeadSHA(t *testing.T) {
	useTestServer(t, strings.Replace(specbitSetReply, `"head_sha":"abc"`, `"head_sha":null`, 1))
	specbitsFlags.JSON = true
	t.Cleanup(func() { specbitsFlags.JSON = false })
	out := runCommand(t, specbitsShowCmd, "r/4", "31")
	if strings.Contains(out, `"head_sha"`) || !strings.Contains(out, `"created_at"`) {
		t.Errorf("json = %s", out)
	}
}

// TestSpecbitsShowUnknownID checks an id that isn't in the set, or isn't a
// number, fails with the ids and titles there are.
func TestSpecbitsShowUnknownID(t *testing.T) {
	useTestServer(t, specbitSetReply)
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

func TestSpecbitsErrorUnsupported(t *testing.T) {
	bare := &api.Error{Status: http.StatusNotFound, Method: http.MethodPut, Path: "/api/v1/verify/4/specbits"}
	want := "this Aviator backend doesn't support specbits yet; PUT /api/v1/verify/4/specbits returned 404"
	if err := specbitsError(bare); err == nil || err.Error() != want {
		t.Errorf("bare 404: %v", err)
	}
	notFound := &api.Error{Status: http.StatusNotFound, Code: "not-found", Message: "Runbook not found."}
	if err := specbitsError(notFound); err != notFound {
		t.Errorf("JSON not-found was rewritten: %v", err)
	}
}

// TestSpecbitsSubmitForbidden checks a 403 for a credential that may not
// write reaches the user with the server's message.
func TestSpecbitsSubmitForbidden(t *testing.T) {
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

// TestSpecbitsJSONOmitsAbsentFields checks a field the server sent as null
// is left out of --json, while references stays an array and fields with a
// value stay in.
func TestSpecbitsJSONOmitsAbsentFields(t *testing.T) {
	reply := strings.Replace(specbitSetReply, `"head_sha":"abc"`, `"head_sha":null`, 1)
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
	for key, present := range map[string]bool{"diagram": true, "body": false, "pr_numbers": true, "image": true} {
		if _, ok := diagramOnly[key]; ok != present {
			t.Errorf("diagram-only specbit has %s = %v, want %v:\n%s", key, ok, present, out)
		}
	}
	for key, present := range map[string]bool{"diagram": false, "body": true, "pr_numbers": false, "image": false} {
		if _, ok := textOnly[key]; ok != present {
			t.Errorf("text-only specbit has %s = %v, want %v:\n%s", key, ok, present, out)
		}
	}
	if image, _ := diagramOnly["image"].(map[string]any); image["content_type"] != "image/png" || image["width"] != float64(640) ||
		image["alt"] != "The gate" {
		t.Errorf("image = %v", diagramOnly["image"])
	}
	if refs, ok := textOnly["references"].([]any); !ok || len(refs) != 0 {
		t.Errorf("empty references = %v, want []", textOnly["references"])
	}
}

// TestSpecbitsReadVerifyNotEnabled checks list and show fail with the
// server's message when the account doesn't have Verify.
func TestSpecbitsReadVerifyNotEnabled(t *testing.T) {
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

func TestSpecbitsListWithoutSummary(t *testing.T) {
	useTestServer(t, strings.Replace(specbitSetReply, `"summary":"Signed webhooks"`, `"summary":null`, 1))
	out := runCommand(t, specbitsListCmd, "r/4")
	if want := "r/4\n  submitted 2026-11-17T00:00:00+00:00 · "; !strings.HasPrefix(out, want) {
		t.Errorf("list without a summary:\n%s", out)
	}
	if !strings.Contains(out, "#31  Services    yes      no    yes    1     Gate\n") {
		t.Errorf("list lost its table:\n%s", out)
	}
}

func TestSpecbitsListMultilineSummary(t *testing.T) {
	useTestServer(t, strings.Replace(specbitSetReply, `"summary":"Signed webhooks"`,
		`"summary":"Signed webhooks.\nThe queue never sees a bad one."`, 1))
	out := runCommand(t, specbitsListCmd, "r/4")
	if want := "r/4 Signed webhooks.\n  The queue never sees a bad one.\n  submitted "; !strings.HasPrefix(out, want) {
		t.Errorf("multi-line summary:\n%s", out)
	}
}

// TestSpecbitsSubmitEitherKey checks a file goes out as written under either
// list key, minus a leading BOM, and that the fallback to /artifacts sends the
// list as artifacts whichever key the file used.
func TestSpecbitsSubmitEitherKey(t *testing.T) {
	const rest = `[{"title": "<gate>", "x": null}], "author": {"role": "coding_agent"}}` + "\n"
	for _, tc := range []struct {
		name, file, sent string
		older            bool
	}{
		{name: "specbits", file: `{"summary": "s", "specbits": ` + rest},
		{name: "artifacts", file: `{"summary": "s", "artifacts": ` + rest},
		{name: "BOM", file: "\ufeff" + `{"summary": "s", "specbits": ` + rest, sent: `{"summary": "s", "specbits": ` + rest},
		{name: "specbits on an older backend", older: true, file: `{"summary": "s", "specbits": ` + rest, sent: `{"summary": "s", "artifacts": ` + rest},
		{name: "artifacts on an older backend", older: true, file: `{"summary": "s", "artifacts": ` + rest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := useSpecbitsServer(t, tc.older)
			runCommand(t, specbitsSubmitCmd, "r/4", "--file", writeSpecbitFile(t, tc.file))
			last := (*got)[len(*got)-1]
			if !strings.HasPrefix(last, "PUT ") {
				t.Fatalf("requests = %q", *got)
			}
			sent := last[strings.Index(last, " {")+1:]
			want := cmp.Or(tc.sent, tc.file)
			if tc.older && tc.sent != "" {
				assertSameJSON(t, sent, want)
			} else if sent != want {
				t.Errorf("sent %q\nwant %q", sent, want)
			}
			if !strings.Contains(sent, "<gate>") {
				t.Errorf("HTML characters were escaped: %s", sent)
			}
		})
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

func TestCheckSpecbitsFile(t *testing.T) {
	for _, tc := range []struct {
		name, in, want, err string
		exact               bool
	}{
		{name: "specbits goes out as written", in: "{\"specbits\": [ ],  \"artifact\": 1}\n", want: "{\"specbits\": [ ],  \"artifact\": 1}\n", exact: true},
		{name: "neither key goes out as written", in: "{\"summary\": \"s\"}", want: "{\"summary\": \"s\"}", exact: true},
		{name: "artifacts goes out as written", in: "{\"artifacts\":[ ], \"a\": 1}", want: "{\"artifacts\":[ ], \"a\": 1}", exact: true},
		{name: "BOM is dropped", in: "\ufeff{\"specbits\": []}\n", want: "{\"specbits\": []}\n", exact: true},
		{name: "both keys", in: `{"artifacts": [], "specbits": []}`, err: "the file has both specbits and artifacts; put every specbit under specbits"},
		{name: "both keys, one escaped", in: `{"artif\u0061cts": [], "specbits": []}`, err: "the file has both specbits and artifacts; put every specbit under specbits"},
		{name: "BOM alone", in: "\ufeff", err: "the file isn't valid JSON: unexpected end of JSON input (at byte 0)"},
		{name: "array", in: `[1]`, err: "the file isn't a JSON object"},
		{name: "null", in: `null`, err: "the file isn't a JSON object"},
		{name: "bare word", in: `specbits`, err: "the file isn't valid JSON: invalid character 's' looking for beginning of value (at byte 1)"},
		{name: "empty", in: ``, err: "the file isn't valid JSON: unexpected end of JSON input (at byte 0)"},
		{name: "truncated", in: `{"specbits": [`, err: "the file isn't valid JSON: unexpected end of JSON input (at byte 14)"},
		{name: "trailing comma", in: `{"specbits": [], }`, err: "the file isn't valid JSON: invalid character '}' looking for beginning of object key string (at byte 18)"},
		{name: "data after the object", in: `{"specbits": []} {}`, err: "the file isn't valid JSON: invalid character '{' after top-level value (at byte 18)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := checkSpecbitsFile([]byte(tc.in))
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

// useSpecbitsServer serves specbitSetReply at /specbits, or, for an older
// backend, answers /specbits with a plain 404 and serves the same set under
// the old names at /artifacts.
func useSpecbitsServer(t *testing.T, older bool) *[]string {
	t.Helper()
	artifactSetReply := strings.NewReplacer(`"specbit_set"`, `"artifact_set"`, `"specbits"`, `"artifacts"`).
		Replace(specbitSetReply)
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+r.URL.RequestURI()+" "+string(data))
		switch {
		case !older && strings.HasSuffix(r.URL.Path, "/specbits"):
			_, _ = w.Write([]byte(specbitSetReply))
		case older && strings.HasSuffix(r.URL.Path, "/artifacts"):
			_, _ = w.Write([]byte(artifactSetReply))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("Page not found"))
		}
	}))
	t.Cleanup(srv.Close)
	host, token := config.Av.Aviator.APIHost, config.Av.Aviator.APIToken
	config.Av.Aviator.APIHost, config.Av.Aviator.APIToken = srv.URL, "test-token"
	t.Cleanup(func() { config.Av.Aviator.APIHost, config.Av.Aviator.APIToken = host, token })
	return &got
}

// TestSpecbitsRoundTrip checks the specbit_set list --json prints can be
// submitted again once the ids are dropped, against a current backend and
// against one that only has /artifacts.
func TestSpecbitsRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		name     string
		older    bool
		requests []string
		listKey  string
	}{
		{"current", false, []string{"GET /api/v1/verify/4/specbits", "PUT /api/v1/verify/4/specbits"}, "specbits"},
		{"older", true, []string{
			"GET /api/v1/verify/4/specbits", "GET /api/v1/verify/4/artifacts",
			"PUT /api/v1/verify/4/specbits", "PUT /api/v1/verify/4/artifacts",
		}, "artifacts"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := useSpecbitsServer(t, tc.older)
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
			specbitsFlags.JSON = false
			out := runCommand(t, specbitsSubmitCmd, "r/4", "--file", writeSpecbitFile(t, string(body)))
			if !strings.Contains(out, "r/4: 2 specbits submitted") {
				t.Errorf("output = %q", out)
			}

			if len(*got) != len(tc.requests) {
				t.Fatalf("requests = %q", *got)
			}
			for i, want := range tc.requests {
				if !strings.HasPrefix((*got)[i], want+" ") {
					t.Errorf("request %d = %q, want %q", i, (*got)[i], want)
				}
			}
			last := (*got)[len(*got)-1]
			var sent map[string]any
			if err := json.Unmarshal([]byte(last[strings.Index(last, " {")+1:]), &sent); err != nil {
				t.Fatal(err)
			}
			list, ok := sent[tc.listKey].([]any)
			if !ok || len(list) != 2 || len(sent) != 4 {
				t.Fatalf("sent %v, want the 2 specbits under %s", sent, tc.listKey)
			}
			if key := list[0].(map[string]any)["key"]; key != "gate" {
				t.Errorf("sent key %v, want gate", key)
			}
			wantImage := map[string]any{"sha256": "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08", "alt": "The gate"}
			if image := list[0].(map[string]any)["image"]; !reflect.DeepEqual(image, wantImage) {
				t.Errorf("sent image %v, want %v", image, wantImage)
			}
		})
	}
}

// TestSpecbitsNoBackendSupport checks a backend with neither route is
// reported as unsupported, naming the /artifacts request tried last.
func TestSpecbitsNoBackendSupport(t *testing.T) {
	useSpecbitsServer(t, true)
	host := config.Av.Aviator.APIHost
	srv := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	config.Av.Aviator.APIHost = srv.URL
	t.Cleanup(func() { config.Av.Aviator.APIHost = host })

	cmd := specbitsListCmd
	cmd.SetContext(context.Background())
	err := cmd.RunE(cmd, []string{"r/4"})
	want := "this Aviator backend doesn't support specbits yet; GET /api/v1/verify/4/artifacts returned 404"
	if err == nil || err.Error() != want {
		t.Errorf("err = %v, want %q", err, want)
	}
}

// executeRoot runs the root command with args the way main does, old names
// resolved, and returns what it wrote to stdout and stderr.
func executeRoot(t *testing.T, args ...string) (stdout, stderr string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("AVIATOR_API_HOST", config.Av.Aviator.APIHost)
	t.Setenv("AVIATOR_API_TOKEN", "test-token")
	saved := config.Av
	t.Cleanup(func() { config.Av = saved })

	var errBuf bytes.Buffer
	rootCmd.SetArgs(resolveArtifactsCommand(args, &errBuf))
	var outBuf bytes.Buffer
	rootCmd.SetOut(&outBuf)
	rootCmd.SetErr(&errBuf)
	t.Cleanup(func() {
		rootCmd.SetArgs(nil)
		rootCmd.SetOut(nil)
		rootCmd.SetErr(nil)
		for _, c := range []*cobra.Command{rootCmd, specbitsCmd, specbitsListCmd} {
			if f := c.Flags().Lookup("help"); f != nil {
				_ = f.Value.Set("false")
				f.Changed = false
			}
		}
	})

	osStdout := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	runErr := rootCmd.Execute()
	os.Stdout = osStdout
	_ = w.Close()
	printed, _ := io.ReadAll(r)
	if runErr != nil {
		t.Fatalf("%v: %v", args, runErr)
	}
	return outBuf.String() + string(printed), errBuf.String()
}

// TestOldCommandNamesHidden checks aviator artifacts and aviator artifact
// appear in no help, usage, or completion output.
func TestOldCommandNamesHidden(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--help"}, "specbits    Read and submit"},
		{[]string{"specbits", "--help"}, "Aliases:\n  specbits, specbit\n"},
		{[]string{"__complete", ""}, "\nspecbits\t"},
		{[]string{"__complete", "art"}, ":4\n"},
		{[]string{"__complete", "specbits", ""}, "\nsubmit\t"},
		{[]string{"__complete", "artifacts", ""}, "guidance\t"},
		{[]string{"__complete", "artifacts", "li"}, "list\tList a session's current specbits\n:4\n"},
		{[]string{"__completeNoDesc", "artifact", ""}, "guidance\nlist\nshow\nsubmit\n"},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			out, errOut := executeRoot(t, tc.args...)
			if strings.Contains(strings.ToLower(out+errOut), "artifact") {
				t.Errorf("mentions artifact:\n%s%s", out, errOut)
			}
			if !strings.Contains(out, tc.want) {
				t.Errorf("lacks %q:\n%s", tc.want, out)
			}
		})
	}
	for _, cmd := range []*cobra.Command{rootCmd, specbitsCmd} {
		if usage := strings.ToLower(cmd.UsageString()); strings.Contains(usage, "artifact") {
			t.Errorf("%s usage mentions artifact:\n%s", cmd.Name(), usage)
		}
	}
}

// TestOldCommandNamesRunSpecbits checks aviator artifacts and aviator
// artifact run the specbits commands, noting the new name on stderr only.
func TestOldCommandNamesRunSpecbits(t *testing.T) {
	for _, args := range [][]string{
		{"artifacts", "list", "r/4"},
		{"--debug", "artifact", "list", "r/4"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			got := useTestServer(t, specbitSetReply)
			out, errOut := executeRoot(t, args...)
			if len(*got) != 1 || (*got)[0] != "GET /api/v1/verify/4/specbits " {
				t.Errorf("requests = %q", *got)
			}
			if !strings.Contains(out, "#31  Services    yes      no    yes    1     Gate\n") || strings.Contains(out, "now aviator specbits") {
				t.Errorf("stdout =\n%s", out)
			}
			if !strings.Contains(errOut, "is now aviator specbits") {
				t.Errorf("stderr = %q", errOut)
			}
		})
	}

	t.Run("help artifacts submit", func(t *testing.T) {
		out, errOut := executeRoot(t, "help", "artifacts", "submit")
		if !strings.HasPrefix(out, "Replace a session's specbits with the set in a JSON file") ||
			!strings.Contains(out, "aviator specbits submit <id> [flags]") {
			t.Errorf("stdout =\n%s", out)
		}
		if errOut != "aviator artifacts is now aviator specbits\n" {
			t.Errorf("stderr = %q", errOut)
		}
	})

	var stderr bytes.Buffer
	if cmd, rest, err := rootCmd.Find(resolveArtifactsCommand([]string{"artifacts", "list", "r/4"}, &stderr)); err != nil ||
		cmd != specbitsListCmd || !reflect.DeepEqual(rest, []string{"r/4"}) {
		t.Errorf("artifacts list resolves to %v %v %v", cmd.CommandPath(), rest, err)
	}
	for _, args := range [][]string{
		{},
		{"specbits", "artifacts"},
		{"verify", "artifact"},
		{"--help"},
		{"help"},
		{"help", "verify", "artifacts"},
		{"__complete", "artifacts"},
		{"__complete", "specbits", "artifacts", ""},
	} {
		stderr.Reset()
		if got := resolveArtifactsCommand(args, &stderr); !reflect.DeepEqual(got, args) || stderr.Len() != 0 {
			t.Errorf("%v resolved to %v, stderr %q", args, got, stderr.String())
		}
	}
}
