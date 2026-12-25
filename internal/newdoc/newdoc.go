// Package newdoc creates the next document from a template and keeps the
// documents it supersedes consistent.
package newdoc

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"text/template"
	"time"
	"unicode"

	"github.com/Kaikei-e/DocDag/config"
	"github.com/Kaikei-e/DocDag/internal/graph"
	"github.com/Kaikei-e/DocDag/internal/parse"
	"github.com/Kaikei-e/DocDag/model"
)

// ErrInvalidInput reports a malformed or unsupported creation request such as
// an undeclared edge, unknown or missing edge attribute, invalid attribute
// value, malformed retraction, or missing required --id.
var ErrInvalidInput = errors.New("docdag: invalid creation input")

// singleKindHeader is the frontmatter of every built-in template of a corpus
// that declares no kinds.
const singleKindHeader = `---
{{ .IdentityBlock }}{{ .TitleBlock }}{{ .StatusBlock }}date: {{ .Date }}
{{ .EdgeBlock }}---
`

// DefaultTemplate is the built-in minimal MADR document template.
const DefaultTemplate = singleKindHeader + `
# {{ .Title }}

## Context and Problem Statement

## Decision Drivers

## Considered Options

## Decision Outcome
`

// KindTemplate is the built-in template for a document of a declared kind.
// What differs from kind to kind is the frontmatter the kind's own
// declarations produce — the identifier where the kind declares a pattern, the
// first word of its status vocabulary, the edges it may declare — so one
// template renders all of them rather than seven written into the binary. The
// body is a heading and nothing else: what belongs under it is the corpus's
// business, and `template:` replaces the whole file for a corpus with an
// opinion about it.
const KindTemplate = `---
{{ .IdentityBlock }}kind: {{ .Kind }}
{{ .TitleBlock }}{{ .StatusBlock }}date: {{ .Date }}
{{ .FieldBlock }}{{ .EdgeBlock }}---

# {{ .Title }}
`

// DateLayout is the frontmatter date format.
const DateLayout = "2006-01-02"

// markdownExt is the extension a document file carries.
const markdownExt = ".md"

// EdgeRef requests one typed edge from the created document to Ref.
type EdgeRef struct {
	Type string
	Ref  string
}

// EdgeAttr attaches Key=Value to every reference of EdgeType, or only to the
// entry matching Ref when Ref is non-empty.
type EdgeAttr struct {
	EdgeType string
	Ref      string
	Key      string
	Value    string
}

// Retraction requests one entry under the built-in retracts: frontmatter key.
type Retraction struct {
	From string
	Edge string
	To   string
}

// Request describes the document to create. A zero Date means today, and an
// empty ID takes the next free identifier. Kind names the document kind to
// create, and is empty on a single-kind corpus — which is every corpus that
// declares no kinds at all.
type Request struct {
	ID         string
	Kind       string
	Title      string
	Supersedes []string
	DependsOn  []string
	Edges      []EdgeRef
	EdgeAttrs  []EdgeAttr
	Retracts   []Retraction
	Date       time.Time
}

// ParseEdgeFlag parses a --edge flag value formatted as <type>=<ref>.
func ParseEdgeFlag(raw string) (EdgeRef, error) {
	edgeType, ref, ok := strings.Cut(raw, "=")
	edgeType = strings.TrimSpace(edgeType)
	ref = strings.TrimSpace(ref)
	if !ok || edgeType == "" || ref == "" {
		return EdgeRef{}, fmt.Errorf("invalid --edge %q: want <type>=<ref>: %w", raw, ErrInvalidInput)
	}
	return EdgeRef{Type: edgeType, Ref: ref}, nil
}

// ParseEdgeAttrFlag parses a --edge-attr flag value formatted as
// <type>.<key>=<value> or <type>@<ref>.<key>=<value>.
func ParseEdgeAttrFlag(raw string) (EdgeAttr, error) {
	// Split on the first '=' and the last '.' in the left-hand side so IDs
	// containing '.', '/', or '@' (such as measure IDs) remain intact.
	lhs, value, ok := strings.Cut(raw, "=")
	if !ok {
		return EdgeAttr{}, fmt.Errorf("invalid --edge-attr %q: want <type>.<key>=<value> or <type>@<ref>.<key>=<value>: %w", raw, ErrInvalidInput)
	}
	dot := strings.LastIndexByte(lhs, '.')
	if dot <= 0 || dot == len(lhs)-1 {
		return EdgeAttr{}, fmt.Errorf("invalid --edge-attr %q: want <type>.<key>=<value> or <type>@<ref>.<key>=<value>: %w", raw, ErrInvalidInput)
	}
	target := strings.TrimSpace(lhs[:dot])
	key := strings.TrimSpace(lhs[dot+1:])
	edgeType, ref, hasAt := strings.Cut(target, "@")
	edgeType = strings.TrimSpace(edgeType)
	ref = strings.TrimSpace(ref)
	if edgeType == "" || key == "" || (hasAt && ref == "") {
		return EdgeAttr{}, fmt.Errorf("invalid --edge-attr %q: want <type>.<key>=<value> or <type>@<ref>.<key>=<value>: %w", raw, ErrInvalidInput)
	}
	if strings.TrimSpace(value) == "" {
		return EdgeAttr{}, fmt.Errorf("invalid --edge-attr %q: attribute value must not be empty: %w", raw, ErrInvalidInput)
	}
	return EdgeAttr{EdgeType: edgeType, Ref: ref, Key: key, Value: value}, nil
}

// ParseRetractFlag parses a --retract flag value formatted as <from>,<edge>,<to>.
func ParseRetractFlag(raw string) (Retraction, error) {
	parts := strings.Split(raw, ",")
	if len(parts) != 3 {
		return Retraction{}, fmt.Errorf("invalid --retract %q: want <from>,<edge>,<to>: %w", raw, ErrInvalidInput)
	}
	from := strings.TrimSpace(parts[0])
	edge := strings.TrimSpace(parts[1])
	to := strings.TrimSpace(parts[2])
	if from == "" || edge == "" || to == "" {
		return Retraction{}, fmt.Errorf("invalid --retract %q: want <from>,<edge>,<to>: %w", raw, ErrInvalidInput)
	}
	return Retraction{From: from, Edge: edge, To: to}, nil
}

// TemplateData is the value applied to the document template. Every field
// named Block is a preformatted YAML fragment, possibly empty, so templates
// never have to build lists or decide whether a key belongs in the block at
// all; the rest are plain values. TitleBlock is one of them, derived from Title.
type TemplateData struct {
	ID            model.ID
	Kind          string
	Title         string
	Status        string
	Date          string
	IdentityBlock string
	StatusBlock   string
	FieldBlock    string
	EdgeBlock     string
}

