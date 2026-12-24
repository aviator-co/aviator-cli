package main

import (
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/aviator-co/aviator-cli/internal/api"
	"github.com/aviator-co/aviator-cli/internal/utils/colors"
)

// formatSpecbitSet renders the set's summary, when it has one, and one row
// per specbit. Title is the last column so the one unpadded cell carries the
// long text.
func formatSpecbitSet(runbookNumber int, s *api.SpecbitSet) string {
	var b strings.Builder
	b.WriteString(colors.Bold(formatRunbookID(runbookNumber)))
	if summary := strings.TrimSpace(deref(s.Summary)); summary != "" {
		b.WriteString(" " + strings.ReplaceAll(summary, "\n", "\n  "))
	}
	b.WriteString("\n")
	fmt.Fprintf(&b, "  %s\n\n", colors.Faint(formatSpecbitSetOrigin(s)))
	w := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tCATEGORY\tDIAGRAM\tBODY\tIMAGE\tREFS\tTITLE")
	for i := range s.Specbits {
		a := &s.Specbits[i]
		fmt.Fprintf(w, "#%d\t%s\t%s\t%s\t%s\t%d\t%s\n", a.ID, a.Category,
			yesNo(strings.TrimSpace(deref(a.Diagram)) != ""), yesNo(strings.TrimSpace(deref(a.Body)) != ""),
			yesNo(a.Image != nil), len(a.References), a.Title)
	}
	_ = w.Flush()
	return b.String()
}

// formatSpecbitSetOrigin says when, by whom, and at which commit the set
// was submitted.
func formatSpecbitSetOrigin(s *api.SpecbitSet) string {
	parts := []string{"submitted " + s.CreatedAt}
	if s.Author != nil {
		parts = append(parts, "as "+formatDecisionAuthor(*s.Author))
	}
	if sha := deref(s.HeadSHA); sha != "" {
		parts = append(parts, "at "+shortSHA(sha))
	}
	return strings.Join(parts, " · ")
}

// formatSpecbitDetail renders one specbit of set in full. The diagram is
// printed unindented in a mermaid fence so it can be copied out as is.
func formatSpecbitDetail(set *api.SpecbitSet, a *api.Specbit) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s\n", colors.Bold(fmt.Sprintf("#%d", a.ID)), colors.Bold(a.Title))
	parts := []string{a.Category}
	if key := deref(a.Key); key != "" {
		parts = append(parts, "key "+key)
	}
	if len(a.PRNumbers) > 0 {
		prs := make([]string, 0, len(a.PRNumbers))
		for _, n := range a.PRNumbers {
			prs = append(prs, fmt.Sprintf("#%d", n))
		}
		parts = append(parts, "PRs "+strings.Join(prs, ", "))
	}
	fmt.Fprintf(&b, "  %s\n", strings.Join(parts, " · "))
	fmt.Fprintf(&b, "  %s\n", colors.Faint(formatSpecbitSetOrigin(set)))
	if len(a.References) > 0 {
		b.WriteString("\nReferences:\n")
		for _, r := range a.References {
			fmt.Fprintf(&b, "  %s\n", r.Target)
		}
	}
	if body := strings.TrimSpace(deref(a.Body)); body != "" {
		fmt.Fprintf(&b, "\nBody:\n%s\n", indent(body, "  "))
	}
	if a.Image != nil {
		b.WriteString("\nImage:\n")
		if alt := strings.TrimSpace(deref(a.Image.Alt)); alt != "" {
			fmt.Fprintf(&b, "%s\n", indent(alt, "  "))
		}
		fmt.Fprintf(&b, "  %s\n", colors.Faint(formatSpecbitImage(a.Image)))
	}
	if diagram := strings.TrimSpace(deref(a.Diagram)); diagram != "" {
		fmt.Fprintf(&b, "\nDiagram:\n```mermaid\n%s\n```\n", diagram)
	}
	return b.String()
}

