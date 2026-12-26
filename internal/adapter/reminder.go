package adapter

import (
	"encoding/json"
	"io"
	"regexp"
)

const shellToolName = "Bash"

// prCommands matches PR-opening shell commands, one pattern per tool so each
// stays readable and a new tool is one line rather than another alternation.
//
// Matching is deliberately loose. A false positive costs one reminder the agent
// ignores; a missed PR is the failure the hook exists to prevent. Pushes stay
// out: they precede a PR without opening one, so they belong to the criteria
// reminder below rather than to the one about the PR body.
//
// The word boundaries carry the weight: they are what keeps `av prune` and
// `gt ssh` out, which plain substring search would let through.
var prCommands = []*regexp.Regexp{
	// gh tolerates global flags (gh --repo x pr create), but must not reach
	// across a separator into an unrelated command.
	regexp.MustCompile(`\bgh\b[^;&|]*\bpr\s+create\b`),
	regexp.MustCompile(`\bav\s+pr\b`),
	// Graphite's submit family: stacks aren't av-specific.
	regexp.MustCompile(`\bgt\s+(submit|ss)\b`),
	regexp.MustCompile(`\bgt\s+(stack|branch|downstack|upstack)\s+submit\b`),
}

// mcpPRTool matches the GitHub MCP server's PR call, whatever the server is named.
var mcpPRTool = regexp.MustCompile(`^mcp__.*__create_pull_request$`)

// commitOrPushCommands matches commits and pushes, after which criteria
// written earlier may no longer match the code.
var commitOrPushCommands = []*regexp.Regexp{
	regexp.MustCompile(`\bgit\b[^;&|]*\bcommit\b`),
	regexp.MustCompile(`\bgit\b[^;&|]*\bpush\b`),
	regexp.MustCompile(`\bav\s+(commit|sync)\b`),
	regexp.MustCompile(`\bgt\s+(create|modify|absorb|cc|ca|bc|ab|c|m)\b`),
	regexp.MustCompile(`\bgt\s+(commit|branch)\s+(create|amend)\b`),
}

// reviewCommands matches pulling up a PR, which is where a review starts.
var reviewCommands = []*regexp.Regexp{
	regexp.MustCompile(`\bgh\b[^;&|]*\bpr\s+(checkout|co|diff|review)\b`),
	regexp.MustCompile(`\bav\s+adopt\b[^;&|]*--remote\b`),
	regexp.MustCompile(`\bgt\s+get\b`),
}

// notFoundText excepts a repo with our hooks, where a missing repository means
// the wrong workspace or a lost connection rather than no Verify.
const notFoundText = "If that says the repository isn't found, skip Verify and ignore this, " +
	"unless you were told this repository uses Aviator Verify: then tell the user. "

// commitOrPushText follows every commit and push, so it stays short and has
// the agent look the session up instead of guessing at one.
const commitOrPushText = "Verify: does this branch have a session? Check with " +
	"`aviator sessions --repo <owner/repo> --branch <branch>`. " + notFoundText +
	"If it has one, update its criteria to match the code. If not, run /verify-submit before any command that opens " +
	"a PR. If that skill isn't installed, run `aviator skill verify-submit` and follow it."

// reminderText is delivered beside the tool result, once the PR command has
// already run, so it asks for a repair rather than for the submission.
const reminderText = "Verify: if this branch has no session, this PR is out of order. Tell the " +
	"user rather than repairing it silently. A PR links to its session by a " +
	"`Review: <url>` line at the top of the body, not by pushing the branch. Find the " +
	"session with " +
	"`aviator sessions --repo <owner/repo> --branch <branch>`, or run /verify-submit if the " +
	"branch doesn't have one yet. " + notFoundText + "If that skill isn't installed, run " +
	"`aviator skill verify-submit` and follow it."