// TitleBlock renders the title key as a YAML fragment that reads back as Title.
// Title itself stays the text as it was given, which is what a heading wants
// and what frontmatter cannot always take: `a: b` is a mapping there.
func (d TemplateData) TitleBlock() string {
	return fmt.Sprintf("%s: %s\n", config.KeyTitle, titleScalar(d.Title))
}

// yamlIndicators are the characters YAML gives a meaning of their own at the
// start of a scalar.
const yamlIndicators = "-?:,[]{}#&*!|>'\"%@`"

// titleScalar writes a title bare where the engine's own parser reads the bare
// text back unchanged, and double-quoted otherwise. A title opening with an
// indicator is quoted even where that parser would let it through: other tools
// read the file too, and need not be as lenient.
func titleScalar(title string) string {
	if title == "" || strings.ContainsRune(yamlIndicators, rune(title[0])) {
		return yamlDoubleQuote(title)
	}
	fm, err := parse.UnmarshalFrontmatter([]byte(config.KeyTitle + ": " + title + "\n"))
	if read, _ := parse.Attr(fm, config.KeyTitle); err != nil || read != title {
		return yamlDoubleQuote(title)
	}
	return title
}

// NextID returns the first free identifier after the highest one in the corpus.
func NextID(g *model.Graph, cfg config.Config) (model.ID, error) {
	return nextID(g, cfg, "")
}

// NextKindID returns the first free identifier after the highest one the named
// kind holds. Only that kind's documents are counted: another kind's
// identifiers are not numbers at all, and where they are they are a sequence
// of their own.
func NextKindID(g *model.Graph, cfg config.Config, kind string) (model.ID, error) {
	return nextID(g, cfg, kind)
}

// nextID counts up from the highest identifier held, over the whole corpus
// when kind is empty — which is what a single-kind corpus holds anyway.
func nextID(g *model.Graph, cfg config.Config, kind string) (model.ID, error) {
	highest := 0
	for _, id := range slices.Sorted(maps.Keys(g.Nodes)) {
		if kind != "" && g.Nodes[id].Kind != kind {
			continue
		}
		n, err := strconv.Atoi(id.String())
		if err != nil {
			return "", fmt.Errorf("identifier %q is not a number: %w", id, model.ErrInvalidDocument)
		}
		highest = max(highest, n)
	}
	return model.ID(fmt.Sprintf("%0*d", cfg.IDWidth, highest+1)), nil
}

// Kebab converts a title into a lowercase, hyphen-separated slug.
func Kebab(title string) string {
	var b strings.Builder
	separated := false
	for _, r := range strings.ToLower(title) {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			separated = true
			continue
		}
		if separated && b.Len() > 0 {
			b.WriteByte('-')
		}
		separated = false
		b.WriteRune(r)
	}
	return b.String()
}

// separatedSlug matches the slug placeholder together with the separator that
// joins it to the identifier, so a title yielding no slug leaves no orphan
// separator behind.
var separatedSlug = regexp.MustCompile(`[-_]?\{slug\}[-_]?`)

// Filename builds a document name from the configured name template, or
// `<id>.md` (using the last segment when id carries a slash) when the
// single-kind corpus declares an explicit id pattern.
func Filename(cfg config.Config, id model.ID, title string) string {
	if cfg.ID != "" {
		return path.Base(id.String()) + markdownExt
	}
	name := cfg.FilenameTemplate()
	slug := Kebab(title)
	if slug == "" {
		name = separatedSlug.ReplaceAllString(name, "")
	}
	name = strings.ReplaceAll(name, "{slug}", slug)
	return strings.ReplaceAll(name, "{id}", id.String())
}

// KindFilename names the file a new document is written to. Where its kind
// declares an identifier pattern the identifier names the file: a declared
// pattern is the canonical spelling, and a file name whose stem the pattern
// accepts is what the reader turns back into identity, so a slug beside it
// would leave the name and the identity disagreeing. An identifier carrying a
// slash — `conform/uz-v-001` — is one no file name can hold, so its last
// segment names the file and the frontmatter `id:` carries the whole of it. A
// kind that declares no pattern keeps the digit-run identity, and with it the
// configured `filename:` template, which is also what an empty kind — a
// single-kind corpus — gets.
func KindFilename(cfg config.Config, kind string, id model.ID, title string) string {
	spec, declared := cfg.Kind(kind)
	if !declared || spec.ID == "" {
		return Filename(cfg, id, title)
	}
	return path.Base(id.String()) + markdownExt
}

// LoadTemplate reads the configured template file, falling back to a generated
// required-sections skeleton when sections.required is configured, or
// DefaultTemplate otherwise.
func LoadTemplate(cfg config.Config) (string, error) {
	if cfg.Template != "" {
		src, err := os.ReadFile(cfg.Template)
		if err != nil {
			return "", fmt.Errorf("read template %s: %w", cfg.Template, err)
		}
		return string(src), nil
	}
	if spec, ok := cfg.KindSections(""); ok && len(spec.Required) > 0 {
		return singleKindHeader + "\n# {{ .Title }}\n" + sectionsSkeleton(spec), nil
	}
	return DefaultTemplate, nil
}

// LoadKindTemplate reads the configured template file, falling back to the
// built-in template a document of this kind is written from — and, where the
// request names no kind, to the single-kind one every corpus had before kinds
// existed. When no template is configured and sections.required is set, the
// body carries a skeleton of the required headings in order.
func LoadKindTemplate(cfg config.Config, kind string) (string, error) {
	if cfg.Template != "" || kind == "" {
		return LoadTemplate(cfg)
	}
	if spec, ok := cfg.KindSections(kind); ok && len(spec.Required) > 0 {
		return KindTemplate + sectionsSkeleton(spec), nil
	}
	return KindTemplate, nil
}

func sectionsSkeleton(spec config.SectionsSpec) string {
	if len(spec.Required) == 0 {
		return ""
	}
	level := spec.Level
	if level == 0 {
		level = 2
	}
	hashes := strings.Repeat("#", level)
	var b strings.Builder
	for _, entry := range spec.Required {
		first, _, _ := strings.Cut(entry, "|")
		heading := strings.TrimSpace(first)
		if heading == "" {
			continue
		}
		fmt.Fprintf(&b, "\n%s %s\n", hashes, escapeTemplateText(heading))
	}
	return b.String()
}

func escapeTemplateText(s string) string {
	return strings.ReplaceAll(s, "{{", `{{"{{"}}`)
}