func formatSpecbitImage(img *api.SpecbitImage) string {
	parts := []string{}
	if img.ContentType != "" {
		parts = append(parts, img.ContentType)
	}
	if img.Width != nil && img.Height != nil {
		parts = append(parts, fmt.Sprintf("%dx%d", *img.Width, *img.Height))
	}
	parts = append(parts, "sha256 "+shortSHA(img.SHA256))
	return strings.Join(parts, " · ")
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

type specbitReferenceJSON struct {
	Type   string `json:"type"`
	Target string `json:"target"`
}

type specbitJSON struct {
	ID         int                    `json:"id"`
	Key        *string                `json:"key,omitempty"`
	Category   string                 `json:"category"`
	Title      string                 `json:"title"`
	Diagram    *string                `json:"diagram,omitempty"`
	Body       *string                `json:"body,omitempty"`
	References []specbitReferenceJSON `json:"references"`
	PRNumbers  []int                  `json:"pr_numbers,omitzero"`
	Image      *specbitImageJSON      `json:"image,omitempty"`
}

type specbitImageJSON struct {
	SHA256      string  `json:"sha256"`
	Alt         *string `json:"alt,omitempty"`
	ContentType string  `json:"content_type"`
	Width       *int    `json:"width,omitempty"`
	Height      *int    `json:"height,omitempty"`
}

type specbitSetJSON struct {
	ID        int                 `json:"id"`
	Summary   *string             `json:"summary,omitempty"`
	HeadSHA   *string             `json:"head_sha,omitempty"`
	Author    *decisionAuthorJSON `json:"author"`
	CreatedAt string              `json:"created_at"`
	Specbits  []specbitJSON       `json:"specbits"`
}

type specbitSetResponseJSON struct {
	ID         string          `json:"id"`
	SpecbitSet *specbitSetJSON `json:"specbit_set"`
}

func newSpecbitJSON(a *api.Specbit) specbitJSON {
	out := specbitJSON{
		ID:         a.ID,
		Key:        a.Key,
		Category:   a.Category,
		Title:      a.Title,
		Diagram:    a.Diagram,
		Body:       a.Body,
		References: make([]specbitReferenceJSON, 0, len(a.References)),
		PRNumbers:  a.PRNumbers,
	}
	for _, r := range a.References {
		out.References = append(out.References, specbitReferenceJSON(r))
	}
	if a.Image != nil {
		img := specbitImageJSON(*a.Image)
		out.Image = &img
	}
	return out
}

func newSpecbitSetJSON(s *api.SpecbitSet) *specbitSetJSON {
	if s == nil {
		return nil
	}
	out := &specbitSetJSON{
		ID:        s.ID,
		Summary:   s.Summary,
		HeadSHA:   s.HeadSHA,
		Author:    newDecisionAuthorJSON(s.Author),
		CreatedAt: s.CreatedAt,
		Specbits:  make([]specbitJSON, 0, len(s.Specbits)),
	}
	for i := range s.Specbits {
		out.Specbits = append(out.Specbits, newSpecbitJSON(&s.Specbits[i]))
	}
	return out
}

// specbitSubmitJSON is the set submit leaves on the session plus how many of
// the file's images it uploaded and how many the server already had.
type specbitSubmitJSON struct {
	specbitSetResponseJSON
	Images specbitImageCountsJSON `json:"images"`
}

type specbitImageCountsJSON struct {
	Uploaded        int `json:"uploaded"`
	AlreadyUploaded int `json:"already_uploaded"`
}

func newSpecbitSetResponseJSON(runbookNumber int, s *api.SpecbitSet) specbitSetResponseJSON {
	return specbitSetResponseJSON{ID: formatRunbookID(runbookNumber), SpecbitSet: newSpecbitSetJSON(s)}
}

// specbitShowJSON is one specbit with the context of the set it came from,
// under the same names list --json gives them inside specbit_set.
type specbitShowJSON struct {
	ID        string              `json:"id"`
	HeadSHA   *string             `json:"head_sha,omitempty"`
	Author    *decisionAuthorJSON `json:"author"`
	CreatedAt string              `json:"created_at"`
	Specbit   specbitJSON         `json:"specbit"`
}

func newSpecbitShowJSON(runbookNumber int, set *api.SpecbitSet, a *api.Specbit) specbitShowJSON {
	return specbitShowJSON{
		ID:        formatRunbookID(runbookNumber),
		HeadSHA:   set.HeadSHA,
		Author:    newDecisionAuthorJSON(set.Author),
		CreatedAt: set.CreatedAt,
		Specbit:   newSpecbitJSON(a),
	}
}
