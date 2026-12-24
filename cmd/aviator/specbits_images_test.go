package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aviator-co/aviator-cli/internal/config"
)

func digestOf(data string) string {
	sum := sha256.Sum256([]byte(data))
	return hex.EncodeToString(sum[:])
}

func writeFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

// useSpecbitImagesServer answers the images declare with an upload URL for
// every sha256 not in had, takes uploads at /upload/<sha256>, and answers
// PUT /specbits with specbitSetReply. images false answers the declare the
// way a backend older than images does.
func useSpecbitImagesServer(t *testing.T, images bool, had ...string) *[]string {
	t.Helper()
	var got []string
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		entry := r.Method + " " + r.URL.RequestURI() + " " + string(data)
		if strings.HasPrefix(r.URL.Path, "/upload/") {
			entry = r.Method + " " + r.URL.Path + " " + r.Header.Get("Content-Type") + " " +
				r.Header.Get("X-Ms-Blob-Type") + " " + string(data)
			if r.Header.Get("Authorization") != "" {
				t.Error("bearer token sent to storage")
			}
		}
		got = append(got, strings.TrimSpace(entry))
		switch {
		case images && r.URL.Path == "/api/v1/verify/4/specbits/images":
			var req struct {
				Images []struct {
					SHA256 string `json:"sha256"`
				} `json:"images"`
			}
			_ = json.Unmarshal(data, &req)
			var slots []map[string]any
			for _, img := range req.Images {
				slot := map[string]any{"sha256": img.SHA256, "already_uploaded": true}
				if !strings.Contains(strings.Join(had, " "), img.SHA256) {
					slot = map[string]any{
						"sha256": img.SHA256, "already_uploaded": false,
						"upload_url": srv.URL + "/upload/" + img.SHA256, "upload_headers": map[string]string{"x-ms-blob-type": "BlockBlob"},
					}
				}
				slots = append(slots, slot)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"images": slots, "upload_url_ttl_seconds": 900})
		case strings.HasPrefix(r.URL.Path, "/upload/"):
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/verify/4/specbits":
			_, _ = w.Write([]byte(specbitSetReply))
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

func sentSpecbits(t *testing.T, requests []string) string {
	t.Helper()
	last := requests[len(requests)-1]
	if !strings.HasPrefix(last, "PUT /api/v1/verify/4/specbits ") {
		t.Fatalf("requests = %q", requests)
	}
	return strings.TrimPrefix(last, "PUT /api/v1/verify/4/specbits ")
}

// TestSpecbitsSubmitUploadsImages checks files are resolved from the JSON
// file's directory, each distinct one is declared once and uploaded unless
// the server has it, and the set goes out with sha256 in place of file and
// every other key as written.
func TestSpecbitsSubmitUploadsImages(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "shots", "gate.png"), "PNGDATA")
	writeFile(t, filepath.Join(dir, "shots", "old.webp"), "WEBPDATA")
	gate, old := digestOf("PNGDATA"), digestOf("WEBPDATA")
	got := useSpecbitImagesServer(t, true, old)
	body := `{"zeta": [1, {"b": 2, "a": "<x>"}], "author": {"role": "coding_agent"}, "specbits": [` +
		`{"title": "Gate", "image": {"file": "shots/gate.png", "alt": "<401>", "extra": true}, "unknown": null},` +
		`{"title": "Again", "image": {"alt": "same file", "file": "shots/../shots/gate.png"}},` +
		`{"title": "Old", "image": {"file": "shots/old.webp"}},` +
		`{"title": "Evidence", "image": {"evidence_id": 9, "alt": "e"}}, "not an object"]}`
	path := filepath.Join(dir, "set.json")
	writeFile(t, path, body)
	out := runCommand(t, specbitsSubmitCmd, "r/4", "--file", path)

	if len(*got) != 3 {
		t.Fatalf("requests = %q", *got)
	}
	assertSameJSON(t, strings.TrimPrefix((*got)[0], "POST /api/v1/verify/4/specbits/images "), `{"images": [`+
		`{"sha256": "`+gate+`", "content_type": "image/png", "size_bytes": 7},`+
		`{"sha256": "`+old+`", "content_type": "image/webp", "size_bytes": 8}]}`)
	if want := "PUT /upload/" + gate + " image/png BlockBlob PNGDATA"; (*got)[1] != want {
		t.Errorf("upload = %q, want %q", (*got)[1], want)
	}
	sent := sentSpecbits(t, *got)
	assertSameJSON(t, sent, `{"zeta": [1, {"a": "<x>", "b": 2}], "author": {"role": "coding_agent"}, "specbits": [`+
		`{"title": "Gate", "image": {"sha256": "`+gate+`", "alt": "<401>", "extra": true}, "unknown": null},`+
		`{"title": "Again", "image": {"alt": "same file", "sha256": "`+gate+`"}},`+
		`{"title": "Old", "image": {"sha256": "`+old+`"}},`+
		`{"title": "Evidence", "image": {"evidence_id": 9, "alt": "e"}}, "not an object"]}`)
	if !strings.Contains(sent, "<401>") {
		t.Errorf("HTML characters were escaped: %s", sent)
	}
	if !strings.Contains(out, "r/4: 2 specbits submitted\n  1 image uploaded, 1 already uploaded\n") {
		t.Errorf("output = %q", out)
	}
}