// identityBlock writes the identifier into the frontmatter when the corpus or
// kind declares an identifier pattern.
func identityBlock(cfg config.Config, kind string, id model.ID) string {
	if kind == "" {
		if cfg.ID == "" {
			return ""
		}
		return fmt.Sprintf("%s: %s\n", config.KeyID, id)
	}
	if spec, declared := cfg.Kind(kind); !declared || spec.ID == "" {
		return ""
	}
	return fmt.Sprintf("%s: %s\n", config.KeyID, id)
}

// statusBlock writes the status a new document opens at: the first word of the
// vocabulary its kind answers to. A kind that answers to none — a
// machine-written conformance test or measure — gets no status key rather than
// an invented value, which is what "this kind has no status" looks like in a
// document.
func statusBlock(cfg config.Config, kind, status string) string {
	if status == "" {
		return ""
	}
	return fmt.Sprintf("%s: %s\n", cfg.EffectiveStatus(), status)
}

// FieldBlock renders a commented stub for every field the kind declares that a
// document has to answer for: one it must write, or one whose value comes from
// a closed vocabulary. The stub names the vocabulary, so an author writing the
// key by hand does not have to go and read the configuration for the words.
//
// Like an edge stub it is a comment rather than a key: a required key present
// and holding a placeholder would be an unknown_field_value, which is a worse
// first validation than the missing_field the author is about to answer. A
// field the corpus is retiring gets no stub — nothing new should write it.
func FieldBlock(cfg config.Config, kind string) string {
	var b strings.Builder
	fields := cfg.FieldSpecs(kind)
	for _, name := range slices.Sorted(maps.Keys(fields)) {
		spec := fields[name]
		if spec.Deprecated || (!spec.Required && len(spec.OneOf) == 0) {
			continue
		}
		placeholder := "<value>"
		if len(spec.OneOf) > 0 {
			placeholder = "<" + strings.Join(spec.OneOf, "|") + ">"
		}
		fmt.Fprintf(&b, "# %s: %s\n", name, placeholder)
	}
	return b.String()
}

// openingStatus is the status a new document is created with: the first word
// of its vocabulary, falling back to `proposed` on a single-kind corpus with
// no vocabulary declared.
func openingStatus(cfg config.Config, kind string) string {
	vocabulary := cfg.KindStatusValues(kind)
	if len(vocabulary) == 0 {
		if kind == "" {
			return config.StatusProposed
		}
		return ""
	}
	return vocabulary[0]
}

// opensBinding reports whether status is a binding status under cfg's
// EffectiveStatus vocabulary (accepted for the built-in ADR/spec presets).
func opensBinding(cfg config.Config, status string) bool {
	if strings.TrimSpace(status) == "" {
		return false
	}
	for _, want := range bindingStatusValues(cfg) {
		if strings.EqualFold(status, want) {
			return true
		}
	}
	return false
}

func bindingStatusValues(cfg config.Config) []string {
	field := cfg.EffectiveStatus()
	proj, ok := cfg.BindingProjection()
	if !ok {
		return []string{config.StatusAccepted}
	}
	visited := make(map[string]bool)
	var values []string
	var collectProj func(spec config.ProjectionSpec)
	var collectCond func(cond config.Condition)
	collectProj = func(spec config.ProjectionSpec) {
		if visited[spec.Name] {
			return
		}
		visited[spec.Name] = true
		for _, when := range spec.Whens() {
			collectCond(when)
		}
	}
	collectCond = func(cond config.Condition) {
		// Inspect only positive own-node conditions; negated and neighbor (via)
		// conditions describe predecessors/successors rather than the node's own
		// binding status.
		if c, present := cond.Attr[field]; present {
			if c.Eq != nil && *c.Eq != "" {
				values = append(values, *c.Eq)
			}
			for _, v := range c.SubsetOf {
				if v != "" {
					values = append(values, v)
				}
			}
		}
		for _, key := range slices.Sorted(maps.Keys(cond.Attr)) {
			c := cond.Attr[key]
			if c.Eq != nil && *c.Eq == config.ProjectionTrue {
				if ref, isProj := cfg.Projection(key); isProj {
					collectProj(ref)
				}
			}
		}
		for _, alt := range cond.AnyOf {
			collectCond(alt)
		}
	}
	collectProj(proj)
	if len(values) == 0 {
		return []string{config.StatusAccepted}
	}
	return values
}

// edgeEnds reports, for the document that writes an edge key down, the kinds
// its own end may have and the kinds the reference may name. A reverse edge's
// key names the edge's source, so for it the two swap.
func edgeEnds(spec config.EdgeSpec) (own, target []string) {
	if spec.Direction == config.DirectionReverse {
		return spec.To, spec.From
	}
	return spec.From, spec.To
}

// declarable reports whether a document of this kind may write an edge key at
// all: the edge constrains its writing end to a set of kinds this one is in,
// or it constrains it not at all. A request that names no kind declares
// nothing this way — a single-kind corpus writes exactly the edges it asked
// for, as it always has.
func declarable(spec config.EdgeSpec, kind string) bool {
	if kind == "" {
		return false
	}
	own, _ := edgeEnds(spec)
	return len(own) == 0 || slices.Contains(own, kind)
}

type resolvedRef struct {
	id    model.ID
	attrs map[string]string
}

type resolvedRetraction struct {
	from model.ID
	edge string
	to   model.ID
}

type resolvedRelations struct {
	byEdge   map[string][]resolvedRef
	retracts []resolvedRetraction
}

func declaredEdgeNames(cfg config.Config) []string {
	names := make([]string, 0, len(cfg.Edges))
	for _, spec := range cfg.Edges {
		names = append(names, spec.Name)
	}
	slices.Sort(names)
	return names
}

func unknownEdgeInputErr(cfg config.Config, flag, edgeType string) error {
	allowed := declaredEdgeNames(cfg)
	if len(allowed) == 0 {
		return fmt.Errorf("%s: unknown edge type %q (no edges configured): %w", flag, edgeType, ErrInvalidInput)
	}
	return fmt.Errorf("%s: unknown edge type %q (allowed: %s): %w", flag, edgeType, strings.Join(allowed, ", "), ErrInvalidInput)
}

