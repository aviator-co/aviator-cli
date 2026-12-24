package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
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
	Aliases: []string{"specbit"},
	Short:   "Read and submit the specbits that describe how a session's change is built",
	Long: "Specbits are the short tables, notes, and diagrams a session's review\n" +
		"page shows in its Overview, so a reviewer can see how the change is\n" +
		"built before reading the diff. Each one has a Mermaid diagram or an\n" +
		"image, a markdown body, or one of the two with a body, plus the files\n" +
		"it's about.\n" +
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

func fetchSpecbits(cmd *cobra.Command, arg string) (int, *api.SpecbitSet, error) {
	runbookNumber, err := parseRunbookID(arg)
	if err != nil {
		return 0, nil, err
	}
	client, err := api.NewClient()
	if err != nil {
		return 0, nil, err
	}
	resp, err := client.GetSpecbits(cmd.Context(), runbookNumber)
	if err != nil {
		return 0, nil, specbitsError(err)
	}
	return runbookNumber, resp.SpecbitSet, nil
}

func noSpecbitsMessage(runbookNumber int) string {
	return fmt.Sprintf("No specbits on %s yet. aviator specbits submit adds them.", formatRunbookID(runbookNumber))
}

// findSpecbit looks up the specbit whose id arg is, as a bare number or
// the #<number> form list prints, and lists the ones there are when it isn't
// one of them.
func findSpecbit(runbookNumber int, set *api.SpecbitSet, arg string) (*api.Specbit, error) {
	id, err := parseID("specbit", arg)
	if err == nil {
		for i := range set.Specbits {
			if set.Specbits[i].ID == id {
				return &set.Specbits[i], nil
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
	for i := range set.Specbits {
		fmt.Fprintf(&b, "\n  #%d  %s", set.Specbits[i].ID, set.Specbits[i].Title)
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
		"     {\"key\": \"signature-gate\",\n" +
		"      \"category\": \"Behavior\", \"title\": \"Webhook signature gate\",\n" +
		"      \"diagram\": \"flowchart LR\\n  hook[Webhook] --> gate[Verify signature]:::new\\n  gate --> queue[Queue]:::changed\",\n" +
		"      \"body\": \"Requests with a bad signature get a 401 and never reach the queue.\",\n" +
		"      \"image\": {\"file\": \"shots/401.png\", \"alt\": \"The 401 a bad signature gets\"},\n" +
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
		"most 200), and at least one of diagram, body, and image. category,\n" +
		"title, and summary are trimmed, and a blank diagram or body counts as\n" +
		"none. Errors name an entry by its position in the list and its title,\n" +
		"and call the list specbits. An older server may still call an entry\n" +
		"an artifact and the list artifacts.\n" +
		"\n" +
		"  key         optional, up to 100 characters, unique in the file: your\n" +
		"              own name for the specbit. Keep it the same on every\n" +
		"              submit and the specbit's comments follow it, even when\n" +
		"              its title changes. Without one, a specbit is recognized\n" +
		"              by its category and title. An older server takes no keys,\n" +
		"              so the set is submitted without them, with a note.\n" +
		"  diagram     Mermaid source, up to 20000 characters. Nodes with the\n" +
		"              classes :::new, :::changed, and :::removed are\n" +
		"              highlighted on the review page.\n" +
		"  body        markdown, up to 20000 characters.\n" +
		"  image       optional, one picture: {\"file\": path} uploads a png, jpg,\n" +
		"              or webp file (a path relative to this file, or to the\n" +
		"              working directory with -), {\"sha256\": ...} names one\n" +
		"              uploaded before, and {\"evidence_id\": ...} names a\n" +
		"              screenshot aviator scenarios lists. Give exactly one,\n" +
		"              plus alt, optional text up to 500 characters saying\n" +
		"              what it shows. A file can be at most 7 MiB and 8000\n" +
		"              pixels a side; one the server already has isn't sent\n" +
		"              again. A server older than images refuses the set.\n" +
		"  references  optional, up to 50 files the specbit is about, each\n" +
		"              {\"type\": \"file\", \"target\": ...} where target is path,\n" +
		"              path:40, or path:40-48: at most 500 characters, no\n" +
		"              control characters, line numbers up to 7 digits.\n" +
		"  pr_numbers  optional, up to 50 pull request numbers the specbit\n" +
		"              covers.\n" +
		"\n" +
		"category is free text, and the review page gives each one its own tab.\n" +
		"Suggested ones are Behavior, Data model, Flow, User copy,\n" +
		"Config changes, Security considerations, and Infrastructure; any\n" +
		"other name works too. aviator specbits guidance prints the categories\n" +
		"and content the repository asks for.\n" +
		"\n" +
		"A submit replaces the whole set, so send every specbit every time, not\n" +
		"just the ones that changed. Earlier sets stay attached to the\n" +
		"verification runs that started with them. To change one specbit, take\n" +
		"the specbit_set from aviator specbits list <id> --json, drop its id\n" +
		"and created_at and every specbit's id, keep every key, edit it, and\n" +
		"submit the result. An image's content_type, width, and height are\n" +
		"dropped on submit, so an image list prints goes back as it was.\n" +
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
		body, err = checkSpecbitsFile(body)
		if err != nil {
			return err
		}
		baseDir := "."
		if specbitsSubmitFlags.File != "-" {
			baseDir = filepath.Dir(specbitsSubmitFlags.File)
		}
		body, images, err := prepareSpecbitImages(body, baseDir)
		if err != nil {
			return err
		}
		client, err := api.NewClient()
		if err != nil {
			return err
		}
		var uploaded, existing int
		if len(images) > 0 {
			uploaded, existing, err = uploadSpecbitImages(cmd.Context(), client, runbookNumber, images)
			if err != nil {
				return specbitsError(err)
			}
		}
		resp, err := client.SubmitSpecbits(cmd.Context(), runbookNumber, body)
		if err != nil {
			return specbitsError(err)
		}
		if resp.KeysDropped {
			fmt.Fprintf(cmd.ErrOrStderr(), "%s\n", colors.Faint(keysDroppedNote))
		}
		if specbitsFlags.JSON {
			return printJSON(specbitSubmitJSON{
				specbitSetResponseJSON: newSpecbitSetResponseJSON(runbookNumber, resp.SpecbitSet),
				Images:                 specbitImageCountsJSON{Uploaded: uploaded, AlreadyUploaded: existing},
			})
		}
		count := 0
		if resp.SpecbitSet != nil {
			count = len(resp.SpecbitSet.Specbits)
		}
		fmt.Printf("%s %s: %s submitted\n", colors.Success("✓"),
			formatRunbookID(runbookNumber), english.Plural(count, "specbit", ""))
		if len(images) > 0 {
			fmt.Printf("  %s uploaded, %d already uploaded\n", english.Plural(uploaded, "image", ""), existing)
		}
		return nil
	},
}

const keysDroppedNote = "This server doesn't support specbit keys yet, so the set was submitted without them. " +
	"Comments on the earlier specbits won't follow them to this set."

// checkSpecbitsFile returns the file to send, as written apart from a leading
// UTF-8 BOM, once it is a JSON object that doesn't hold both specbits and the
// older artifacts key.
func checkSpecbitsFile(body []byte) ([]byte, error) {
	body = bytes.TrimPrefix(body, []byte("\xef\xbb\xbf"))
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
	_, hasSpecbits := fields["specbits"]
	_, hasArtifacts := fields["artifacts"]
	if hasSpecbits && hasArtifacts {
		return nil, errors.New("the file has both specbits and artifacts; put every specbit under specbits")
	}
	return body, nil
}

// specbitsError rewrites the bare 404 or 405 a backend without the specbits
// routes answers into one message saying so. A JSON not-found is a real
// unknown session and passes through unchanged.
func specbitsError(err error) error {
	return unsupportedError(err, "specbits")
}

// resolveArtifactsCommand turns the old command names aviator artifacts and
// aviator artifact into specbits before cobra sees them, so they run the same
// code without showing up in help or completions, and notes the new name on
// stderr. The name is also resolved after help and, without the note, as a
// finished word after the shell completion commands. Root has only boolean
// flags, so the first argument without a leading dash is the command.
func resolveArtifactsCommand(args []string, stderr io.Writer) []string {
	i := nextCommandArg(args, 0)
	note := true
	if i >= 0 {
		switch args[i] {
		case "help":
			i = nextCommandArg(args, i+1)
		case cobra.ShellCompRequestCmd, cobra.ShellCompNoDescRequestCmd:
			i = nextCommandArg(args, i+1)
			note = false
			if i == len(args)-1 {
				return args
			}
		}
	}
	if i < 0 || (args[i] != "artifacts" && args[i] != "artifact") {
		return args
	}
	if note {
		fmt.Fprintf(stderr, "%s\n", colors.Faint("aviator "+args[i]+" is now aviator specbits"))
	}
	resolved := append([]string{}, args...)
	resolved[i] = "specbits"
	return resolved
}

func nextCommandArg(args []string, from int) int {
	for i := from; i < len(args); i++ {
		if !strings.HasPrefix(args[i], "-") {
			return i
		}
	}
	return -1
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