func TestSpecbitsSubmitImagesJSON(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.jpg"), "A")
	writeFile(t, filepath.Join(dir, "b.jpeg"), "B")
	useSpecbitImagesServer(t, true)
	specbitsFlags.JSON = true
	t.Cleanup(func() { specbitsFlags.JSON = false })
	path := filepath.Join(dir, "set.json")
	writeFile(t, path, `{"specbits": [{"image": {"file": "a.jpg"}}, {"image": {"file": "b.jpeg"}}]}`)
	out := runCommand(t, specbitsSubmitCmd, "r/4", "--file", path)
	var parsed struct {
		ID         string         `json:"id"`
		SpecbitSet map[string]any `json:"specbit_set"`
		Images     map[string]int `json:"images"`
	}
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	if parsed.ID != "r/4" || parsed.SpecbitSet["id"] != float64(3) ||
		parsed.Images["uploaded"] != 2 || parsed.Images["already_uploaded"] != 0 {
		t.Errorf("json = %s", out)
	}
}

// TestSpecbitsSubmitImageFromStdin checks a set read from stdin resolves
// image files from the working directory.
func TestSpecbitsSubmitImageFromStdin(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "shot.png"), "PNG")
	t.Chdir(dir)
	stdinPath := filepath.Join(t.TempDir(), "stdin.json")
	writeFile(t, stdinPath, `{"specbits": [{"image": {"file": "shot.png"}}]}`)
	stdin, err := os.Open(stdinPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stdin.Close() })
	osStdin := os.Stdin
	os.Stdin = stdin
	t.Cleanup(func() { os.Stdin = osStdin })

	got := useSpecbitImagesServer(t, true)
	runCommand(t, specbitsSubmitCmd, "r/4", "--file", "-")
	assertSameJSON(t, sentSpecbits(t, *got), `{"specbits": [{"image": {"sha256": "`+digestOf("PNG")+`"}}]}`)
}