func resolveRelations(cfg config.Config, req Request) (resolvedRelations, error) {
	specs := make(map[string]config.EdgeSpec, len(cfg.Edges))
	for _, spec := range cfg.Edges {
		specs[spec.Name] = spec
	}

	type rawEdge struct {
		edgeType string
		ref      string
		flag     string
	}
	rawEdges := make([]rawEdge, 0, len(req.Supersedes)+len(req.DependsOn)+len(req.Edges))
	for _, ref := range req.Supersedes {
		rawEdges = append(rawEdges, rawEdge{edgeType: config.EdgeSupersedes.String(), ref: ref, flag: "--supersedes"})
	}
	for _, ref := range req.DependsOn {
		rawEdges = append(rawEdges, rawEdge{edgeType: config.EdgeDependsOn.String(), ref: ref, flag: "--depends-on"})
	}
	for _, e := range req.Edges {
		edgeType := strings.TrimSpace(e.Type)
		ref := strings.TrimSpace(e.Ref)
		if edgeType == "" || ref == "" {
			return resolvedRelations{}, fmt.Errorf("invalid --edge: want <type>=<ref>: %w", ErrInvalidInput)
		}
		rawEdges = append(rawEdges, rawEdge{edgeType: edgeType, ref: ref, flag: "--edge"})
	}

	byEdge := make(map[string][]resolvedRef)
	for _, item := range rawEdges {
		spec, declared := specs[item.edgeType]
		if !declared {
			return resolvedRelations{}, unknownEdgeInputErr(cfg, item.flag, item.edgeType)
		}
		id, ok := cfg.EdgeNormalizer(spec).Normalize(item.ref)
		if !ok {
			return resolvedRelations{}, fmt.Errorf("unrecognized reference %q: %w", item.ref, model.ErrUnknownID)
		}
		byEdge[item.edgeType] = append(byEdge[item.edgeType], resolvedRef{id: id})
	}

	// Keep type-wide and per-reference attributes separate so per-reference
	// overrides always win regardless of flag order.
	typeAttrs := make(map[string]map[string]string)
	refAttrs := make(map[string]map[model.ID]map[string]string)
	for _, attr := range req.EdgeAttrs {
		if attr.EdgeType == "" || attr.Key == "" || strings.TrimSpace(attr.Value) == "" {
			return resolvedRelations{}, fmt.Errorf("invalid --edge-attr: want <type>.<key>=<value> or <type>@<ref>.<key>=<value>: %w", ErrInvalidInput)
		}
		spec, declared := specs[attr.EdgeType]
		if !declared {
			return resolvedRelations{}, unknownEdgeInputErr(cfg, "--edge-attr", attr.EdgeType)
		}
		attrSpec, attrDeclared := spec.Attr(attr.Key)
		if !attrDeclared {
			if len(spec.Attrs) == 0 {
				return resolvedRelations{}, fmt.Errorf("--edge-attr: edge %q declares no attributes (got %q): %w",
					attr.EdgeType, attr.Key, ErrInvalidInput)
			}
			return resolvedRelations{}, fmt.Errorf("--edge-attr: unknown attribute %q on edge %q (allowed: %s): %w",
				attr.Key, attr.EdgeType, strings.Join(spec.AttrNames(), ", "), ErrInvalidInput)
		}
		if !attrSpec.Accepts(attr.Value) {
			return resolvedRelations{}, fmt.Errorf("--edge-attr: invalid value %q for %s.%s, want %s: %w",
				attr.Value, attr.EdgeType, attr.Key, attrSpec.Wants(), ErrInvalidInput)
		}
		entries := byEdge[attr.EdgeType]
		if len(entries) == 0 {
			return resolvedRelations{}, fmt.Errorf("--edge-attr: edge %q has no references; pass --edge %s=<ref>: %w",
				attr.EdgeType, attr.EdgeType, ErrInvalidInput)
		}
		if attr.Ref == "" {
			if typeAttrs[attr.EdgeType] == nil {
				typeAttrs[attr.EdgeType] = make(map[string]string)
			}
			typeAttrs[attr.EdgeType][attr.Key] = attr.Value
			continue
		}
		id, ok := cfg.EdgeNormalizer(spec).Normalize(attr.Ref)
		if !ok || !cfg.IDShaped(attr.Ref) {
			return resolvedRelations{}, fmt.Errorf("--edge-attr: reference %q is not an identifier for edge %q: %w",
				attr.Ref, attr.EdgeType, ErrInvalidInput)
		}
		if !slices.ContainsFunc(entries, func(e resolvedRef) bool { return e.id == id }) {
			return resolvedRelations{}, fmt.Errorf("--edge-attr: reference %q (%s) was not requested on edge %q; pass --edge %s=%s: %w",
				attr.Ref, id, attr.EdgeType, attr.EdgeType, id, ErrInvalidInput)
		}
		if refAttrs[attr.EdgeType] == nil {
			refAttrs[attr.EdgeType] = make(map[model.ID]map[string]string)
		}
		if refAttrs[attr.EdgeType][id] == nil {
			refAttrs[attr.EdgeType][id] = make(map[string]string)
		}
		refAttrs[attr.EdgeType][id][attr.Key] = attr.Value
	}

	for _, spec := range cfg.Edges {
		entries := byEdge[spec.Name]
		if len(entries) == 0 {
			continue
		}
		defaults := typeAttrs[spec.Name]
		overrides := refAttrs[spec.Name]
		for i := range entries {
			if len(defaults) > 0 || len(overrides[entries[i].id]) > 0 {
				merged := make(map[string]string, len(defaults)+len(overrides[entries[i].id]))
				maps.Copy(merged, defaults)
				maps.Copy(merged, overrides[entries[i].id])
				entries[i].attrs = merged
			}
			for _, name := range spec.AttrNames() {
				attrSpec := spec.Attrs[name]
				if !attrSpec.Required {
					continue
				}
				if _, present := entries[i].attrs[name]; !present {
					return resolvedRelations{}, fmt.Errorf("edge %q reference %q is missing required attribute %q (%s); pass --edge-attr %s.%s=<value>: %w",
						spec.Name, entries[i].id, name, attrSpec.Wants(), spec.Name, name, ErrInvalidInput)
				}
			}
		}
		byEdge[spec.Name] = entries
	}

	retracts := make([]resolvedRetraction, 0, len(req.Retracts))
	for _, r := range req.Retracts {
		fromRaw := strings.TrimSpace(r.From)
		edgeRaw := strings.TrimSpace(r.Edge)
		toRaw := strings.TrimSpace(r.To)
		if fromRaw == "" || edgeRaw == "" || toRaw == "" {
			return resolvedRelations{}, fmt.Errorf("invalid --retract: want <from>,<edge>,<to>: %w", ErrInvalidInput)
		}
		spec, declared := specs[edgeRaw]
		if !declared {
			return resolvedRelations{}, unknownEdgeInputErr(cfg, "--retract", edgeRaw)
		}
		fromID, ok := cfg.EndpointNormalizer(spec.From).Normalize(fromRaw)
		if !ok || !cfg.IDShaped(fromRaw) {
			return resolvedRelations{}, fmt.Errorf("--retract: from %q is not an identifier: %w", fromRaw, ErrInvalidInput)
		}
		toID, ok := cfg.EndpointNormalizer(spec.To).Normalize(toRaw)
		if !ok || !cfg.IDShaped(toRaw) {
			return resolvedRelations{}, fmt.Errorf("--retract: to %q is not an identifier: %w", toRaw, ErrInvalidInput)
		}
		retracts = append(retracts, resolvedRetraction{from: fromID, edge: spec.Name, to: toID})
	}

	return resolvedRelations{byEdge: byEdge, retracts: retracts}, nil
}

