package api

import (
	"encoding/json"
	"net/http"
	"regexp"

	"emperror.dev/errors"
)

var unknownKeyIssue = regexp.MustCompile("^Invalid value for `(specbits|artifacts)\\.[0-9]+\\.key`: Extra inputs are not permitted$")

// isUnknownSpecbitKey reports whether err is a backend older than specbit
// keys refusing a submission for its keys and nothing else.
func isUnknownSpecbitKey(err error) bool {
	var ae *Error
	if !errors.As(err, &ae) || ae.Status != http.StatusBadRequest || len(ae.Issues) == 0 {
		return false
	}
	for _, issue := range ae.Issues {
		if !unknownKeyIssue.MatchString(issue) {
			return false
		}
	}
	return true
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
