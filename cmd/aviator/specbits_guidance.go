package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"emperror.dev/errors"
	"github.com/aviator-co/aviator-cli/internal/git"
	"github.com/aviator-co/aviator-cli/internal/specbits"
	"github.com/aviator-co/aviator-cli/internal/utils/colors"
	"github.com/dustin/go-humanize/english"
	"github.com/spf13/cobra"
)

var specbitsGuidanceFlags struct {
	Base string
	All  bool
}

// guidanceMatchesShown caps the changed files the human output lists per file.
const guidanceMatchesShown = 5

var specbitsGuidanceCmd = &cobra.Command{
	Use:   "guidance",
	Short: "Print the repository's specbit guidance that applies to the current branch",
	Long: "Print the specbit guidance files that apply to the files the current\n" +
		"branch changes, so the specbits you write cover what the team wants to\n" +
		"see in a review. Reads the local repository only: no network, no login.\n" +
		"\n" +
		"A guidance file is markdown with a frontmatter block, then prose:\n" +
		"\n" +
		"  ---\n" +
		"  category: \"Data model\"\n" +
		"  paths: [\"migrations/**\", \"src/**/models.py\"]\n" +
		"  ---\n" +
		"  The table or column before and after, and whether existing rows need\n" +
		"  a backfill.\n" +
		"\n" +
		"category (required) is the tab the specbit goes under. paths\n" +
		"(optional) follow .gitignore rules: a pattern without a / matches at\n" +
		"any depth (*.py), a leading / anchors it, a trailing / matches a\n" +
		"directory and everything under it, ** spans directories, and !\n" +
		"excludes what an earlier pattern matched, the last match winning. A\n" +
		"list of only ! patterns matches nothing. Files live in two places:\n" +
		"\n" +
		"  .aviator/specbits/*.md   paths resolve from the repository root;\n" +
		"                           without paths the file applies to every\n" +
		"                           change. general.md is the conventional\n" +
		"                           repo-wide file and is listed first;\n" +
		"                           README.md is skipped.\n" +
		"  <name>.specbits.md       in any other directory, next to the code.\n" +
		"                           paths resolve from the file's directory, as\n" +
		"                           in a .gitignore there, and match only files\n" +
		"                           under it; without paths it applies to every\n" +
		"                           file under that directory.\n" +
		"\n" +
		"Every file that applies is printed; none overrides another. Changed\n" +
		"files are those that differ from the merge base with --base (the\n" +
		"remote default branch, origin/HEAD, unless given), plus uncommitted and\n" +
		"untracked ones. On a branch stacked on another branch, pass\n" +
		"--base <parent-branch>, or the parent's changes count too. Files git\n" +
		"ignores are never read. A file with broken frontmatter or no category\n" +
		"is skipped with a warning.\n" +
		"\n" +
		"--json prints {base, changed_files, guidance: [{path, category, paths,\n" +
		"matched_files, body}], warnings}. changed_files is every path compared,\n" +
		"sorted; --all compares nothing, so base and changed_files are left out.",
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		out, err := collectGuidance(cmd.Context(), specbitsGuidanceFlags.Base, specbitsGuidanceFlags.All)
		if err != nil {
			return err
		}
		if specbitsFlags.JSON {
			return printJSON(out)
		}
		for _, w := range out.Warnings {
			fmt.Fprintf(os.Stderr, "%s %s\n", colors.Warning("warning:"), w)
		}
		fmt.Print(formatGuidance(out, specbitsGuidanceFlags.All))
		return nil
	},
}

type guidanceJSON struct {
	Path         string   `json:"path"`
	Category     string   `json:"category"`
	Paths        []string `json:"paths"`
	MatchedFiles []string `json:"matched_files"`
	Body         string   `json:"body"`
}

type guidanceResultJSON struct {
	Base         string         `json:"base,omitempty"`
	ChangedFiles []string       `json:"changed_files,omitzero"`
	Guidance     []guidanceJSON `json:"guidance"`
	Warnings     []string       `json:"warnings"`
}

