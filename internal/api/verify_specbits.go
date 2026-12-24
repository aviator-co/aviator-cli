package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"emperror.dev/errors"
)

// SpecbitReference points a specbit at code. Type is file; Target is a path,
// path:40, or path:40-48.
type SpecbitReference struct {
	Type   string `json:"type"`
	Target string `json:"target"`
}

// Specbit describes one part of how a change is built: a Mermaid diagram, a
// markdown body, or both, with the files it's about. Key is the submitter's
// name for it, which carries its identity from one submission to the next; nil
// when it has none or the backend predates keys. Image is nil when it has none.
type Specbit struct {
	ID         int                `json:"id"`
	Key        *string            `json:"key"`
	Category   string             `json:"category"`
	Title      string             `json:"title"`
	Diagram    *string            `json:"diagram"`
	Body       *string            `json:"body"`
	References []SpecbitReference `json:"references"`
	PRNumbers  []int              `json:"pr_numbers"`
	Image      *SpecbitImage      `json:"image"`
}

// SpecbitSet is one submission of a session's specbits. Author is who
// submitted it, the same shape decisions carry.
type SpecbitSet struct {
	ID        int             `json:"id"`
	Summary   *string         `json:"summary"`
	HeadSHA   *string         `json:"head_sha"`
	Author    *DecisionAuthor `json:"author"`
	CreatedAt string          `json:"created_at"`
	Specbits  []Specbit       `json:"specbits"`
}

// SpecbitSetResponse wraps a session's current specbit set, null on a GET
// before anything was submitted.
type SpecbitSetResponse struct {
	SpecbitSet *SpecbitSet `json:"specbit_set"`
	// KeysDropped is set when the backend predates specbit keys, so the set
	// was submitted without them.
	KeysDropped bool `json:"-"`
}

// SubmitSpecbits sends body, a whole specbit set, to PUT
// /api/v1/verify/<n>/specbits as is. The server's strict models validate it,
// and a Go round trip would drop the unknown fields they reject. When all a
// backend rejects is the specbits' keys, it is asked once more without them;
// when it rejects their images too, it doesn't support images.
func (c *Client) SubmitSpecbits(ctx context.Context, runbookNumber int, body []byte) (*SpecbitSetResponse, error) {
	resp, err := c.submitSpecbits(ctx, runbookNumber, body)
	fields := unknownSpecbitFields(err)
	if fields["image"] {
		return nil, ErrSpecbitImagesUnsupported
	}
	if !fields["key"] {
		return resp, err
	}
	body, err = dropSpecbitKeys(body)
	if err != nil {
		return nil, err
	}
	resp, err = c.submitSpecbits(ctx, runbookNumber, body)
	if err != nil {
		return nil, err
	}
	resp.KeysDropped = true
	return resp, nil
}

func (c *Client) submitSpecbits(ctx context.Context, runbookNumber int, body []byte) (*SpecbitSetResponse, error) {
	var out SpecbitSetResponse
	err := c.doPayload(ctx, http.MethodPut, specbitsPath(runbookNumber), body, &out)
	if IsMissingRoute(err) {
		return c.submitArtifacts(ctx, runbookNumber, body)
	}
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// GetSpecbits fetches a session's current specbit set. SpecbitSet is nil
// when nothing has been submitted.
func (c *Client) GetSpecbits(ctx context.Context, runbookNumber int) (*SpecbitSetResponse, error) {
	var out SpecbitSetResponse
	err := c.getJSON(ctx, specbitsPath(runbookNumber), nil, &out)
	if IsMissingRoute(err) {
		return c.getArtifacts(ctx, runbookNumber)
	}
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// encodeUnescaped encodes v without turning <, > and & into escapes, so text
// in a resent file reads as it was written.
func encodeUnescaped(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, errors.Wrap(err, "failed to encode the specbit set")
	}
	return buf.Bytes(), nil
}

func specbitsPath(runbookNumber int) string {
	return fmt.Sprintf("/api/v1/verify/%d/specbits", runbookNumber)
}
