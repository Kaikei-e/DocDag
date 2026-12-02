// Package brief assembles the reading a caller needs about one document: where
// it resolves to, its typed-edge neighbourhood, and one section of each of
// those documents, inside a token budget.
package brief

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/Kaikei-e/DocDag/config"
	"github.com/Kaikei-e/DocDag/internal/graph"
	"github.com/Kaikei-e/DocDag/internal/parse"
	"github.com/Kaikei-e/DocDag/model"
)

// SchemaVersion is the version of the JSON brief. Version 2 heads it with the
// preset revision, as the validation report does.
const SchemaVersion = 2

// Defaults a caller applies when the user asks for nothing in particular.
const (
	DefaultDepth   = 1
	DefaultBudget  = 2000
	DefaultSection = "Decision"
)

// unitsPerToken is the width-units-per-token approximation the budget counts in.
// It is deliberately crude: the budget bounds how much prose a reader is handed,
// not what a particular tokenizer would charge for it.
const unitsPerToken = 4

// Options parameterise a brief. A Budget of zero or less is unbounded; a Depth
// of zero reports the reference and its resolution alone.
//
// AsOf is the day the brief is about: what is binding, what a reference
// resolves to and which conflicts an exception defeats are all answers about a
// moment wherever a kind declares a period. The zero time means today. At names
// the revision the documents were read from, empty for the working tree; the
// brief carries it so a reader knows which vault they are looking at.
type Options struct {
	Depth   int
	Types   []model.EdgeType
	Budget  int
	Section string
	All     bool
	AsOf    time.Time
	At      string
}

// Entry is one document in a brief. Excerpt is DefaultExcerpt when Section is
// empty; when Section is explicit, the queried reference carries FullSection
// (paragraphs, tables, lists, and code blocks up to the next same-or-higher
// heading) while neighbours carry the first paragraph of Section. Excerpt is
// empty when the document has no matching content or when the budget left no
// room for it.
// Relation names why a document is in the brief and is written only in the
// related group, where the walk that found it is not the answer: a clause and
// its exception are one hop apart the same way a clause and its subject are,
// and which of the two a reader is looking at matters.
type Entry struct {
	ID        model.ID `json:"id"`
	Title     string   `json:"title"`
	Status    string   `json:"status"`
	Path      string   `json:"path"`
	Relation  string   `json:"relation,omitempty"`
	Excerpt   string   `json:"excerpt,omitempty"`
	Truncated bool     `json:"truncated,omitempty"`
}

// Line is the one-line form of an entry: what a reader is left with when the
// budget has no room for prose.
func (e Entry) Line() string {
	line := fmt.Sprintf("%s  %s  [%s]  %s", e.ID, e.Title, e.Status, e.Path)
	if e.Relation != "" {
		line += "  (" + e.Relation + ")"
	}
	return line
}

// Budget records what a brief was allowed to cost and what it did cost.
type Budget struct {
	Limit    int `json:"limit"`
	Used     int `json:"used"`
	Degraded int `json:"degraded"`
}

// Retraction describes an effective edge retraction touching the queried document.
type Retraction struct {
	Edge model.EdgeType `json:"edge"`
	From model.ID       `json:"from"`
	To   model.ID       `json:"to"`
	By   model.ID       `json:"by"`
}

// Line renders a retraction for text and Markdown context output.
func (r Retraction) Line() string {
	return fmt.Sprintf("%s %s -> %s (by %s)", r.Edge, r.From, r.To, r.By)
}

// Brief is the assembled context of one document. PresetVersion is the revision
// of the preset the corpus is written against, left out where the configuration
// names none.
// Related and Suppressed are the normative neighbourhood, and are left out
// entirely for a configuration that declares none of what they read.
type Brief struct {
	SchemaVersion int `json:"schema_version"`
	PresetVersion int `json:"preset_version,omitempty"`
	// AsOf is the day the brief was assembled for and At the revision it was
	// read from, so a brief says which corpus at which moment it describes.
	AsOf        string  `json:"as_of,omitempty"`
	At          string  `json:"at,omitempty"`
	Ref         Entry   `json:"ref"`
	ResolvesTo  []Entry `json:"resolves_to"`
	Related     []Entry `json:"related,omitempty"`
	Ancestors   []Entry `json:"ancestors"`
	Descendants []Entry `json:"descendants"`
	// Suppressed is one line per conflict about this document that a recorded
	// exception defeats — the reading that says why a permission and a
	// prohibition are allowed to stand side by side.
	Suppressed []string `json:"suppressed,omitempty"`
	// Retracted lists effective edge retractions naming this document
	// as either endpoint or as the retracting record.
	Retracted []Retraction `json:"retracted,omitempty"`
	Budget    Budget       `json:"budget"`
}