// collectGuidance finds the guidance files in the repository around the
// working directory and, unless all is set, keeps the ones that apply to the
// files changed against base.
func collectGuidance(ctx context.Context, base string, all bool) (*guidanceResultJSON, error) {
	root, err := git.RepoRoot(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "aviator specbits guidance")
	}
	out := &guidanceResultJSON{Guidance: []guidanceJSON{}, Warnings: []string{}}
	var changed []string
	if !all {
		var note string
		base, note, err = resolveGuidanceBase(ctx, root, base)
		if err != nil {
			return nil, err
		}
		out.Base = base
		if note != "" {
			out.Warnings = append(out.Warnings, note)
		}
		if changed, err = git.ChangedFiles(ctx, root, base); err != nil {
			return nil, err
		}
		out.ChangedFiles = append([]string{}, changed...)
	}
	files, err := git.ListFiles(ctx, root)
	if err != nil {
		return nil, err
	}
	gs, warnings := specbits.Load(root, files)
	out.Warnings = append(out.Warnings, warnings...)
	for _, g := range gs {
		matched := []string{}
		if !all {
			if matched = g.Match(changed); len(matched) == 0 {
				continue
			}
		}
		paths := g.Paths
		if paths == nil {
			paths = []string{}
		}
		out.Guidance = append(out.Guidance, guidanceJSON{
			Path: g.Path, Category: g.Category, Paths: paths, MatchedFiles: matched, Body: g.Body,
		})
	}
	return out, nil
}

// resolveGuidanceBase returns the ref to diff against: base when given, else
// origin/HEAD's branch, else the first of the usual default branches that
// exists, with a note saying so.
func resolveGuidanceBase(ctx context.Context, root, base string) (string, string, error) {
	if base != "" {
		if !git.RefExists(ctx, root, base) {
			return "", "", errors.Errorf("--base %q isn't a commit in this repository", base)
		}
		return base, "", nil
	}
	if ref := git.DefaultBranch(ctx, root); ref != "" && git.RefExists(ctx, root, ref) {
		return ref, "", nil
	}
	for _, ref := range []string{"origin/main", "origin/master", "main", "master"} {
		if git.RefExists(ctx, root, ref) {
			return ref, fmt.Sprintf("origin/HEAD isn't set, so changes are against %s; pass --base to choose", ref), nil
		}
	}
	return "", "", errors.New("can't tell the default branch (origin/HEAD isn't set and there's no main or master); " +
		"pass --base <ref>")
}

func formatGuidance(out *guidanceResultJSON, all bool) string {
	changedFiles := len(out.ChangedFiles)
	var b strings.Builder
	switch {
	case all && len(out.Guidance) == 0:
		return "No specbit guidance files in this repository.\n"
	case all:
		fmt.Fprintf(&b, "%s in this repository\n", english.Plural(len(out.Guidance), "specbit guidance file", ""))
	case changedFiles == 0:
		return fmt.Sprintf("No files changed against %s, so no specbit guidance applies.\n", out.Base)
	case len(out.Guidance) == 0:
		return fmt.Sprintf("No specbit guidance applies to the %s changed against %s.\n",
			english.Plural(changedFiles, "file", ""), out.Base)
	default:
		fmt.Fprintf(&b, "%s for the %s changed against %s\n",
			english.Plural(len(out.Guidance), "specbit guidance file", ""),
			english.Plural(changedFiles, "file", ""), out.Base)
	}
	for _, g := range out.Guidance {
		fmt.Fprintf(&b, "\n%s\n", colors.Bold(g.Path))
		fmt.Fprintf(&b, "  Category: %s\n", g.Category)
		if len(g.Paths) > 0 {
			fmt.Fprintf(&b, "  Paths:    %s\n", strings.Join(g.Paths, ", "))
		}
		if !all {
			fmt.Fprintf(&b, "  Matches:  %s\n", formatGuidanceMatches(g.MatchedFiles))
		}
		if g.Body != "" {
			fmt.Fprintf(&b, "\n%s\n", indent(g.Body, "  "))
		}
	}
	return b.String()
}

func formatGuidanceMatches(files []string) string {
	if len(files) <= guidanceMatchesShown {
		return strings.Join(files, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(files[:guidanceMatchesShown], ", "), len(files)-guidanceMatchesShown)
}

func init() {
	specbitsGuidanceCmd.Flags().StringVar(&specbitsGuidanceFlags.Base, "base", "",
		"the ref to diff against (default: the remote default branch, origin/HEAD)")
	specbitsGuidanceCmd.Flags().BoolVar(&specbitsGuidanceFlags.All, "all", false,
		"list every guidance file in the repository, whatever the branch changes")
	specbitsGuidanceCmd.MarkFlagsMutuallyExclusive("base", "all")
}
