package main

import (
	"encoding/json"
	"os"
	"strings"
)

// agentAuthor is who new comments are credited to when a coding agent runs the
// CLI, or nil when none does. Each agent sets its variable in the shells it
// runs, so with one agent started by another, both are set: the order puts
// Claude Code, the likelier to start the other, last.
func agentAuthor() map[string]string {
	author := map[string]string{"role": "coding_agent"}
	switch {
	case os.Getenv("CODEX_THREAD_ID") != "" || os.Getenv("CODEX_CI") != "":
		author["harness"] = "codex"
	case os.Getenv("CURSOR_AGENT") != "":
		author["harness"] = "cursor"
	case os.Getenv("CLAUDECODE") != "":
		author["harness"] = "claude-code"
	case os.Getenv("AI_AGENT") != "": // Set by other agents, with no agreed names.
	default:
		return nil
	}
	return author
}

// withAgentAuthor credits a batch's code comments that name no author to the
// agent running the CLI, since on GitHub they read as the user's. Everything
// else is kept as is, nulls and unknown keys included, and so is a body it
// can't read, for the server to refuse.
func withAgentAuthor(body []byte) []byte {
	author := agentAuthor()
	if author == nil {
		return body
	}
	var batch map[string]json.RawMessage
	var items []map[string]json.RawMessage
	if json.Unmarshal(body, &batch) != nil || json.Unmarshal(batch["threads"], &items) != nil {
		return body
	}
	credit, err := json.Marshal(author)
	if err != nil {
		return body
	}
	changed := false
	for _, item := range items {
		if isSet(item["author"]) || !addsCodeComment(item) {
			continue
		}
		item["author"] = credit
		changed = true
	}
	if !changed {
		return body
	}
	if batch["threads"], err = json.Marshal(items); err != nil {
		return body
	}
	out, err := json.Marshal(batch)
	if err != nil {
		return body
	}
	return out
}

// addsCodeComment reports whether a batch item adds a comment without an
// author of its own to a pull request: a new thread on a line, or a reply to
// a GitHub thread.
func addsCodeComment(item map[string]json.RawMessage) bool {
	var id string
	var anchor struct{ Type string }
	var comments []map[string]json.RawMessage
	_ = json.Unmarshal(item["id"], &id)
	_ = json.Unmarshal(item["anchor"], &anchor)
	if !strings.HasPrefix(id, "gh_") && anchor.Type != "line" {
		return false
	}
	if json.Unmarshal(item["comments"], &comments) != nil {
		return false
	}
	for _, c := range comments {
		if !isSet(c["id"]) && !isSet(c["author"]) {
			return true
		}
	}
	return false
}

func isSet(v json.RawMessage) bool {
	return len(v) > 0 && string(v) != "null"
}
