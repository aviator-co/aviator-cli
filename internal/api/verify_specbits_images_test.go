package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"emperror.dev/errors"
)

func TestDeclareSpecbitImages(t *testing.T) {
	srv, got := routeRequests(t, map[string]routeReply{
		"POST /api/v1/verify/4/specbits/images": {http.StatusOK, `{"images":[` +
			`{"sha256":"aa","upload_url":"https://storage/aa","upload_headers":{"x-ms-blob-type":"BlockBlob"},"already_uploaded":false},` +
			`{"sha256":"bb","upload_url":null,"upload_headers":null,"already_uploaded":true}],"upload_url_ttl_seconds":900}`},
	})
	resp, err := newTestClient(srv).DeclareSpecbitImages(context.Background(), 4, []SpecbitImageDeclaration{
		{SHA256: "aa", ContentType: "image/png", SizeBytes: 3},
		{SHA256: "bb", ContentType: "image/webp", SizeBytes: 5},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := `POST /api/v1/verify/4/specbits/images {"images":[{"sha256":"aa","content_type":"image/png","size_bytes":3},` +
		`{"sha256":"bb","content_type":"image/webp","size_bytes":5}]}`
	if len(*got) != 1 || strings.TrimSpace((*got)[0]) != want {
		t.Errorf("requests = %q", *got)
	}
	if len(resp.Images) != 2 || resp.Images[0].UploadURL != "https://storage/aa" ||
		resp.Images[0].UploadHeaders["x-ms-blob-type"] != "BlockBlob" || !resp.Images[1].AlreadyUploaded ||
		resp.UploadURLTTLSeconds != 900 {
		t.Errorf("resp = %+v", resp)
	}
}

func TestDeclareSpecbitImagesOlderBackend(t *testing.T) {
	srv, _ := routeRequests(t, nil)
	_, err := newTestClient(srv).DeclareSpecbitImages(context.Background(), 4, []SpecbitImageDeclaration{{SHA256: "aa"}})
	if !errors.Is(err, ErrSpecbitImagesUnsupported) {
		t.Errorf("err = %v", err)
	}

	srv, _ = routeRequests(t, map[string]routeReply{
		"POST /api/v1/verify/4/specbits/images": {http.StatusNotFound, `{"error":"not-found","message":"No session 4."}`},
	})
	_, err = newTestClient(srv).DeclareSpecbitImages(context.Background(), 4, []SpecbitImageDeclaration{{SHA256: "aa"}})
	if err == nil || errors.Is(err, ErrSpecbitImagesUnsupported) {
		t.Errorf("a JSON not-found: err = %v", err)
	}
}

func TestSubmitSpecbitsImagesAnOlderBackendRefuses(t *testing.T) {
	imageIssue := "\"Invalid value for `specbits.0.image`: Extra inputs are not permitted\""
	for name, tc := range map[string]struct {
		reply       string
		unsupported bool
		requests    int
	}{
		"image only": {`{"error":"bad-request","message":"Invalid request body","issues":[` + imageIssue + `]}`, true, 1},
		"image and key": {
			`{"error":"bad-request","message":"Invalid request body","issues":[` + imageIssue + "," +
				"\"Invalid value for `specbits.0.key`: Extra inputs are not permitted\"]}", true, 1,
		},
		"on /artifacts": {
			`{"error":"bad-request","message":"Invalid request body","issues":[` +
				"\"Invalid value for `artifacts.0.image`: Extra inputs are not permitted\"]}", true, 1,
		},
		"image and another issue": {
			`{"error":"bad-request","message":"Invalid request body","issues":[` + imageIssue + "," +
				"\"Invalid value for `specbits.0.titel`: Extra inputs are not permitted\"]}", false, 1,
		},
		"an image field": {
			`{"error":"bad-request","message":"Invalid request body","issues":[` +
				"\"Invalid value for `specbits.0.image.width`: Extra inputs are not permitted\"]}", false, 1,
		},
	} {
		srv, got := keylessServer(t, tc.reply)
		_, err := newTestClient(srv).SubmitSpecbits(context.Background(), 123,
			[]byte(`{"specbits": [{"key": "a", "image": {"sha256": "aa"}}]}`))
		if errors.Is(err, ErrSpecbitImagesUnsupported) != tc.unsupported || err == nil || len(*got) != tc.requests {
			t.Errorf("%s: err = %v, requests = %q", name, err, *got)
		}
	}
}
