package api

import (
	"context"
	"testing"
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