func TestPrepareSpecbitImages(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{
			name: "no image goes out as written",
			in:   "{\"specbits\": [{\"title\": \"a\", \"x\": null}]}\n",
		},
		{
			name: "images by sha256 and evidence_id go out as written",
			in:   `{"specbits": [{"image": {"sha256": "aa", "alt": "x"}}, {"image": {"evidence_id": 3}}, {"image": null}]}`,
		},
		{
			name: "a listed image drops its read-only keys",
			in: `{"author": {"role": "person"}, "specbits": [{"title": "a", "image": {"sha256": "aa", "alt": "x",` +
				` "content_type": "image/png", "width": 10, "height": 20, "other": 1}}, {"image": {"sha256": "bb"}}]}`,
			want: `{"author": {"role": "person"}, "specbits": [{"title": "a", "image": {"sha256": "aa", "alt": "x", "other": 1}},` +
				` {"image": {"sha256": "bb"}}]}`,
		},
		{
			name: "under artifacts",
			in:   `{"artifacts": [{"image": {"sha256": "aa", "width": 10}}]}`,
			want: `{"artifacts": [{"image": {"sha256": "aa"}}]}`,
		},
		{
			name: "read-only keys stay without a sha256",
			in:   `{"specbits": [{"image": {"evidence_id": 3, "width": 10}}]}`,
		},
		{
			name: "a list that isn't one goes out as written",
			in:   `{"specbits": {"image": {"file": "a.png"}}}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, files, err := prepareSpecbitImages([]byte(tc.in), t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if len(files) != 0 {
				t.Errorf("files = %v", files)
			}
			if tc.want == "" {
				if string(got) != tc.in {
					t.Errorf("got %q, want it unchanged", got)
				}
				return
			}
			assertSameJSON(t, string(got), tc.want)
		})
	}
}

func TestPrepareSpecbitImagesRefusesFiles(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "shot.gif"), "GIF")
	writeFile(t, filepath.Join(dir, "empty.png"), "")
	writeFile(t, filepath.Join(dir, "ok.png"), "PNG")
	big, err := os.Create(filepath.Join(dir, "big.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := big.Truncate(maxSpecbitImageBytes + 1); err != nil {
		t.Fatal(err)
	}
	_ = big.Close()
	for _, tc := range []struct{ image, err string }{
		{`{"file": "shot.gif"}`, `specbit 2 "Gate": shot.gif isn't a png, jpg, or webp image`},
		{`{"file": "empty.png"}`, `specbit 2 "Gate": empty.png is empty`},
		{`{"file": "big.png"}`, `specbit 2 "Gate": big.png is 7.0 MiB, over the 7 MiB limit for an image`},
		{`{"file": "missing.png"}`, `specbit 2 "Gate": cannot read missing.png`},
		{`{"file": 3}`, `specbit 2 "Gate": an image's file must be a path`},
		{`{"file": "ok.png", "sha256": "aa"}`, `specbit 2 "Gate": an image takes one of file, sha256, and evidence_id, not file and sha256`},
	} {
		in := `{"specbits": [{"title": "Fine"}, {"title": "Gate", "image": ` + tc.image + `}]}`
		_, _, err := prepareSpecbitImages([]byte(in), dir)
		if err == nil || !strings.HasPrefix(err.Error(), tc.err) {
			t.Errorf("%s: err = %v, want %q", tc.image, err, tc.err)
		}
	}
}

// TestSpecbitsSubmitImagesOlderBackend checks a backend older than images is
// reported as one, whether it refuses the declare or an image in the set,
// and that the set is never sent without the image.
func TestSpecbitsSubmitImagesOlderBackend(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "shot.png"), "PNG")
	path := filepath.Join(dir, "set.json")
	writeFile(t, path, `{"specbits": [{"image": {"file": "shot.png"}}]}`)
	got := useSpecbitImagesServer(t, false)
	cmd := specbitsSubmitCmd
	cmd.SetContext(context.Background())
	if err := cmd.ParseFlags([]string{"--file", path}); err != nil {
		t.Fatal(err)
	}
	want := "this Aviator server doesn't support images in specbits yet"
	if err := cmd.RunE(cmd, []string{"r/4"}); err == nil || err.Error() != want {
		t.Errorf("declare refused: err = %v, want %q", err, want)
	}
	if len(*got) != 1 {
		t.Errorf("requests = %q", *got)
	}

	var puts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		puts = append(puts, string(data))
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"bad-request","message":"Invalid request body","issues":[` +
			"\"Invalid value for `specbits.0.image`: Extra inputs are not permitted\"]}"))
	}))
	t.Cleanup(srv.Close)
	config.Av.Aviator.APIHost = srv.URL
	writeFile(t, path, `{"specbits": [{"image": {"sha256": "aa", "width": 3}}]}`)
	if err := cmd.RunE(cmd, []string{"r/4"}); err == nil || err.Error() != want {
		t.Errorf("PUT refused: err = %v, want %q", err, want)
	}
	if len(puts) != 1 {
		t.Errorf("PUTs = %q", puts)
	}
}
