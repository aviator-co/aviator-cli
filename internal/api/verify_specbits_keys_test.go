package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const unknownKeysReply = `{"error":"bad-request","message":"Invalid request body","issues":[` +
	"\"Invalid value for `specbits.1.key`: Extra inputs are not permitted\"," +
	"\"Invalid value for `specbits.2.key`: Extra inputs are not permitted\"]}"

// keylessServer refuses a body holding a key with reply, as a backend older
// than specbit keys does, and accepts one without.
func keylessServer(t *testing.T, reply string) (*httptest.Server, *[]string) {
	t.Helper()
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		got = append(got, string(data))
		if strings.Contains(string(data), `"key"`) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(reply))
			return
		}
		_, _ = w.Write([]byte(specbitSetJSON))
	}))
	t.Cleanup(srv.Close)
	return srv, &got
}

func TestSubmitSpecbitsDropsKeysAnOlderBackendRefuses(t *testing.T) {
	srv, got := keylessServer(t, unknownKeysReply)
	body := `{"summary": "a <b>", "specbits": [{"title": "One", "key": "one", "pr_numbers": [12]}, {"title": "Two", "key": "two"}]}`
	resp, err := newTestClient(srv).SubmitSpecbits(context.Background(), 123, []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	checkSpecbitSet(t, resp)
	if !resp.KeysDropped {
		t.Error("KeysDropped = false")
	}
	if len(*got) != 2 || (*got)[0] != body {
		t.Fatalf("requests = %q", *got)
	}
	var sent any
	if err := json.Unmarshal([]byte((*got)[1]), &sent); err != nil {
		t.Fatal(err)
	}
	compact, _ := encodeUnescaped(sent)
	want := `{"specbits":[{"pr_numbers":[12],"title":"One"},{"title":"Two"}],"summary":"a <b>"}`
	if strings.TrimSpace(string(compact)) != want {
		t.Errorf("sent %s, want %s", compact, want)
	}
}

// TestSubmitSpecbitsKeepsOtherErrors checks a submission with anything else
// wrong is never sent again without its keys.
func TestSubmitSpecbitsKeepsOtherErrors(t *testing.T) {
	for name, reply := range map[string]string{
		"another issue too": strings.Replace(unknownKeysReply, "specbits.2.key", "specbits.2.titel", 1),
		"key too long": `{"error":"bad-request","message":"Invalid request body","issues":[` +
			"\"Invalid value for `specbits.1.key`: String should have at most 100 characters\"]}",
		"no issues": `{"error":"invalid-input","message":"Specbit 2 has the same key as specbit 1."}`,
	} {
		srv, got := keylessServer(t, reply)
		_, err := newTestClient(srv).SubmitSpecbits(context.Background(), 123, []byte(`{"specbits": [{"key": "a"}]}`))
		if err == nil || len(*got) != 1 {
			t.Errorf("%s: err = %v, requests = %q", name, err, *got)
		}
	}
}
