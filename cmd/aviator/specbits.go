package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"emperror.dev/errors"
	"github.com/aviator-co/aviator-cli/internal/api"
	"github.com/aviator-co/aviator-cli/internal/utils/colors"
	"github.com/dustin/go-humanize/english"
	"github.com/spf13/cobra"
)

// specbitsFlags holds the flags every specbits subcommand shares.
var specbitsFlags struct {
	JSON bool
}

var specbitsCmd = &cobra.Command{
	Use:     "specbits",
	Aliases: []string{"specbit", "artifacts", "artifact"},
	Short:   "Read and submit the specbits that describe how a session's change is built",
	Long: "Specbits are the short tables, notes, and diagrams a session's review\n" +
		"page shows in its Overview, so a reviewer can see how the change is\n" +
		"built before reading the diff. Each one has a Mermaid diagram, a\n" +
		"markdown body, or both, plus the files it's about.\n" +
		"\n" +
		"list and show read the current set, and show takes the id list prints.\n" +
		"submit replaces the whole set from a JSON file. To change one specbit,\n" +
		"read the set with list --json, edit it, put in your own author and the\n" +
		"current head_sha (or drop it), and submit every specbit again (see\n" +
		"submit --help). guidance prints what the repository asks specbits to\n" +
		"cover for the files the current branch changes.",
}

var specbitsListCmd = &cobra.Command{
	Use:   "list <id>",
	Short: "List a session's current specbits",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		runbookNumber, set, err := fetchSpecbits(cmd, args[0])
		if err != nil {
			return err
		}
		if specbitsFlags.JSON {
			return printJSON(newSpecbitSetResponseJSON(runbookNumber, set))
		}
		if set == nil {
			fmt.Println(noSpecbitsMessage(runbookNumber))
			return nil
		}
		fmt.Print(formatSpecbitSet(runbookNumber, set))
		return nil
	},
}

var specbitsShowCmd = &cobra.Command{
	Use:   "show <id> <specbit-id>",
	Short: "Show one specbit in full, with its raw Mermaid source",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		runbookNumber, set, err := fetchSpecbits(cmd, args[0])
		if err != nil {
			return err
		}
		if set == nil {
			return errors.New(noSpecbitsMessage(runbookNumber))
		}
		a, err := findSpecbit(runbookNumber, set, args[1])
		if err != nil {
			return err
		}
		if specbitsFlags.JSON {
			return printJSON(newSpecbitShowJSON(runbookNumber, set, a))
		}
		fmt.Print(formatSpecbitDetail(set, a))
		return nil
	},
}

func fetchSpecbits(cmd *cobra.Command, arg string) (int, *api.ArtifactSet, error) {
	runbookNumber, err := parseRunbookID(arg)
	if err != nil {
		return 0, nil, err
	}
	client, err := api.NewClient()
	if err != nil {
		return 0, nil, err
	}
	resp, err := client.GetArtifacts(cmd.Context(), runbookNumber)
	if err != nil {
		return 0, nil, specbitsError(err)
	}
	return runbookNumber, resp.ArtifactSet, nil
}

func noSpecbitsMessage(runbookNumber int) string {
	return fmt.Sprintf("No specbits on %s yet. aviator specbits submit adds them.", formatRunbookID(runbookNumber))
}

// findSpecbit looks up the specbit whose id arg is, as a bare number or
// the #<number> form list prints, and lists the ones there are when it isn't
// one of them.
func findSpecbit(runbookNumber int, set *api.ArtifactSet, arg string) (*api.Artifact, error) {
	id, err := parseID("specbit", arg)
	if err == nil {
		for i := range set.Artifacts {
			if set.Artifacts[i].ID == id {
				return &set.Artifacts[i], nil
			}
		}
	}
	var b strings.Builder
	if err != nil {
		b.WriteString(err.Error())
	} else {
		fmt.Fprintf(&b, "no specbit #%d", id)
	}
	fmt.Fprintf(&b, ". The specbits on %s are:", formatRunbookID(runbookNumber))
	for i := range set.Artifacts {
		fmt.Fprintf(&b, "\n  #%d  %s", set.Artifacts[i].ID, set.Artifacts[i].Title)
	}
	return nil, errors.New(b.String())
}

var specbitsSubmitFlags struct {
	File string
}

