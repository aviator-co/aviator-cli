package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"emperror.dev/errors"
)

// artifactSetResponse is what backends older than /specbits answer at
// /artifacts: artifact_set, with the list under artifacts.
type artifactSetResponse struct {
	ArtifactSet *struct {
		SpecbitSet
		Artifacts []Specbit `json:"artifacts"`
	} `json:"artifact_set"`
}

func (r *artifactSetResponse) specbits() *SpecbitSetResponse {
	if r.ArtifactSet == nil {
		return &SpecbitSetResponse{}
	}
	set := r.ArtifactSet.SpecbitSet
	set.Specbits = r.ArtifactSet.Artifacts
	return &SpecbitSetResponse{SpecbitSet: &set}
}

func (c *Client) submitArtifacts(ctx context.Context, runbookNumber int, body []byte) (*SpecbitSetResponse, error) {
	body, err := specbitsKeyToArtifacts(body)
	if err != nil {
		return nil, err
	}
	var out artifactSetResponse
	if err := c.doPayload(ctx, http.MethodPut, artifactsPath(runbookNumber), body, &out); err != nil {
		return nil, err
	}
	return out.specbits(), nil
}

func (c *Client) getArtifacts(ctx context.Context, runbookNumber int) (*SpecbitSetResponse, error) {
	var out artifactSetResponse
	if err := c.getJSON(ctx, artifactsPath(runbookNumber), nil, &out); err != nil {
		return nil, err
	}
	return out.specbits(), nil
}

// specbitsKeyToArtifacts renames a top-level specbits key in body to
// artifacts. A body without one, or that isn't a JSON object, goes out as
// written for the server to judge.
func specbitsKeyToArtifacts(body []byte) ([]byte, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil {
		return body, nil
	}
	list, ok := fields["specbits"]
	if !ok {
		return body, nil
	}
	delete(fields, "specbits")
	fields["artifacts"] = list
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(fields); err != nil {
		return nil, errors.Wrap(err, "failed to encode the specbit set")
	}
	return buf.Bytes(), nil
}

func artifactsPath(runbookNumber int) string {
	return fmt.Sprintf("/api/v1/verify/%d/artifacts", runbookNumber)
}