// reviewText also follows these commands on the agent's own PRs, so it opens
// with the condition.
const reviewText = "Aviator: if you're reviewing someone else's PR, read its Verify review with " +
	"/aviator:verify-review before judging the code. If that skill isn't installed, run " +
	"`aviator skill verify-review` and follow it."

// recordText has the agent keep decisions as they're made, while the reasons
// are still in front of it.
const recordText = "Decisions: whichever repository you're in, record each decision about the work " +
	"when it's made, not at the end. A decision is something a reviewer could ask \"why?\" about: a " +
	"choice between approaches, a default you picked for the user, an accepted risk, a bug found and " +
	"fixed, work left for later, or a question the user answered. Skip routine steps and what the diff " +
	"already says. Record it with `aviator decisions draft add \"<title>\" --type " +
	"choice|possible_bug|risk|question --by person|agent --model <your model id> --summary \"...\" " +
	"--outcome decided|intended|accepted_risk|fixed|follow_up|withdrawn --resolution \"<why>\"`, " +
	"leaving out the outcome and resolution while it's still open. --by is whoever made the call, so " +
	"the user's answers are `--by person`. Run it in the worktree and on the branch the work is for. " +
	"If that branch doesn't exist yet, move the drafts to it later with `aviator decisions draft move`. " +
	"`aviator decisions draft list` shows what's recorded: settle or edit those rather than repeating " +
	"them. Before opening a PR, run `aviator decisions draft check` and follow it. Drafts stay on this " +
	"machine. Post them only when the user says which, with `aviator decisions draft submit`."

// recordAfterCommitText is separate from the Verify question above it, which
// tells the agent to ignore that reminder in a repository without Verify.
const recordAfterCommitText = " Separately, in any repository: if this work rests on a decision " +
	"that isn't recorded yet, record it now with `aviator decisions draft add`."

// signInText is appended when the machine has no Aviator credentials, since an
// agent that reaches /verify-submit without them only finds out when the
// submission fails.
const signInText = "No Aviator credentials were found, so this session can't submit " +
	"anything to Aviator. Tell the user to sign in with `aviator login`."

// missingCLIText is delivered by the hook itself when aviator is not on PATH.
// Unlike the texts the CLI emits, it is frozen into every hook file already
// installed, so it stays clear of anything we might rename: the CLI and its
// install are safe, a skill name is not.
const missingCLIText = "Aviator Verify's hooks are set up here, but the aviator CLI isn't " +
	"installed, so this session can't submit anything to it. Tell the user to install it as " +
	setupDocs + " describes, then sign in with `aviator login`."

const setupDocs = "https://docs.aviator.co/verify/setting-up-your-machine"

// failedCLIText covers a Cursor session-start callback that failed, most often
// because the CLI predates Cursor support. Cursor drops a failed hook's output,
// so without it the session would say nothing.
const failedCLIText = "Aviator Verify's hooks are set up here, but the aviator CLI couldn't run " +
	"its Cursor hook, so this session didn't get the Verify instructions. Tell the user to " +
	"update it with `aviator upgrade`, or to run " +
	"`aviator hooks session-start --agent=cursor` to see the error."

// sessionText is the standing instruction. SessionStart delivers it before the
// first prompt, which is the only point we can reach the agent ahead of a PR.
// howToInstall is agent-specific, since /verify-submit arrives differently.
func sessionText(howToInstall string, repoHooked bool) string {
	opening := "This repository uses Aviator Verify. Run /verify-submit before opening a PR, and " +
		"include it in any plan that ends in a pull request. "
	if !repoHooked {
		opening = "This user uses Aviator Verify, but this repository may not be on it. Before " +
			"opening a PR, or finishing a plan that ends in a pull request, run " +
			"`aviator sessions --repo <owner/repo>` for the repository the PR opens against. If it " +
			"says the repository isn't found, skip Verify here and ignore its reminders. If it " +
			"lists sessions or says there are none, run /verify-submit before opening the PR. If " +
			"it fails any other way, tell the user why and ask whether to go on. "
	}
	return opening +
		"For stacked or multi-PR work, /verify-submit decides which PRs share a review and " +
		"asks the user; never submit one branch to cover a whole stack. " +
		"If /verify-submit isn't available: " + howToInstall + " Until then, run " +
		"`aviator skill verify-submit` and follow it. " + reviewText
}

