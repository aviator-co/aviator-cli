package api

import (
	"context"
	"fmt"

	"emperror.dev/errors"
)

// ErrSpecbitImagesUnsupported is a backend older than specbit images refusing
// the images route or an image on a specbit.
const ErrSpecbitImagesUnsupported = errors.Sentinel("this Aviator server doesn't support images in specbits yet")

// SpecbitImage is the image a specbit shows, as GET renders it.
type SpecbitImage struct {
	SHA256      string  `json:"sha256"`
	Alt         *string `json:"alt"`
	ContentType string  `json:"content_type"`
	Width       *int    `json:"width"`
	Height      *int    `json:"height"`
}

// SpecbitImageDeclaration declares one image file to upload for specbits.
type SpecbitImageDeclaration struct {
	SHA256      string `json:"sha256"`
	ContentType string `json:"content_type"`
	SizeBytes   int64  `json:"size_bytes"`
}

// SpecbitImageSlot is where one declared image is uploaded to. AlreadyUploaded
// means the server has these bytes, so there is no UploadURL.
type SpecbitImageSlot struct {
	SHA256          string            `json:"sha256"`
	UploadURL       string            `json:"upload_url"`
	UploadHeaders   map[string]string `json:"upload_headers"`
	AlreadyUploaded bool              `json:"already_uploaded"`
}

// SpecbitImageUploads is the response from
// POST /api/v1/verify/<n>/specbits/images.
type SpecbitImageUploads struct {
	Images              []SpecbitImageSlot `json:"images"`
	UploadURLTTLSeconds int                `json:"upload_url_ttl_seconds"`
}

// DeclareSpecbitImages asks for upload slots for images the next specbit set
// refers to by sha256.
func (c *Client) DeclareSpecbitImages(
	ctx context.Context, runbookNumber int, images []SpecbitImageDeclaration,
) (*SpecbitImageUploads, error) {
	path := fmt.Sprintf("/api/v1/verify/%d/specbits/images", runbookNumber)
	body := struct {
		Images []SpecbitImageDeclaration `json:"images"`
	}{images}
	var out SpecbitImageUploads
	err := c.postJSON(ctx, path, body, &out)
	if IsMissingRoute(err) {
		return nil, ErrSpecbitImagesUnsupported
	}
	if err != nil {
		return nil, err
	}
	return &out, nil
}