// EdgeBlock renders the requested edge keys (and any retracts: entries) as a
// YAML frontmatter fragment, followed — for a document of a declared kind — by
// a commented stub for every other edge that kind may declare.
func EdgeBlock(cfg config.Config, req Request) (string, error) {
	resolved, err := resolveRelations(cfg, req)
	if err != nil {
		return "", err
	}
	return formatEdgeBlock(cfg, req.Kind, resolved), nil
}

func formatEdgeBlock(cfg config.Config, kind string, resolved resolvedRelations) string {
	var refs, stubs strings.Builder
	for _, spec := range cfg.Edges {
		entries := resolved.byEdge[spec.Name]
		if len(entries) == 0 {
			if declarable(spec, kind) {
				writeStub(&stubs, spec)
			}
			continue
		}
		writeRefs(&refs, spec, entries)
	}
	if len(resolved.retracts) > 0 {
		fmt.Fprintf(&refs, "%s:\n", config.KeyRetracts)
		for _, r := range resolved.retracts {
			fmt.Fprintf(&refs, "  - {from: %s, edge: %s, to: %s}\n",
				yamlDoubleQuote(r.from.String()),
				yamlPlainOrQuote(r.edge),
				yamlDoubleQuote(r.to.String()))
		}
	}
	return refs.String() + stubs.String()
}

// writeRefs writes one edge key and the resolved references under it.
func writeRefs(b *strings.Builder, spec config.EdgeSpec, entries []resolvedRef) {
	fmt.Fprintf(b, "%s:\n", spec.Key)
	for _, entry := range entries {
		if len(entry.attrs) == 0 {
			fmt.Fprintf(b, "  - %s\n", yamlDoubleQuote(entry.id.String()))
			continue
		}
		pairs := make([]string, 0, 1+len(entry.attrs))
		pairs = append(pairs, config.EdgeRefKey+": "+yamlDoubleQuote(entry.id.String()))
		for _, name := range slices.Sorted(maps.Keys(entry.attrs)) {
			pairs = append(pairs, name+": "+formatAttrValue(spec.Attrs[name], entry.attrs[name]))
		}
		fmt.Fprintf(b, "  - {%s}\n", strings.Join(pairs, ", "))
	}
}

var (
	plainYAMLNumber = regexp.MustCompile(`^[+-]?(?:\d+(?:\.\d+)?|\.\d+)(?:[eE][+-]?\d+)?$`)
	plainYAMLWord   = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)
)

func formatAttrValue(spec config.EdgeAttrSpec, value string) string {
	if spec.ValueType() == config.AttrTypeNumber && plainYAMLNumber.MatchString(value) {
		return value
	}
	return yamlDoubleQuote(value)
}

func yamlPlainOrQuote(s string) string {
	switch strings.ToLower(s) {
	case "true", "false", "null", "yes", "no", "on", "off":
		return yamlDoubleQuote(s)
	}
	if plainYAMLWord.MatchString(s) {
		return s
	}
	return yamlDoubleQuote(s)
}