// entries flattens a brief into the order it is read and the budget is spent in.
func (b *Brief) entries() []*Entry {
	out := []*Entry{&b.Ref}
	for i := range b.ResolvesTo {
		out = append(out, &b.ResolvesTo[i])
	}
	for i := range b.Related {
		out = append(out, &b.Related[i])
	}
	for i := range b.Ancestors {
		out = append(out, &b.Ancestors[i])
	}
	for i := range b.Descendants {
		out = append(out, &b.Descendants[i])
	}
	return out
}

// Build assembles the brief of one document. It reports model.ErrUnknownID for
// a reference the corpus does not hold.
func Build(g *model.Graph, cfg config.Config, id model.ID, opts Options) (*Brief, error) {
	if _, ok := g.Node(id); !ok {
		return nil, fmt.Errorf("context of %s: %w", id, model.ErrUnknownID)
	}

	b := &Brief{
		SchemaVersion: SchemaVersion,
		PresetVersion: cfg.PresetVersion,
		AsOf:          graph.AsOfDay(opts.AsOf),
		At:            opts.At,
		ResolvesTo:    []Entry{},
		Ancestors:     []Entry{},
		Descendants:   []Entry{},
	}
	ref, err := entry(g, opts.Section, true, id)
	if err != nil {
		return nil, err
	}
	b.Ref = ref

	// What is binding is a projection over the whole graph, so it is evaluated
	// once here rather than per candidate document.
	binding := make(map[model.ID]bool)
	for _, current := range graph.BindingSet(g, cfg, opts.AsOf) {
		binding[current] = true
	}

	taken := map[model.ID]bool{id: true}
	if b.ResolvesTo, err = entries(g, opts, taken, binding, resolution(g, cfg, id, opts.AsOf), true); err != nil {
		return nil, err
	}
	// The normative neighbourhood is claimed before the walks, so a document
	// that stands in one of these relations is reported as that rather than as
	// whichever direction happened to reach it first.
	if b.Related, err = relatedEntries(g, cfg, opts, taken, binding, id); err != nil {
		return nil, err
	}
	b.Suppressed = suppressed(g, cfg, id, opts.AsOf)
	b.Retracted = retracted(g, id)
	ancestors := within(g, graph.Reverse(g, opts.Types...), id, opts.Depth)
	if b.Ancestors, err = entries(g, opts, taken, binding, ancestors, false); err != nil {
		return nil, err
	}
	descendants := within(g, graph.Adjacency(g, opts.Types...), id, opts.Depth)
	if b.Descendants, err = entries(g, opts, taken, binding, descendants, false); err != nil {
		return nil, err
	}

	applyBudget(b, opts.Budget, opts.Section != "")
	return b, nil
}

// resolution names the documents that currently stand in for a superseded
// reference.
func resolution(g *model.Graph, cfg config.Config, id model.ID, asOf time.Time) []model.ID {
	if _, ok := cfg.Edge(config.EdgeSupersedes); !ok {
		return nil
	}
	resolved, err := graph.ResolveAt(g, cfg, id, config.EdgeSupersedes, asOf)
	if err != nil {
		// A supersedes cycle is a validation finding; a brief still reports the
		// document the caller asked about.
		return nil
	}
	return resolved
}

// within returns the documents reachable over adj in at most depth hops, sorted
// and excluding the starting document.
func within(g *model.Graph, adj map[model.ID][]model.ID, id model.ID, depth int) []model.ID {
	seen := map[model.ID]bool{id: true}
	found := []model.ID{}
	frontier := []model.ID{id}
	for hop := 0; hop < depth && len(frontier) > 0; hop++ {
		next := []model.ID{}
		for _, current := range frontier {
			for _, neighbor := range adj[current] {
				if seen[neighbor] {
					continue
				}
				seen[neighbor] = true
				if _, known := g.Node(neighbor); !known {
					continue
				}
				next = append(next, neighbor)
				found = append(found, neighbor)
			}
		}
		frontier = next
	}
	slices.Sort(found)
	return found
}