var specbitsSubmitCmd = &cobra.Command{
	Use:   "submit <id>",
	Short: "Replace a session's specbits with the set in a JSON file",
	Long: "Replace a session's specbits with the set in a JSON file (- reads\n" +
		"stdin). The server checks the file:\n" +
		"\n" +
		"  {\"summary\": \"Signed webhooks are checked before they reach the queue\",\n" +
		"   \"head_sha\": \"abc1234\",\n" +
		"   \"author\": {\"role\": \"coding_agent\", \"model\": \"claude-fable-5-1\",\n" +
		"              \"harness\": \"claude-code\", \"skills\": [\"go-backend\"]},\n" +
		"   \"specbits\": [\n" +
		"     {\"category\": \"Services\", \"title\": \"Webhook signature gate\",\n" +
		"      \"diagram\": \"flowchart LR\\n  hook[Webhook] --> gate[Verify signature]:::new\\n  gate --> queue[Queue]:::changed\",\n" +
		"      \"body\": \"Requests with a bad signature get a 401 and never reach the queue.\",\n" +
		"      \"references\": [{\"type\": \"file\", \"target\": \"src/webhooks/gate.py:40-48\"}],\n" +
		"      \"pr_numbers\": [123]}\n" +
		"   ]}\n" +
		"\n" +
		"summary (optional, at most 500 characters) is a short primer for the\n" +
		"reviewer on what the specbits cover; a blank one counts as none.\n" +
		"head_sha (optional, at most 64 characters, not blank) pins file\n" +
		"reference links to the commit the specbits were written against;\n" +
		"without it they link at the commit of the run being viewed, or the\n" +
		"latest run. author (required) needs a role\n" +
		"(person, coding_agent, review_agent); add model, harness, and skills\n" +
		"when you know them, as for aviator decisions apply. specbits holds 1 to\n" +
		"30 specbits; files that use the older key artifacts still work, but a\n" +
		"file can't have both. Fields not shown here are rejected, including the\n" +
		"id the server gives each specbit.\n" +
		"\n" +
		"Each specbit needs a category (at most 100 characters), a title (at\n" +
		"most 200), and at least one of diagram and body. category, title, and\n" +
		"summary are trimmed, and a blank diagram or body counts as none. Errors\n" +
		"name an entry by its position in the list and its title. An older\n" +
		"server may call an entry an artifact and the list artifacts, and a\n" +
		"missing list shows up as a missing artifacts field.\n" +
		"\n" +
		"  diagram     Mermaid source, up to 20000 characters. Nodes with the\n" +
		"              classes :::new, :::changed, and :::removed are\n" +
		"              highlighted on the review page.\n" +
		"  body        markdown, up to 20000 characters.\n" +
		"  references  optional, up to 50 files the specbit is about, each\n" +
		"              {\"type\": \"file\", \"target\": ...} where target is path,\n" +
		"              path:40, or path:40-48: at most 500 characters, no\n" +
		"              control characters, line numbers up to 7 digits.\n" +
		"  pr_numbers  optional, up to 50 pull request numbers the specbit\n" +
		"              covers.\n" +
		"\n" +
		"category is free text. Suggested ones are Services, Data model, API,\n" +
		"Frontend, User-facing copy, and Infrastructure. aviator specbits\n" +
		"guidance prints the categories and content the repository asks for.\n" +
		"\n" +
		"A submit replaces the whole set, so send every specbit every time, not\n" +
		"just the ones that changed. Earlier sets stay attached to the\n" +
		"verification runs that started with them. To change one specbit, take\n" +
		"the specbit_set from aviator specbits list <id> --json, drop its id\n" +
		"and created_at and every specbit's id, edit it, and submit the result.\n" +
		"Replace its author with your own and its head_sha with the commit you\n" +
		"wrote against, or drop head_sha so links follow the run's commit.\n" +
		"Every submit gives each specbit a new id. Needs a user access token\n" +
		"(aviator login or a personal token).",
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		runbookNumber, err := parseRunbookID(args[0])
		if err != nil {
			return err
		}
		body, err := readPayloadFile(specbitsSubmitFlags.File)
		if err != nil {
			return err
		}
		body, err = specbitsToWire(body)
		if err != nil {
			return err
		}
		client, err := api.NewClient()
		if err != nil {
			return err
		}
		resp, err := client.SubmitArtifacts(cmd.Context(), runbookNumber, body)
		if err != nil {
			return specbitsError(err)
		}
		if specbitsFlags.JSON {
			return printJSON(newSpecbitSetResponseJSON(runbookNumber, resp.ArtifactSet))
		}
		count := 0
		if resp.ArtifactSet != nil {
			count = len(resp.ArtifactSet.Artifacts)
		}
		fmt.Printf("%s %s: %s submitted\n", colors.Success("✓"),
			formatRunbookID(runbookNumber), english.Plural(count, "specbit", ""))
		return nil
	},
}

// specbitsToWire renames a top-level specbits key in body to artifacts, the
// name the server's API still uses. A body without one goes out as written.
// Values keep their content but are re-encoded compactly, and top-level key
// order can change; neither matters to the server.
func specbitsToWire(body []byte) ([]byte, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil {
		var syntax *json.SyntaxError
		var typeErr *json.UnmarshalTypeError
		switch {
		case errors.As(err, &syntax):
			return nil, errors.Errorf("the file isn't valid JSON: %v (at byte %d)", err, syntax.Offset)
		case errors.As(err, &typeErr):
			return nil, errors.New("the file isn't a JSON object")
		}
		return nil, errors.Wrap(err, "the file isn't valid JSON")
	}
	if fields == nil {
		return nil, errors.New("the file isn't a JSON object")
	}
	list, ok := fields["specbits"]
	if !ok {
		return body, nil
	}
	if _, ok := fields["artifacts"]; ok {
		return nil, errors.New("the file has both specbits and artifacts; put every specbit under specbits")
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

// specbitsError rewrites the bare 404 or 405 a backend without the specbits
// routes answers into one message saying so. A JSON not-found is a real
// unknown session and passes through unchanged.
func specbitsError(err error) error {
	var ae *api.Error
	if errors.As(err, &ae) && ae.Code == "" &&
		(ae.Status == http.StatusNotFound || ae.Status == http.StatusMethodNotAllowed) {
		return errors.Errorf("this Aviator backend doesn't support specbits yet; %s %s returned %d",
			ae.Method, ae.Path, ae.Status)
	}
	return err
}

func init() {
	specbitsCmd.PersistentFlags().BoolVar(&specbitsFlags.JSON, "json", false,
		"print the result as a single JSON object instead of the human summary")

	specbitsSubmitCmd.Flags().StringVar(&specbitsSubmitFlags.File, "file", "", "the JSON specbit set file, or - for stdin")
	_ = specbitsSubmitCmd.MarkFlagRequired("file")

	specbitsCmd.AddCommand(
		specbitsListCmd,
		specbitsShowCmd,
		specbitsSubmitCmd,
		specbitsGuidanceCmd,
	)
	rootCmd.AddCommand(specbitsCmd)
}
