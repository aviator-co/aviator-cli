package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"emperror.dev/errors"
	"github.com/aviator-co/aviator-cli/internal/api"
	"github.com/dustin/go-humanize"
)

const maxSpecbitImageBytes = 7 << 20

// specbitImageReadOnlyKeys are what GET adds to an image and PUT refuses.
var specbitImageReadOnlyKeys = []string{"content_type", "width", "height"}

type specbitImageFile struct {
	path        string
	contentType string
	size        int64
	sha256      string
}

// prepareSpecbitImages turns every image written as a file into one written
// by its sha256 and drops the keys GET adds to an image written by sha256,
// leaving everything else in body as it was. It returns the distinct files to
// upload, and body unchanged when there was nothing to rewrite. Paths are
// relative to baseDir.
func prepareSpecbitImages(body []byte, baseDir string) ([]byte, []*specbitImageFile, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil {
		return nil, nil, errors.Wrap(err, "failed to read the specbit set")
	}
	listKey := "specbits"
	if _, ok := fields[listKey]; !ok {
		listKey = "artifacts"
	}
	var list []json.RawMessage
	if json.Unmarshal(fields[listKey], &list) != nil {
		return body, nil, nil
	}
	var files []*specbitImageFile
	byDigest := map[string]bool{}
	changed := false
	for i, raw := range list {
		var specbit map[string]json.RawMessage
		if json.Unmarshal(raw, &specbit) != nil {
			continue
		}
		var image map[string]json.RawMessage
		if json.Unmarshal(specbit["image"], &image) != nil || image == nil {
			continue
		}
		if file, ok := image["file"]; ok {
			where := specbitName(i, specbit)
			for _, other := range []string{"sha256", "evidence_id"} {
				if _, ok := image[other]; ok {
					return nil, nil, errors.Errorf("%s: an image takes one of file, sha256, and evidence_id, not file and %s", where, other)
				}
			}
			f, err := loadSpecbitImageFile(where, file, baseDir)
			if err != nil {
				return nil, nil, err
			}
			if !byDigest[f.sha256] {
				byDigest[f.sha256] = true
				files = append(files, f)
			}
			delete(image, "file")
			image["sha256"] = json.RawMessage(`"` + f.sha256 + `"`)
		} else if _, ok := image["sha256"]; ok {
			n := len(image)
			for _, key := range specbitImageReadOnlyKeys {
				delete(image, key)
			}
			if len(image) == n {
				continue
			}
		} else {
			continue
		}
		var err error
		if specbit["image"], err = encodeRaw(image); err != nil {
			return nil, nil, err
		}
		if list[i], err = encodeRaw(specbit); err != nil {
			return nil, nil, err
		}
		changed = true
	}
	if !changed {
		return body, nil, nil
	}
	var err error
	if fields[listKey], err = encodeRaw(list); err != nil {
		return nil, nil, err
	}
	out, err := encodeRaw(fields)
	return out, files, err
}

func loadSpecbitImageFile(where string, raw json.RawMessage, baseDir string) (*specbitImageFile, error) {
	var name string
	if err := json.Unmarshal(raw, &name); err != nil || strings.TrimSpace(name) == "" {
		return nil, errors.Errorf("%s: an image's file must be a path", where)
	}
	contentType := contentTypes[strings.ToLower(filepath.Ext(name))]
	if !strings.HasPrefix(contentType, "image/") {
		return nil, errors.Errorf("%s: %s isn't a png, jpg, or webp image", where, name)
	}
	full := name
	if !filepath.IsAbs(full) {
		full = filepath.Join(baseDir, full)
	}
	info, err := os.Stat(full)
	if err != nil {
		return nil, errors.Wrapf(err, "%s: cannot read %s", where, name)
	}
	if info.Size() == 0 {
		return nil, errors.Errorf("%s: %s is empty", where, name)
	}
	if size := info.Size(); size > maxSpecbitImageBytes {
		return nil, errors.Errorf("%s: %s is %s, over the 7 MiB limit for an image",
			where, name, humanize.IBytes(uint64(size)))
	}
	digest, err := fileSHA256(full)
	if err != nil {
		return nil, errors.Wrapf(err, "%s: cannot read %s", where, name)
	}
	return &specbitImageFile{path: full, contentType: contentType, size: info.Size(), sha256: digest}, nil
}

// specbitName names the specbit at index i of the list by its position and,
// when it has one, its title.
func specbitName(i int, specbit map[string]json.RawMessage) string {
	var title string
	_ = json.Unmarshal(specbit["title"], &title)
	if title == "" {
		return fmt.Sprintf("specbit %d", i+1)
	}
	return fmt.Sprintf("specbit %d %q", i+1, title)
}

// encodeRaw encodes v without turning <, > and & into escapes, so text in the
// rewritten file reads as it was written.
func encodeRaw(v any) (json.RawMessage, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, errors.Wrap(err, "failed to encode the specbit set")
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// uploadSpecbitImages declares files and uploads the ones the server doesn't
// have yet, returning how many it uploaded and how many the server had.
func uploadSpecbitImages(
	ctx context.Context, client *api.Client, runbookNumber int, files []*specbitImageFile,
) (uploaded, existing int, err error) {
	declared := make([]api.SpecbitImageDeclaration, 0, len(files))
	for _, f := range files {
		declared = append(declared, api.SpecbitImageDeclaration{SHA256: f.sha256, ContentType: f.contentType, SizeBytes: f.size})
	}
	resp, err := client.DeclareSpecbitImages(ctx, runbookNumber, declared)
	if err != nil {
		return 0, 0, err
	}
	slots := map[string]api.SpecbitImageSlot{}
	for _, slot := range resp.Images {
		slots[slot.SHA256] = slot
	}
	for _, f := range files {
		slot, ok := slots[f.sha256]
		if !ok {
			return uploaded, existing, errors.Errorf("the server gave no upload for %s", f.path)
		}
		if slot.AlreadyUploaded {
			existing++
			continue
		}
		upload := api.UploadSlot{UploadURL: slot.UploadURL, ContentType: f.contentType, UploadHeaders: slot.UploadHeaders}
		if err := client.UploadEvidenceFile(ctx, upload, f.path); err != nil {
			return uploaded, existing, err
		}
		uploaded++
	}
	return uploaded, existing, nil
}