// entries builds the entries of one group, skipping the documents an earlier
// group already reported. Binding documents alone are kept unless the caller
// asked for all of them; the resolution is always kept.
func entries(g *model.Graph, opts Options, taken, binding map[model.ID]bool, ids []model.ID, always bool) ([]Entry, error) {
	out := []Entry{}
	for _, id := range ids {
		if taken[id] {
			continue
		}
		if !always && !opts.All && !binding[id] {
			continue
		}
		taken[id] = true
		e, err := entry(g, opts.Section, false, id)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}

func entry(g *model.Graph, section string, full bool, id model.ID) (Entry, error) {
	n := g.Nodes[id]
	var body string
	if n.BodyLine > 0 {
		body = n.Body
	} else {
		// Synthetic nodes built without parsed bodies fall back to disk.
		src, err := os.ReadFile(n.Path)
		if err != nil {
			return Entry{}, fmt.Errorf("read document %s: %w", n.Path, err)
		}
		_, raw, _ := parse.SplitFrontmatter(src)
		body = string(raw)
	}
	excerpt := ""
	switch {
	case section == "":
		excerpt = DefaultExcerpt(body)
	case full:
		excerpt = FullSection(body, section)
	default:
		excerpt = Section(body, section)
	}
	return Entry{ID: n.ID, Title: n.Title, Status: n.Status, Path: n.Path, Excerpt: excerpt}, nil
}

// applyBudget charges every one-line entry, then buys excerpts in reading order
// while they fit. Without an explicit section, an excerpt is dropped whole;
// with an explicit section, <ref> is never dropped: neighbours lose their
// excerpts first, and <ref> is truncated at a line (or rune) boundary if needed.
func applyBudget(b *Brief, limit int, explicitSection bool) {
	all := b.entries()
	used := 0
	degraded := 0
	spent := false

	if explicitSection {
		// Charge <ref> before neighbours so neighbour header lines cannot starve
		// an explicitly requested section; total used still counts all headers
		// and may exceed limit.
		ref := all[0]
		used += tokens(ref.Line())
		if ref.Excerpt != "" {
			cost := tokens(ref.Excerpt)
			if limit > 0 && used+cost > limit {
				ref.Excerpt = truncateExcerpt(ref.Excerpt, limit-used, limit)
				ref.Truncated = true
				spent = true
				used += tokens(ref.Excerpt)
			} else {
				used += cost
			}
		}
		all = all[1:]
	}

	for _, e := range all {
		used += tokens(e.Line())
	}
	for _, e := range all {
		if e.Excerpt == "" {
			continue
		}
		cost := tokens(e.Excerpt)
		if limit > 0 && (spent || used+cost > limit) {
			spent = true
			e.Excerpt = ""
			degraded++
			continue
		}
		used += cost
	}
	b.Budget = Budget{Limit: limit, Used: used, Degraded: degraded}
}

func truncateExcerpt(excerpt string, remaining, limit int) string {
	marker := fmt.Sprintf("[truncated to fit --budget %d; pass --budget 0 for full section]", limit)
	if remaining <= 0 {
		return marker
	}
	maxPrefixUnits := remaining*unitsPerToken - 1 - stringUnits(marker)
	if maxPrefixUnits <= 0 {
		return marker
	}
	lines := strings.Split(excerpt, "\n")
	kept := 0
	prefixUnits := 0
	for kept < len(lines) {
		lineUnits := stringUnits(lines[kept])
		if kept > 0 {
			lineUnits++ // account for the joining newline
		}
		if prefixUnits+lineUnits > maxPrefixUnits {
			break
		}
		prefixUnits += lineUnits
		kept++
	}
	if kept > 0 {
		for kept > 1 && strings.TrimSpace(lines[kept-1]) == "" {
			kept--
		}
		return strings.Join(lines[:kept], "\n") + "\n" + marker
	}
	first := truncateRunes(lines[0], maxPrefixUnits)
	if first == "" {
		return marker
	}
	return first + "\n" + marker
}

func truncateRunes(line string, maxUnits int) string {
	if maxUnits <= 0 {
		return ""
	}
	units := 0
	for i, r := range line {
		w := runeUnits(r)
		if units+w > maxUnits {
			return line[:i]
		}
		units += w
	}
	return line
}

func isWideRune(r rune) bool {
	// Halfwidth Katakana/Hangul/symbol variants share scripts with wide forms
	// but occupy single-column display width.
	if (r >= 0xFF61 && r <= 0xFFDC) || (r >= 0xFFE8 && r <= 0xFFEE) {
		return false
	}
	if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) {
		return true
	}
	switch {
	case r >= 0x2E80 && r <= 0x2FDF: // CJK Radicals Supplement & Kangxi Radicals
		return true
	case r >= 0x3000 && r <= 0x303F: // CJK Symbols and Punctuation
		return true
	case r == 0x30A0 || r == 0x30FB || r == 0x30FC: // Katakana punctuation & prolonged sound mark
		return true
	case r >= 0x3200 && r <= 0x33FF: // Enclosed CJK & CJK Compatibility
		return true
	case r >= 0xFE30 && r <= 0xFE4F: // CJK Compatibility Forms
		return true
	case r >= 0xFF01 && r <= 0xFF60: // Fullwidth ASCII variants and punctuation
		return true
	case r >= 0xFFE0 && r <= 0xFFE6: // Fullwidth symbol variants
		return true
	}
	return false
}

func runeUnits(r rune) int {
	if isWideRune(r) {
		return 2
	}
	return 1
}

func stringUnits(s string) int {
	units := 0
	for _, r := range s {
		units += runeUnits(r)
	}
	return units
}

func tokens(s string) int {
	return (stringUnits(s) + unitsPerToken - 1) / unitsPerToken
}