func yamlDoubleQuote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 || r == 0x7f {
				fmt.Fprintf(&b, `\u%04x`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

// writeStub writes one edge the kind may declare, commented out, with a
// placeholder entry naming what the edge reaches and the attributes it
// requires.
func writeStub(b *strings.Builder, spec config.EdgeSpec) {
	fmt.Fprintf(b, "# %s:\n#   - %s\n", spec.Key, stubEntry(spec))
}

// stubEntry describes one entry of an edge: the kinds it may name, and, where
// the edge requires attributes, the mapping form that carries them.
func stubEntry(spec config.EdgeSpec) string {
	_, target := edgeEnds(spec)
	placeholder := "<ref>"
	if len(target) > 0 {
		placeholder = "<" + strings.Join(target, "|") + ">"
	}
	pairs := []string{config.EdgeRefKey + ": " + placeholder}
	for _, name := range spec.AttrNames() {
		attr := spec.Attrs[name]
		if attr.Required {
			pairs = append(pairs, name+": <"+attrPlaceholder(attr)+">")
		}
	}
	if len(pairs) == 1 {
		return placeholder
	}
	return "{" + strings.Join(pairs, ", ") + "}"
}

// attrPlaceholder describes what one required attribute takes, as the word a
// stub stands in place of a value with.
func attrPlaceholder(attr config.EdgeAttrSpec) string {
	if len(attr.OneOf) > 0 {
		return strings.Join(attr.OneOf, "|")
	}
	switch attr.ValueType() {
	case config.AttrTypeNumber:
		return "number"
	case config.AttrTypeDate:
		return "YYYY-MM-DD"
	}
	return "string"
}

// Render applies the template to the document data.
func Render(tmpl string, data TemplateData) ([]byte, error) {
	parsed, err := template.New("document").Parse(tmpl)
	if err != nil {
		return nil, fmt.Errorf("parse template: %w", err)
	}
	var buf bytes.Buffer
	if err := parsed.Execute(&buf, data); err != nil {
		return nil, fmt.Errorf("apply template: %w", err)
	}
	return buf.Bytes(), nil
}

// loss is one thing a rendered document does not say when it is read back, and
// the template text that would have said it. A loss that refuses would put a
// document in the corpus the request did not describe; any other is a blank the
// author can still fill in.
type loss struct {
	what      string
	directive string
	refuses   bool
}

func (l loss) String() string {
	return fmt.Sprintf("%s (write %s)", l.what, l.directive)
}

// The template text that carries each value a document can lose.
const (
	identityDirective = config.KeyID + ": {{ .ID }}"
	titleDirective    = "{{ .TitleBlock }}"
	statusDirective   = "{{ .StatusBlock }}"
	dateDirective     = config.KeyDate + ": {{ .Date }}"
	edgeDirective     = "{{ .EdgeBlock }}"
)

// readBack reads a rendered document the way every later command will read it
// off the disk, and holds it to the request it was rendered from. A template is
// free text, so nothing else ties the two together: one that never writes
// .EdgeBlock renders a document that declares nothing, and a predecessor
// rewritten for its sake leaves the binding set with nobody in its place. The
// warnings are the losses that leave the graph alone.
func readBack(cfg config.Config, tmpl string, data TemplateData, resolved resolvedRelations, path string, content []byte) ([]string, error) {
	doc := parse.Source(path, content, cfg, data.Kind)
	if data.Kind == "" && cfg.ID == "" && (!doc.MatchesPattern || doc.ID != data.ID) {
		return nil, unreadableName(cfg, data, filepath.Base(path))
	}
	source := "the built-in template"
	if cfg.Template != "" {
		source = "template " + cfg.Template
	}
	plain, err := underPlainTitle(cfg, tmpl, data, path)
	if err != nil {
		return nil, err
	}
	if doc.Err != nil {
		advice := ""
		if plain.Err == nil {
			advice = fmt.Sprintf("; the title %q needs quoting there: write %s in place of its %s: line", data.Title, titleDirective, config.KeyTitle)
		}
		return nil, fmt.Errorf("%s renders frontmatter that does not parse: %w%s; nothing was written: %w",
			source, doc.Err, advice, model.ErrInvalidConfig)
	}

	var losses []loss
	if doc.ID != data.ID {
		losses = append(losses, loss{what: "identifier " + data.ID.String(), directive: identityDirective, refuses: true})
		// The rest is read under the identifier the document was meant to have.
		doc.ID = data.ID
	}
	g := graph.Build([]*parse.Document{doc}, cfg)
	n := g.Nodes[data.ID]
	if relations := lostRelations(cfg, g, doc, resolved); len(relations) > 0 {
		losses = append(losses, loss{what: strings.Join(relations, ", "), directive: edgeDirective, refuses: true})
	}
	if data.Status != "" && !strings.EqualFold(n.Status, data.Status) {
		losses = append(losses, loss{
			what:      fmt.Sprintf("opening status %q, the document says %q", data.Status, n.Status),
			directive: statusDirective,
			// Whether a predecessor is rewritten was decided on the opening
			// status, so a supersession cannot go ahead under another one.
			refuses: len(resolved.byEdge[config.EdgeSupersedes.String()]) > 0,
		})
	}
	if !sameTitle(n.Title, data.Title) {
		title := loss{what: fmt.Sprintf("title %q", data.Title), directive: titleDirective}
		if read, _ := parse.Attr(plain.Frontmatter, config.KeyTitle); read == plainTitle {
			title.what += fmt.Sprintf(", YAML reads %q", n.Title)
			title.refuses = true
		}
		losses = append(losses, title)
	}
	// A corpus may keep the day under a key of its own or in the body, where
	// the engine does not read it but the template did not lose it either.
	if n.Date != data.Date && (n.Date != "" || !bytes.Contains(content, []byte(data.Date))) {
		losses = append(losses, loss{what: "date " + data.Date, directive: dateDirective})
	}

	lines := make([]string, 0, len(losses))
	for _, l := range losses {
		lines = append(lines, l.String())
	}
	if slices.ContainsFunc(losses, func(l loss) bool { return l.refuses }) {
		return nil, fmt.Errorf("%s drops from the frontmatter: %s; nothing was written: %w",
			source, strings.Join(lines, "; "), model.ErrInvalidConfig)
	}
	for i, line := range lines {
		lines[i] = source + " drops from the frontmatter: " + line
	}
	return lines, nil
}

// plainTitle is a title no YAML reader could take for anything else.
const plainTitle = "probe"

// underPlainTitle reads the document the same template renders for plainTitle,
// which tells a title the template mishandles from one it never writes.
func underPlainTitle(cfg config.Config, tmpl string, data TemplateData, path string) (*parse.Document, error) {
	data.Title = plainTitle
	content, err := Render(tmpl, data)
	if err != nil {
		return nil, err
	}
	return parse.Source(path, content, cfg, data.Kind), nil
}

// unreadableName reports a file name discovery would pass over, which would
// leave the new document out of the graph and its identifier free to be handed
// out again. The title is at fault where a plain one would have been read, and
// the filename: template where none would.
func unreadableName(cfg config.Config, data TemplateData, name string) error {
	if cfg.Normalizer().MatchesFilename(Filename(cfg, data.ID, plainTitle)) {
		return fmt.Errorf("title %q names the file %s, which is not read as a document: "+
			"only ASCII letters, digits and hyphens may follow the identifier; "+
			"pass an ASCII title and edit it in the created file, or configure filename: \"{id}.md\"; nothing was written: %w",
			data.Title, name, ErrInvalidInput)
	}
	return fmt.Errorf("filename %q names the file %s, which is not read as a document: "+
		"want NNNN.md or NNNN-kebab-title.md, 3 to 6 digits; nothing was written: %w",
		cfg.FilenameTemplate(), name, model.ErrInvalidConfig)
}

// lostRelations names every requested edge, edge attribute and retraction the
// document does not declare, spelled the way the flags take them.
func lostRelations(cfg config.Config, g *model.Graph, doc *parse.Document, resolved resolvedRelations) []string {
	var lost []string
	for _, spec := range cfg.Edges {
		for _, entry := range resolved.byEdge[spec.Name] {
			from, to := doc.ID, entry.id
			if spec.Direction == config.DirectionReverse {
				from, to = to, from
			}
			at := slices.IndexFunc(g.Edges, func(e model.Edge) bool {
				return e.Type.String() == spec.Name && e.From == from && e.To == to
			})
			if at < 0 {
				lost = append(lost, fmt.Sprintf("%s %s", spec.Name, entry.id))
				continue
			}
			for _, name := range slices.Sorted(maps.Keys(entry.attrs)) {
				if g.Edges[at].Attrs[name] != entry.attrs[name] {
					lost = append(lost, fmt.Sprintf("%s@%s.%s=%s", spec.Name, entry.id, name, entry.attrs[name]))
				}
			}
		}
	}
	written, _ := doc.Frontmatter[config.KeyRetracts].([]any)
	for _, r := range resolved.retracts {
		want := map[string]any{"from": r.from.String(), "edge": r.edge, "to": r.to.String()}
		if !slices.ContainsFunc(written, func(item any) bool { return reflect.DeepEqual(item, want) }) {
			lost = append(lost, fmt.Sprintf("%s %s,%s,%s", config.KeyRetracts, r.from, r.edge, r.to))
		}
	}
	return lost
}

// RewriteStatus replaces only the status value in a document's frontmatter and
// leaves every other byte, body included, untouched. It reads the block with
// the engine's own parser, so what `new` rewrites is exactly what `validate`
// manages, line endings included.
func RewriteStatus(src []byte, field, status string) ([]byte, error) {
	start, end, ok := parse.FrontmatterSpan(src)
	if !ok {
		return nil, fmt.Errorf("document carries no terminated frontmatter block: %w", model.ErrInvalidDocument)
	}

	entry := []byte(field + ": " + status)
	out := make([]byte, 0, len(src)+len(entry)+2)
	out = append(out, src[:start]...)
	block := src[start:end]
	rewritten := false
	for offset := 0; offset < len(block); {
		next := len(block)
		if cut := bytes.IndexByte(block[offset:], '\n'); cut >= 0 {
			next = offset + cut + 1
		}
		content, ending := splitLineEnding(block[offset:next])
		if !rewritten && bytes.HasPrefix(content, []byte(field+":")) {
			out = append(out, entry...)
			out = append(out, ending...)
			rewritten = true
		} else {
			out = append(out, block[offset:next]...)
		}
		offset = next
	}
	if !rewritten {
		out = append(out, entry...)
		out = append(out, blockLineEnding(src[:start], block)...)
	}
	return append(out, src[end:]...), nil
}

// splitLineEnding separates a line from the ending it was written with, so a
// rewritten line keeps the file's own line ending.
func splitLineEnding(line []byte) (content, ending []byte) {
	switch {
	case bytes.HasSuffix(line, []byte("\r\n")):
		return line[:len(line)-2], line[len(line)-2:]
	case bytes.HasSuffix(line, []byte("\n")):
		return line[:len(line)-1], line[len(line)-1:]
	}
	return line, nil
}

// blockLineEnding reports the line ending an appended entry should carry: the
// block's own, or the opening delimiter's when the block is empty.
func blockLineEnding(opening, block []byte) []byte {
	source := block
	if len(source) == 0 {
		source = opening
	}
	if bytes.HasSuffix(source, []byte("\r\n")) {
		return []byte("\r\n")
	}
	return []byte("\n")
}

// RenderSupersedeNote expands {id} and {date} in a supersede_note template.
func RenderSupersedeNote(tmpl string, id model.ID, date string) string {
	return strings.NewReplacer("{id}", id.String(), "{date}", date).Replace(tmpl)
}

// AppendNote appends note as the last line of src after a blank line,
// preserving src's line endings (CRLF stays CRLF). An empty note returns src
// unchanged.
func AppendNote(src []byte, note string) []byte {
	note = strings.TrimRight(note, "\r\n")
	if note == "" {
		return src
	}
	eol := fileLineEnding(src)
	if bytes.Equal(eol, []byte("\r\n")) {
		note = strings.ReplaceAll(note, "\r\n", "\n")
		note = strings.ReplaceAll(note, "\n", "\r\n")
	} else {
		note = strings.ReplaceAll(note, "\r\n", "\n")
	}
	doubleEOL := append(bytes.Clone(eol), eol...)
	var sep []byte
	switch {
	case bytes.HasSuffix(src, doubleEOL):
		sep = nil
	case bytes.HasSuffix(src, eol) || bytes.HasSuffix(src, []byte("\n")):
		sep = eol
	default:
		sep = doubleEOL
	}
	out := make([]byte, 0, len(src)+len(sep)+len(note)+len(eol))
	out = append(out, src...)
	out = append(out, sep...)
	out = append(out, note...)
	out = append(out, eol...)
	return out
}

func fileLineEnding(src []byte) []byte {
	if bytes.Contains(src, []byte("\r\n")) {
		return []byte("\r\n")
	}
	return []byte("\n")
}

// Rewrite is a status change that has been computed but not yet written.
type Rewrite struct {
	Path    string
	Status  string
	Content []byte
	Mode    fs.FileMode
}

// planRewrite reads a document and computes its rewritten form without
// touching the file. When note is non-empty, it is appended after a blank line
// preserving the file's line endings.
func planRewrite(path, field, status, note string) (Rewrite, error) {
	info, err := os.Stat(path)
	if err != nil {
		return Rewrite{}, fmt.Errorf("stat %s: %w", path, err)
	}
	src, err := os.ReadFile(path)
	if err != nil {
		return Rewrite{}, fmt.Errorf("read %s: %w", path, err)
	}
	content, err := RewriteStatus(src, field, status)
	if err != nil {
		return Rewrite{}, fmt.Errorf("rewrite %s: %w", path, err)
	}
	if note != "" {
		content = AppendNote(content, note)
	}
	return Rewrite{Path: path, Status: status, Content: content, Mode: info.Mode().Perm()}, nil
}

func (r Rewrite) apply() error {
	if err := os.WriteFile(r.Path, r.Content, r.Mode); err != nil {
		return fmt.Errorf("write %s: %w", r.Path, err)
	}
	return nil
}

// RewriteStatusFile applies RewriteStatus to a file in place.
func RewriteStatusFile(path, field, status string) error {
	planned, err := planRewrite(path, field, status, "")
	if err != nil {
		return err
	}
	return planned.apply()
}

// Plan is the document Create would write and the status rewrites it would
// apply, all computed without touching the disk. An Exists plan names a
// document the corpus already holds under the requested identifier and title:
// there is nothing left to write. Warnings name what the template left for the
// author to fill in.
type Plan struct {
	ID       model.ID
	Path     string
	Content  []byte
	Rewrites []Rewrite
	Exists   bool
	Warnings []string
}

// NewPlan computes what creating the requested document takes. Every rewrite
// is computed before anything is written: creating the new document and then
// failing half way through the old ones would leave a corpus nobody asked for.
func NewPlan(g *model.Graph, cfg config.Config, req Request) (Plan, error) {
	if err := noCollision(g); err != nil {
		return Plan{}, err
	}
	resolved, err := resolveRelations(cfg, req)
	if err != nil {
		return Plan{}, err
	}
	superseded, err := verifyTargets(g, cfg, resolved)
	if err != nil {
		return Plan{}, err
	}
	id, err := identifier(g, cfg, req)
	if err != nil {
		return Plan{}, err
	}
	if n, ok := g.Node(id); ok {
		if !sameTitle(n.Title, req.Title) {
			return Plan{}, fmt.Errorf("document %s is titled %q, not %q: %w", id, n.Title, req.Title, model.ErrIDConflict)
		}
		return Plan{ID: id, Path: documentPath(cfg, n), Exists: true}, nil
	}
	edges := formatEdgeBlock(cfg, req.Kind, resolved)
	tmpl, err := LoadKindTemplate(cfg, req.Kind)
	if err != nil {
		return Plan{}, err
	}
	date := req.Date
	if date.IsZero() {
		date = time.Now()
	}
	dateText := date.Format(DateLayout)
	status := openingStatus(cfg, req.Kind)
	data := TemplateData{
		ID:            id,
		Kind:          req.Kind,
		Title:         req.Title,
		Status:        status,
		Date:          dateText,
		IdentityBlock: identityBlock(cfg, req.Kind, id),
		StatusBlock:   statusBlock(cfg, req.Kind, status),
		FieldBlock:    FieldBlock(cfg, req.Kind),
		EdgeBlock:     edges,
	}
	doc, err := Render(tmpl, data)
	if err != nil {
		return Plan{}, err
	}
	path := filepath.Join(documentsDir(cfg, req.Kind), KindFilename(cfg, req.Kind, id, req.Title))
	warnings, err := readBack(cfg, tmpl, data, resolved, path, doc)
	if err != nil {
		return Plan{}, err
	}

	plan := Plan{
		ID:       id,
		Path:     path,
		Content:  doc,
		Rewrites: []Rewrite{},
		Warnings: warnings,
	}
	// ADR 0009: only a successor opening in a binding status replaces its
	// predecessors; non-binding openings leave predecessors intact until
	// promotion.
	if opensBinding(cfg, status) && len(superseded) > 0 {
		var note string
		if cfg.SupersedeNote != "" {
			note = RenderSupersedeNote(cfg.SupersedeNote, id, dateText)
		}
		plan.Rewrites = make([]Rewrite, 0, len(superseded))
		seen := make(map[model.ID]bool, len(superseded))
		for _, n := range superseded {
			if seen[n.ID] {
				continue
			}
			seen[n.ID] = true
			planned, err := planRewrite(documentPath(cfg, n), cfg.EffectiveStatus(), config.StatusSuperseded, note)
			if err != nil {
				return Plan{}, err
			}
			plan.Rewrites = append(plan.Rewrites, planned)
		}
	}
	return plan, nil
}

func verifyTargets(g *model.Graph, cfg config.Config, resolved resolvedRelations) ([]*model.Node, error) {
	var superseded []*model.Node
	for _, spec := range cfg.Edges {
		for _, entry := range resolved.byEdge[spec.Name] {
			n, ok := g.Nodes[entry.id]
			if !ok {
				return nil, fmt.Errorf("unknown document %s: %w", entry.id, model.ErrUnknownID)
			}
			if spec.Name == config.EdgeSupersedes.String() {
				superseded = append(superseded, n)
			}
		}
	}
	return superseded, nil
}

// noCollision refuses a corpus in which two files claim one identifier: the
// next identifier is not knowable, and neither is which file a reference names.
func noCollision(g *model.Graph) error {
	for _, f := range g.Findings {
		if f.Rule == model.RuleIDCollision {
			return fmt.Errorf("document %s %s: %w", f.ID, f.Detail, model.ErrIDConflict)
		}
	}
	return nil
}

// identifier resolves the identifier a request asks for, or the next free one
// when it asks for none and the identity rules can count one up.
func identifier(g *model.Graph, cfg config.Config, req Request) (model.ID, error) {
	if req.Kind == "" {
		if req.ID == "" {
			if cfg.ID != "" {
				return "", fmt.Errorf("corpus reads identifiers as %s, which cannot be auto-numbered: pass --id: %w",
					cfg.ID, ErrInvalidInput)
			}
			return NextID(g, cfg)
		}
		id, ok := cfg.Normalizer().Normalize(req.ID)
		if !ok {
			if cfg.ID != "" {
				return "", fmt.Errorf("%q does not match id pattern %s: %w", req.ID, cfg.ID, model.ErrUnknownID)
			}
			return "", fmt.Errorf("unrecognized reference %q: %w", req.ID, model.ErrUnknownID)
		}
		return id, nil
	}
	spec, declared := cfg.Kind(req.Kind)
	if !declared {
		return "", fmt.Errorf("no kind %q is declared: %w", req.Kind, model.ErrUnknownID)
	}
	if req.ID == "" {
		// Counting up is a property of digit-run identity alone. A declared
		// pattern is a spelling, not a sequence: what follows UZ-V-006 is a
		// decision, so the caller has to have made it.
		if spec.ID != "" {
			return "", fmt.Errorf("kind %q reads identifiers as %s, which nothing counts up: name the identifier: %w",
				req.Kind, spec.ID, model.ErrUnknownID)
		}
		return NextKindID(g, cfg, req.Kind)
	}
	id, ok := cfg.KindNormalizer(req.Kind).Normalize(req.ID)
	switch {
	case ok:
		return id, nil
	case spec.ID == "":
		return "", fmt.Errorf("unrecognized reference %q: %w", req.ID, model.ErrUnknownID)
	}
	return "", fmt.Errorf("%q is not an identifier of kind %q, which reads %s: %w",
		req.ID, req.Kind, spec.ID, model.ErrUnknownID)
}

func sameTitle(a, b string) bool { return strings.TrimSpace(a) == strings.TrimSpace(b) }

// Apply writes the planned document and then the planned rewrites, returning
// the path of the created file.
func (p Plan) Apply() (string, error) {
	if p.Exists {
		return p.Path, nil
	}
	if err := writeNew(p.Path, p.Content); err != nil {
		return "", err
	}
	for _, planned := range p.Rewrites {
		if err := planned.apply(); err != nil {
			return "", err
		}
	}
	return p.Path, nil
}

// writeNew refuses to touch an existing document: creating a decision must
// never overwrite one.
func writeNew(path string, content []byte) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return fmt.Errorf("create %s: %w", path, err)
	}
	if _, err := file.Write(content); err != nil {
		_ = file.Close()
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close %s: %w", path, err)
	}
	return nil
}

// documentPath reads a bare file name as relative to the documents directory;
// anything carrying a directory component already locates itself, which every
// document of a multi-kind corpus does — it was read out of its kind's own
// directory.
func documentPath(cfg config.Config, n *model.Node) string {
	if filepath.IsAbs(n.Path) || filepath.Dir(n.Path) != "." {
		return n.Path
	}
	return filepath.Join(documentsDir(cfg, n.Kind), n.Path)
}

// documentsDir names the directory a document of one kind lives in: the kind's
// own, or the single documents directory of a corpus that declares no kinds.
func documentsDir(cfg config.Config, kind string) string {
	if spec, declared := cfg.Kind(kind); declared {
		return spec.Dir
	}
	return cfg.Dir
}