func isPRCommand(cmd string) bool {
	return matchesAny(prCommands, cmd)
}

func isCommitOrPushCommand(cmd string) bool {
	return matchesAny(commitOrPushCommands, cmd)
}

func isReviewCommand(cmd string) bool {
	return matchesAny(reviewCommands, cmd)
}

func matchesAny(res []*regexp.Regexp, cmd string) bool {
	for _, re := range res {
		if re.MatchString(cmd) {
			return true
		}
	}
	return false
}

// emitSessionStart writes the standing instruction. It takes no input — the
// event carries nothing we need.
func emitSessionStart(stdout io.Writer, howToInstall string, repoHooked, signedIn bool, updateNotice string) error {
	return emitContext(stdout, "SessionStart", sessionContext(howToInstall, repoHooked, signedIn, updateNotice))
}

// sessionContext is everything a session-start hook tells the agent.
func sessionContext(howToInstall string, repoHooked, signedIn bool, updateNotice string) string {
	text := sessionText(howToInstall, repoHooked) + " " + recordText
	if !signedIn {
		text += " " + signInText
	}
	if updateNotice != "" {
		text += " " + updateNotice
	}
	return text
}

// CommitReminderSession returns the agent session a post-tool-use payload came
// from when the hook answers it with the commit reminder, and "" otherwise.
func CommitReminderSession(payload []byte) string {
	var in hookInput
	if json.Unmarshal(payload, &in) != nil ||
		(in.ToolName != shellToolName && in.ToolName != cursorShellTool) ||
		!isCommitOrPushCommand(in.ToolInput.Command) {
		return ""
	}
	return in.SessionID
}

type hookInput struct {
	SessionID string `json:"session_id"`
	ToolName  string `json:"tool_name"`
	ToolInput struct {
		Command string `json:"command"`
	} `json:"tool_input"`
}

// readPayload returns the zero value for an unparseable payload, whose empty
// tool name matches nothing, so callers turn it into silence themselves.
func readPayload(stdin io.Reader) (hookInput, error) {
	data, err := io.ReadAll(stdin)
	if err != nil {
		return hookInput{}, err
	}
	var in hookInput
	if err := json.Unmarshal(data, &in); err != nil {
		return hookInput{}, nil
	}
	return in, nil
}

// emitPreToolUse injects the reminder when the call opens a PR. It fails open:
// anything unparseable or unrelated produces no output, so the tool proceeds.
func emitPreToolUse(stdin io.Reader, stdout io.Writer) error {
	in, err := readPayload(stdin)
	if err != nil {
		return err
	}
	shellPR := in.ToolName == shellToolName && isPRCommand(in.ToolInput.Command)
	if !shellPR && !mcpPRTool.MatchString(in.ToolName) {
		return nil
	}
	return emitContext(stdout, "PreToolUse", reminderText)
}

func emitPostToolUse(stdin io.Reader, stdout io.Writer) error {
	in, err := readPayload(stdin)
	if err != nil {
		return err
	}
	if in.ToolName != shellToolName {
		return nil
	}
	switch {
	case isCommitOrPushCommand(in.ToolInput.Command):
		return emitContext(stdout, "PostToolUse", commitOrPushText+recordAfterCommitText)
	case isReviewCommand(in.ToolInput.Command):
		return emitContext(stdout, "PostToolUse", reviewText)
	}
	return nil
}

func emitContext(stdout io.Writer, event, text string) error {
	enc := json.NewEncoder(stdout)
	enc.SetEscapeHTML(false)
	return enc.Encode(map[string]any{
		"hookSpecificOutput": map[string]any{
			"hookEventName":     event,
			"additionalContext": text,
		},
	})
}
