package render

import (
	"fmt"
	"io"
	"strings"

	"github.com/Kaikei-e/DocDag/internal/brief"
)

// Group headings, shared by the text and Markdown briefs so a reader moving
// between them reads the same words.
const (
	groupRef         = "ref"
	groupResolvesTo  = "resolves to"
	groupRelated     = "related"
	groupAncestors   = "ancestors"
	groupDescendants = "descendants"
	groupSuppressed  = "suppressed"
	groupRetracted   = "retracted"
)

// ContextText writes a brief as an indented outline: one line per document,
// its excerpt beneath it.
func ContextText(w io.Writer, b *brief.Brief) error {
	out := &errWriter{w: w}
	contextGroupText(out, groupRef, []brief.Entry{b.Ref})
	contextGroupText(out, resolvesToHeading(b), b.ResolvesTo)
	contextGroupText(out, groupRelated, b.Related)
	contextGroupText(out, groupAncestors, b.Ancestors)
	contextGroupText(out, groupDescendants, b.Descendants)
	contextLinesText(out, groupSuppressed, b.Suppressed)
	contextLinesText(out, groupRetracted, retractionLines(b.Retracted))
	if b.Budget.Degraded > 0 || b.Ref.Truncated {
		details, hint := budgetSummary(b)
		out.printf("budget: %d tokens, %d used, %s; %s\n",
			b.Budget.Limit, b.Budget.Used, details, hint)
	}
	if out.err != nil {
		return fmt.Errorf("write context: %w", out.err)
	}
	return nil
}

func budgetSummary(b *brief.Brief) (details, hint string) {
	var parts []string
	if b.Ref.Truncated {
		parts = append(parts, "ref excerpt truncated")
	}
	if b.Budget.Degraded > 0 {
		parts = append(parts, fmt.Sprintf("%s without an excerpt", entryCount(b.Budget.Degraded)))
	}
	hint = "pass --budget 0 for full output"
	if b.Ref.Truncated && b.Budget.Degraded == 0 {
		hint = "pass --budget 0 for full section"
	}
	return strings.Join(parts, ", "), hint
}

func entryCount(n int) string {
	if n == 1 {
		return "1 entry"
	}
	return fmt.Sprintf("%d entries", n)
}

// resolvesToHeading says in one line why a resolution is being reported at all.
func resolvesToHeading(b *brief.Brief) string {
	return fmt.Sprintf("%s (%s is %s)", groupResolvesTo, b.Ref.ID, b.Ref.Status)
}

func contextGroupText(out *errWriter, heading string, entries []brief.Entry) {
	if len(entries) == 0 {
		return
	}
	out.printf("%s\n", heading)
	for _, e := range entries {
		out.printf("  %s\n", e.Line())
		if e.Excerpt != "" {
			out.printf("%s\n", indent(e.Excerpt, "    "))
		}
	}
	out.printf("\n")
}

// contextLinesText writes a group that is prose rather than documents — the
// suppressed conflicts are a reading, not a neighbour — in the indented shape
// the document groups use, so the outline stays one shape.
func contextLinesText(out *errWriter, heading string, lines []string) {
	if len(lines) == 0 {
		return
	}
	out.printf("%s\n", heading)
	for _, line := range lines {
		out.printf("  %s\n", line)
	}
	out.printf("\n")
}

func retractionLines(retractions []brief.Retraction) []string {
	if len(retractions) == 0 {
		return nil
	}
	lines := make([]string, len(retractions))
	for i, r := range retractions {
		lines[i] = r.Line()
	}
	return lines
}

func indent(text, prefix string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if line != "" {
			lines[i] = prefix + line
		}
	}
	return strings.Join(lines, "\n")
}

// ContextJSON writes a brief as JSON.
func ContextJSON(w io.Writer, b *brief.Brief) error {
	if err := writeJSON(w, b); err != nil {
		return fmt.Errorf("write context: %w", err)
	}
	return nil
}

// ContextMarkdown writes a brief as a Markdown document, so it can be pasted
// into a review or an issue as it stands.
func ContextMarkdown(w io.Writer, b *brief.Brief) error {
	out := &errWriter{w: w}
	contextEntryMarkdown(out, "#", b.Ref)
	contextGroupMarkdown(out, "Resolves to", b.ResolvesTo)
	contextGroupMarkdown(out, "Related", b.Related)
	contextGroupMarkdown(out, "Ancestors", b.Ancestors)
	contextGroupMarkdown(out, "Descendants", b.Descendants)
	contextLinesMarkdown(out, "Suppressed", b.Suppressed)
	contextLinesMarkdown(out, "Retracted", retractionLines(b.Retracted))
	if b.Budget.Degraded > 0 || b.Ref.Truncated {
		details, hint := budgetSummary(b)
		out.printf("Budget: %d tokens, %d used, %s; %s.\n",
			b.Budget.Limit, b.Budget.Used, details, hint)
	}
	if out.err != nil {
		return fmt.Errorf("write context: %w", out.err)
	}
	return nil
}

func contextGroupMarkdown(out *errWriter, heading string, entries []brief.Entry) {
	if len(entries) == 0 {
		return
	}
	out.printf("## %s\n\n", heading)
	for _, e := range entries {
		contextEntryMarkdown(out, "###", e)
	}
}

func contextLinesMarkdown(out *errWriter, heading string, lines []string) {
	if len(lines) == 0 {
		return
	}
	out.printf("## %s\n\n", heading)
	for _, line := range lines {
		out.printf("- %s\n", line)
	}
	out.printf("\n")
}

func contextEntryMarkdown(out *errWriter, level string, e brief.Entry) {
	out.printf("%s %s %s\n\n", level, e.ID, e.Title)
	out.printf("- status: %s\n- path: %s\n", e.Status, e.Path)
	if e.Relation != "" {
		out.printf("- relation: %s\n", e.Relation)
	}
	out.printf("\n")
	if e.Excerpt != "" {
		out.printf("%s\n\n", e.Excerpt)
	}
}
