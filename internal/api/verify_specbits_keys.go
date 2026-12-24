package api

import (
	"encoding/json"
	"net/http"
	"regexp"

	"emperror.dev/errors"
)

var unknownFieldIssue = regexp.MustCompile("^Invalid value for `(?:specbits|artifacts)\\.[0-9]+\\.(key|image)`: Extra inputs are not permitted$")

// unknownSpecbitFields names the specbit fields, key or image, that err
// refuses when that is all a backend older than them refuses a submission
// for, and is nil otherwise.
func unknownSpecbitFields(err error) map[string]bool {
	var ae *Error
	if !errors.As(err, &ae) || ae.Status != http.StatusBadRequest || len(ae.Issues) == 0 {
		return nil
	}
	fields := map[string]bool{}
	for _, issue := range ae.Issues {
		m := unknownFieldIssue.FindStringSubmatch(issue)
		if m == nil {
			return nil
		}
		fields[m[1]] = true
	}
	return fields
}

// dropSpecbitKeys removes key from every specbit in body, a submission the
// backend has already parsed.
func dropSpecbitKeys(body []byte) ([]byte, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil {
		return nil, errors.Wrap(err, "failed to read the specbit set")
	}
	for _, name := range []string{"specbits", "artifacts"} {
		raw, ok := fields[name]
		if !ok {
			continue
		}
		var list []map[string]json.RawMessage
		if err := json.Unmarshal(raw, &list); err != nil {
			return nil, errors.Wrap(err, "failed to read the specbits")
		}
		for _, specbit := range list {
			delete(specbit, "key")
		}
		stripped, err := encodeUnescaped(list)
		if err != nil {
			return nil, err
		}
		fields[name] = stripped
	}
	return encodeUnescaped(fields)
}
