package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"emperror.dev/errors"
	"github.com/aviator-co/aviator-cli/internal/api"
	"github.com/aviator-co/aviator-cli/internal/utils/colors"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// parseRunbookID resolves a runbook/verify session ID as displayed to users
// ("r/123"), a bare number ("123"), or a session URL (".../r/123").
func parseRunbookID(arg string) (int, error) {
	s := strings.TrimSpace(arg)
	if strings.Contains(s, "://") {
		if i := strings.LastIndex(s, "/r/"); i >= 0 {
			s = strings.TrimSuffix(s[i+len("/r/"):], "/")
		}
	}
	s = strings.TrimPrefix(s, "r/")
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 {
		return 0, errors.Errorf("invalid session ID %q, expected r/<number>", arg)
	}
	return n, nil
}

// formatRunbookID renders a runbook number in the user-facing r/<number> form.
func formatRunbookID(runbookNumber int) string {
	return fmt.Sprintf("r/%d", runbookNumber)
}

// parseRepo splits an "owner/repo" string into a Repository.
func parseRepo(s string) (api.Repository, error) {
	parts := strings.SplitN(strings.TrimSpace(s), "/", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return api.Repository{}, errors.Errorf("invalid repo %q, expected owner/repo", s)
	}
	return api.Repository{Org: parts[0], Name: parts[1]}, nil
}

// parseRepos parses each owner/repo entry.
func parseRepos(entries []string) ([]api.Repository, error) {
	repos := make([]api.Repository, 0, len(entries))
	for _, entry := range entries {
		repo, err := parseRepo(entry)
		if err != nil {
			return nil, err
		}
		repos = append(repos, repo)
	}
	return repos, nil
}

// readSpecFile loads a spec file from disk, keeping its base name.
func readSpecFile(path string) (*api.SpecFile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to read spec file %s", path)
	}
	return &api.SpecFile{Filename: filepath.Base(path), Content: string(data)}, nil
}

// registerCriteriaFlags registers the --criteria/--criteria-file pair on cmd
// and marks them mutually exclusive, so every command takes them identically.
func registerCriteriaFlags(cmd *cobra.Command, criteria *[]string, criteriaFile *string) {
	f := cmd.Flags()
	f.StringArrayVar(criteria, "criteria", nil, "acceptance criterion (repeatable)")
	f.StringVar(criteriaFile, "criteria-file", "", "file with one acceptance criterion per line")
	cmd.MarkFlagsMutuallyExclusive("criteria", "criteria-file")
}

// registerBodyFlags registers a --body/--body-file pair on fs, the inline-or-
// file shape registerCriteriaFlags uses for criteria. Callers mark the pair
// mutually exclusive on their command, since that lives on cobra, not pflag.
func registerBodyFlags(fs *pflag.FlagSet, body, bodyFile *string, help string) {
	fs.StringVar(body, "body", "", help)
	fs.StringVar(bodyFile, "body-file", "", "read the body from a file instead")
}

// collectBody returns the body from --body or --body-file, trimming
// surrounding whitespace.
func collectBody(inline, file string) (string, error) {
	if file == "" {
		return strings.TrimSpace(inline), nil
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return "", errors.Wrapf(err, "failed to read %s", file)
	}
	return strings.TrimSpace(string(data)), nil
}

// collectCriteria returns the criteria from exactly one source — the inline
// --criteria values, or a --criteria-file (one per line, blank lines and #
// comments ignored) — trimming each entry. registerCriteriaFlags guarantees
// the sources are mutually exclusive.
func collectCriteria(inline []string, file string) ([]string, error) {
	var out []string
	for _, c := range inline {
		if c = strings.TrimSpace(c); c != "" {
			out = append(out, c)
		}
	}
	if file != "" {
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, errors.Wrapf(err, "failed to read criteria file %s", file)
		}
		for _, line := range strings.Split(string(data), "\n") {
			if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
				out = append(out, line)
			}
		}
	}
	return out, nil
}

// sessionRef identifies a session in every --json object that has its URL.
type sessionRef struct {
	ID  string `json:"id"`
	URL string `json:"url"`
}

func newSessionRef(runbookNumber int, url string) sessionRef {
	return sessionRef{ID: formatRunbookID(runbookNumber), URL: url}
}

// formatVersion renders an optional criteria version as a " (version N)" suffix.
func formatVersion(version *int) string {
	if version == nil {
		return ""
	}
	return fmt.Sprintf(" (version %d)", *version)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// previewNotAppliedWarning explains a --preview the server didn't save, or ""
// when it did. Backends that predate preview selection ignore the field and
// leave preview_config_name out of the response.
func previewNotAppliedWarning(sent string, got *string) string {
	switch {
	case sent == "":
		return ""
	case got == nil:
		return fmt.Sprintf("the server didn't confirm preview config %q; it may not support choosing one, "+
			"so runs keep using the repo default", sent)
	case *got != sent:
		return fmt.Sprintf("asked for preview config %q, but the session uses %q", sent, *got)
	}
	return ""
}

// warnPreviewNotApplied prints previewNotAppliedWarning to stderr, so --json
// output on stdout stays a clean object.
func warnPreviewNotApplied(sent string, got *string) {
	if msg := previewNotAppliedWarning(sent, got); msg != "" {
		fmt.Fprintf(os.Stderr, "%s %s\n", colors.Warning("warning:"), msg)
	}
}

// keepWarmNotAppliedWarning explains a --keep-warm the server didn't save, or
// "" when it did. Backends that predate it ignore the field and leave
// keep_preview_warm out of the response.
func keepWarmNotAppliedWarning(sent, got *bool) string {
	switch {
	case sent == nil:
		return ""
	case got == nil:
		return keepWarmUnsupported(*sent)
	case *got != *sent:
		return fmt.Sprintf("asked for keep preview warm %s, but the session has it %s",
			onOff(*sent), onOff(*got))
	}
	return ""
}

func keepWarmUnsupported(sent bool) string {
	return fmt.Sprintf("this Aviator backend doesn't support keeping previews warm yet, "+
		"so --keep-warm=%t wasn't applied", sent)
}

func warnKeepWarmNotApplied(sent, got *bool) {
	if msg := keepWarmNotAppliedWarning(sent, got); msg != "" {
		fmt.Fprintf(os.Stderr, "%s %s\n", colors.Warning("warning:"), msg)
	}
}

func keepWarmFlag(cmd *cobra.Command, value bool) *bool {
	if !cmd.Flags().Changed("keep-warm") {
		return nil
	}
	return &value
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

const keepWarmHelp = "--keep-warm keeps the session's sandbox preview warm: each new commit on\n" +
	"the review boots the preview and pauses it once it's set up, so opening\n" +
	"the preview later is fast. It's off by default, applies only to sandbox\n" +
	"previews (previews your CI deploys aren't affected), and is changed with\n" +
	"aviator edit --keep-warm[=false].\n"

const scenarioSourceExternal = "external"

// readPayloadFile reads a request body file, or stdin for -, unparsed, for
// commands that send their file to the server as is.
func readPayloadFile(path string) ([]byte, error) {
	var data []byte
	var err error
	if path == "-" {
		data, err = io.ReadAll(os.Stdin)
	} else {
		data, err = os.ReadFile(path)
	}
	if err != nil {
		return nil, errors.Wrapf(err, "failed to read %s", path)
	}
	return data, nil
}

// parseID accepts a bare number or the #<number> form the CLI prints for a
// decision, invariant, or specbit, and names noun when arg is neither.
func parseID(noun, arg string) (int, error) {
	n, err := strconv.Atoi(strings.TrimPrefix(strings.TrimSpace(arg), "#"))
	if err != nil || n <= 0 {
		return 0, errors.Errorf("invalid %s ID %q, expected a positive number", noun, arg)
	}
	return n, nil
}

// unsupportedError rewrites the bare 404 or 405 (no JSON error code) a
// backend without feature's routes answers into one message saying so; any
// other error passes through unchanged.
func unsupportedError(err error, feature string) error {
	var ae *api.Error
	if api.IsMissingRoute(err) && errors.As(err, &ae) {
		return errors.Errorf("this Aviator backend doesn't support %s yet; %s %s returned %d",
			feature, ae.Method, ae.Path, ae.Status)
	}
	return err
}
