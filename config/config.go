// Package config defines the DocDag configuration schema, the built-in presets
// and the discovery/merge rules that produce an effective configuration.
package config

import (
	"fmt"
	"maps"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/goccy/go-yaml"

	"github.com/Kaikei-e/DocDag/model"
)

// Preset names.
const (
	PresetADR  = "adr"
	PresetSpec = "spec"
)

// Defaults applied when neither flags nor docdag.yaml say otherwise.
const (
	DefaultIDWidth     = 4
	DefaultStatusField = "status"
	DefaultConfigFile  = "docdag.yaml"
)

// Frontmatter keys the engine reads on every document whatever its kind
// declares: the two it renders, the two that carry identity, and the built-in
// edge-retraction key.
const (
	KeyTitle    = "title"
	KeyDate     = "date"
	KeyID       = "id"
	KeyKind     = "kind"
	KeyRetracts = "retracts"
)

// Edge directions. Forward means the containing document is the edge source;
// reverse means the referenced document is the source.
const (
	DirectionForward = "forward"
	DirectionReverse = "reverse"
)

// Edge types of the ADR preset.
const (
	EdgeSupersedes model.EdgeType = "supersedes"
	EdgeDependsOn  model.EdgeType = "depends-on"
)

// Status vocabulary of the ADR preset.
const (
	StatusProposed   = "proposed"
	StatusAccepted   = "accepted"
	StatusRejected   = "rejected"
	StatusDeprecated = "deprecated"
	StatusSuperseded = "superseded"
	StatusWithdrawn  = "withdrawn"
)

// ReferencesSpec configures reference-layer validation, which is off unless a
// configuration asks for it.
type ReferencesSpec struct {
	Dangling string   `yaml:"dangling,omitempty"`
	Pattern  string   `yaml:"pattern,omitempty"`
	Scan     []string `yaml:"scan,omitempty"`
}

// Reference-layer validation modes and the scannable regions.
const (
	ReferencesOff   = "off"
	ScanBody        = "body"
	ScanFrontmatter = "frontmatter"
)

// ReferenceSeverity reports the severity reference-layer findings carry, and
// whether the reference layer is validated at all.
func (c Config) ReferenceSeverity() (model.Severity, bool) {
	switch c.References.Dangling {
	case string(model.SeverityWarn):
		return model.SeverityWarn, true
	case string(model.SeverityError):
		return model.SeverityError, true
	}
	return "", false
}

// Scans reports whether a region of a document feeds the reference layer.
func (c Config) Scans(region string) bool {
	if len(c.References.Scan) == 0 {
		return region == ScanBody
	}
	return slices.Contains(c.References.Scan, region)
}

// KindSpec declares one document kind: the directory its documents live in,
// the shape of their identifiers, the status vocabulary they answer to and
// whether their frontmatter is a closed set of keys. A kind without an id
// pattern keeps the digit-run identity a single-kind corpus has, and one
// without a status vocabulary inherits the top-level one.
type KindSpec struct {
	Dir          string   `yaml:"dir"`
	ID           string   `yaml:"id,omitempty"`
	StatusValues []string `yaml:"status_values,omitempty"`
	Closed       bool     `yaml:"closed,omitempty"`
	// AppendOnly marks a kind whose closed documents the history check
	// treats as records: validate --immutable-since reads only those kinds
	// in a multi-kind corpus. Machine-generated kinds opt in; kinds a person
	// rewrites do not.
	AppendOnly bool `yaml:"append_only,omitempty"`
	// Fields declares the frontmatter lifecycle of this kind's documents, over
	// the top-level declarations: a kind naming a field describes that key for
	// its own documents, not for everybody's.
	Fields map[string]FieldSpec `yaml:"fields,omitempty"`
	// Period declares where this kind's documents write the days they are in
	// force between. A kind that declares none has documents that are always in
	// force, which is every kind there was before periods existed.
	Period *PeriodSpec `yaml:"period,omitempty"`
	// Sections declares the body sections required in this kind's documents.
	Sections *SectionsSpec `yaml:"sections,omitempty"`
}

// PeriodSpec names the two frontmatter keys a document's period of force is
// written under: From the key holding the day it begins and Until the key
// holding the day it ends. They are key names rather than days — the days are
// facts about the document, so they live in the document — and the interval
// they describe is the closed-open [from, until) at day granularity.
//
// A kind that names no From reads the date field, and a document that does not
// write the named key has no beginning to compare a day against: it has always
// begun. A document that writes no Until either derives one from the successors
// that replaced it or has none at all, and an open period never ends.
type PeriodSpec struct {
	From  string `yaml:"from,omitempty"`
	Until string `yaml:"until,omitempty"`
}

// FromField names the frontmatter key a period begins at, which is the date
// field wherever a kind names none.
func (p PeriodSpec) FromField() string {
	if p.From == "" {
		return KeyDate
	}
	return p.From
}

// Fields returns the frontmatter keys a period declaration names, sorted, so a
// closed kind admits them and a report can count them.
func (p PeriodSpec) Fields() []string {
	keys := make([]string, 0, 2)
	for _, key := range []string{p.From, p.Until} {
		if key != "" && !slices.Contains(keys, key) {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	return keys
}

// SectionsSpec declares the body sections required in a document.
type SectionsSpec struct {
	Required []string      `yaml:"required,omitempty"`
	Level    int           `yaml:"level,omitempty"`
	Ordered  bool          `yaml:"ordered,omitempty"`
	When     *SectionsWhen `yaml:"when,omitempty"`
}

// SectionsWhen filters which documents section enforcement applies to.
type SectionsWhen struct {
	Status []string `yaml:"status,omitempty"`
}

// AttrInForce is the one attribute the engine computes rather than reads: a
// document is in force on the as-of day when its period has begun and has not
// ended. It answers exactly as a projection does — the string "true" or "false"
// — so a rule, a projection or a target condition reads it as
// attr: {in_force: {eq: "true"}}, and the date comparison behind it stays in
// the engine rather than entering the vocabulary.
//
// A document whose kind declares no period is always in force, which is what
// keeps a configuration that declares none answering exactly as it did.
const AttrInForce = "in_force"

// Declared field value shapes. A field without a type reads a scalar.
const (
	FieldTypeScalar = "scalar"
	FieldTypeList   = "list"
)

// FieldSpec declares one frontmatter field: its shape, the vocabulary its
// values come from, whether a document has to write it and how many items a
// list must hold, plus its lifecycle — whether the configuration has retired the
// key, the preset revision that retired it, the key its value moves to, and the
// day it stops being tolerated.
//
// The two halves are alternatives rather than a set: type, one_of, required and
// min_items describe a field the corpus keeps, deprecated and its three
// companions a field the corpus is retiring, and a field cannot be both.
type FieldSpec struct {
	// Type is "scalar" (default when omitted) or "list". OneOf is the closed
	// vocabulary each value comes from, empty meaning any value. Required makes
	// writing the key part of being a document of the kind that declares it;
	// MinItems requires a written list to hold at least that many items.
	Type       string   `yaml:"type,omitempty"`
	OneOf      []string `yaml:"one_of,omitempty"`
	Required   bool     `yaml:"required,omitempty"`
	MinItems   int      `yaml:"min_items,omitempty"`
	Deprecated bool     `yaml:"deprecated,omitempty"`
	Since      int      `yaml:"since,omitempty"`
	MigrateTo  string   `yaml:"migrate_to,omitempty"`
	Sunset     string   `yaml:"sunset,omitempty"`
}

// FieldType reports the shape a field declaration reads, scalar being the default.
func (f FieldSpec) FieldType() string {
	if f.Type == "" {
		return FieldTypeScalar
	}
	return f.Type
}

// Accepts reports whether a value satisfies the field's vocabulary. A field
// that declares none accepts anything. The comparison is exact and
// case-sensitive, for the reason an edge attribute's is: a declared vocabulary
// is a closed machine vocabulary that a preset revision renames wholesale,
// where a status is prose a person writes by hand.
func (f FieldSpec) Accepts(value string) bool {
	return len(f.OneOf) == 0 || slices.Contains(f.OneOf, value)
}

// Wants describes the vocabulary a field takes, as the phrase a finding about a
// value ends with, and is empty where the field declares none.
func (f FieldSpec) Wants() string {
	if len(f.OneOf) == 0 {
		return ""
	}
	return strings.Join(f.OneOf, ", ")
}

// SunsetDate reports the day a deprecated field stops being tolerated, and
// whether the declaration names a day at all.
func (f FieldSpec) SunsetDate() (time.Time, bool) {
	if f.Sunset == "" {
		return time.Time{}, false
	}
	day, err := time.Parse(AttrDateLayout, f.Sunset)
	return day, err == nil
}

// EdgeSpec declares one typed constraint edge and the frontmatter key that
// carries its references.
type EdgeSpec struct {
	Name      string `yaml:"name"`
	Key       string `yaml:"key"`
	Acyclic   bool   `yaml:"acyclic"`
	Direction string `yaml:"direction"`
	// From and To are the kinds the edge's endpoints may have, empty meaning
	// any. They constrain the edge as the graph holds it, so a reverse edge's
	// From is the kind of the document its key names, not of the one that
	// wrote the key down.
	From []string `yaml:"from,omitempty"`
	To   []string `yaml:"to,omitempty"`
	// Inverse is the frontmatter key the edge's target must mirror the edge
	// under. It declares no edges of its own.
	Inverse string `yaml:"inverse,omitempty"`
	// Appendable lets --immutable-since allow adding this edge's key or new
	// entries under it on a frozen document while still forbidding removals or edits.
	Appendable bool `yaml:"appendable,omitempty"`
	// RequireMention checks that every structured edge of this type is also
	// referenced in the declaring document's body ("warn", "error", or empty).
	RequireMention string `yaml:"require_mention,omitempty"`
	// Degree bounds on this edge type. Zero means unbounded.
	MaxInbound  int `yaml:"max_inbound,omitempty"`
	MaxOutbound int `yaml:"max_outbound,omitempty"`
	MinOutbound int `yaml:"min_outbound,omitempty"`
	// Attrs declares the attributes an entry under Key may carry. An edge that
	// declares none takes plain references only, which is what every edge took
	// before attributes existed.
	Attrs map[string]EdgeAttrSpec `yaml:"attrs,omitempty"`
	// Target is the condition the document at the edge's head has to satisfy.
	// An edge that declares none constrains nothing about what it points at,
	// which is what every edge did before target conditions existed.
	Target *TargetCondition `yaml:"target,omitempty"`
}

// TargetCondition is what an edge requires of the document it points at: the
// rule vocabulary's Condition, evaluated against that document, plus one sugar
// word. `leaf_of: <edge>` is `not_inbound: <edge>` under a name that says what
// it is for — the target has to be the current leaf of that lineage — and the
// checker remembers which of the two was written, because only the sugar has a
// lineage to walk for a fix suggestion.
//
// Nesting `via` or `via_inbound` inside it is a configuration error. The
// condition is already one hop from the document that declared the edge, so a
// clause about the target's own neighbours would be two, and the modal depth
// the vocabulary stays inside is fixed at two: an edge, then a local condition.
type TargetCondition struct {
	Condition `yaml:",inline"`
	LeafOf    string `yaml:"leaf_of,omitempty"`
}

// Empty reports whether a target condition constrains nothing, which is what a
// `target: {}` nobody finished writing looks like.
func (t TargetCondition) Empty() bool {
	return t.LeafOf == "" && t.Condition.Empty()
}

// PathConstraint declares that the documents one path of edges reaches from a
// document are among the ones a second path reaches — the degenerate case of a
// commuting square, where one of the two sides may be the empty set. Exactly
// one of Equals and SubsetOf is written.
type PathConstraint struct {
	Name string `yaml:"name"`
	// Path is the walk the constraint is about: edge names in the order they
	// are crossed, each optionally prefixed with PathReverse to walk it
	// backwards.
	Path []string `yaml:"path"`
	// Equals names the set the path must reach exactly. PathEqualsNone, the
	// empty set, is the only set the vocabulary writes: naming a second path
	// here is what subset_of is for.
	Equals string `yaml:"equals,omitempty"`
	// SubsetOf is the comparison walk, written the way Path is.
	SubsetOf []string `yaml:"subset_of,omitempty"`
}

// The path vocabulary: the one set `equals` accepts, the prefix that turns a
// step around, and the longest path the checker walks. Two is not an
// implementation limit but the decision itself — a longer path is a regular
// path expression, whose implication problem is undecidable, and DocDag
// already answers transitive questions with resolve.
const (
	PathEqualsNone = "none"
	PathReverse    = "^"
	MaxPathSteps   = 2
)

// PathStep is one step of a path: the edge type it crosses and whether it is
// crossed backwards.
type PathStep struct {
	Edge    string
	Inbound bool
}

// String returns the step as a configuration writes it, so a message names
// what the reader has to look for in the file.
func (s PathStep) String() string {
	if s.Inbound {
		return PathReverse + s.Edge
	}
	return s.Edge
}

// PathSteps reads a written path into steps. A `^` prefix means the step is
// walked backwards; everything else is an edge name, which validation holds to
// the declared vocabulary.
func PathSteps(elements []string) []PathStep {
	steps := make([]PathStep, 0, len(elements))
	for _, element := range elements {
		if name, reversed := strings.CutPrefix(element, PathReverse); reversed {
			steps = append(steps, PathStep{Edge: name, Inbound: true})
			continue
		}
		steps = append(steps, PathStep{Edge: element})
	}
	return steps
}

// PathString renders a written path the way a finding names it.
func PathString(elements []string) string {
	return strings.Join(elements, " -> ")
}

// EdgeRefKey is the key an attributed edge entry names its target under:
// `{ref: 0001, reason: conflict}`. It is reserved, so an edge cannot declare an
// attribute of that name and shadow the reference itself.
const EdgeRefKey = "ref"

// Edge attribute value types. A declaration that names none reads a string, and
// one_of is a closed string vocabulary, so it implies the same.
const (
	AttrTypeString = "string"
	AttrTypeNumber = "number"
	AttrTypeDate   = "date"
)

// AttrDateLayout is the one date the configuration accepts: ISO 8601 calendar
// dates, the spelling frontmatter already writes dates in. It is what an edge
// attribute of type date takes and what a field's sunset is written as.
const AttrDateLayout = "2006-01-02"

// EdgeAttrSpec declares one attribute of an edge: whether every entry has to
// carry it, the shape of its value, and the closed vocabulary it comes from.
type EdgeAttrSpec struct {
	Required bool     `yaml:"required,omitempty"`
	Type     string   `yaml:"type,omitempty"`
	OneOf    []string `yaml:"one_of,omitempty"`
}

// ValueType reports the type an attribute value is read as, string being what a
// declaration without a type asks for.
func (a EdgeAttrSpec) ValueType() string {
	if a.Type == "" {
		return AttrTypeString
	}
	return a.Type
}

// Accepts reports whether a value satisfies the attribute. The one_of
// comparison is exact and case-sensitive, unlike a status value: a status
// vocabulary describes prose a person writes by hand, while an edge attribute
// is a closed machine vocabulary that a preset revision renames wholesale, and
// two spellings of one word would make that revision ambiguous.
func (a EdgeAttrSpec) Accepts(value string) bool {
	if len(a.OneOf) > 0 {
		return slices.Contains(a.OneOf, value)
	}
	switch a.ValueType() {
	case AttrTypeNumber:
		_, err := strconv.ParseFloat(value, 64)
		return err == nil
	case AttrTypeDate:
		_, err := time.Parse(AttrDateLayout, value)
		return err == nil
	}
	return true
}

// Wants describes what the attribute accepts, as the phrase a finding about a
// rejected value ends with.
func (a EdgeAttrSpec) Wants() string {
	if len(a.OneOf) > 0 {
		return "one of: " + strings.Join(a.OneOf, ", ")
	}
	switch a.ValueType() {
	case AttrTypeNumber:
		return "a number"
	case AttrTypeDate:
		return "a date as YYYY-MM-DD"
	}
	return "a string"
}

// AttrNames returns the attributes an edge declares, sorted, so a message that
// enumerates the vocabulary reads the same on every run.
func (s EdgeSpec) AttrNames() []string {
	return slices.Sorted(maps.Keys(s.Attrs))
}

// Attr returns the declaration of one edge attribute.
func (s EdgeSpec) Attr(name string) (EdgeAttrSpec, bool) {
	spec, ok := s.Attrs[name]
	return spec, ok
}

// RequireMentionSeverity reports the severity unmentioned_edge findings carry
// for this edge, and whether the check is enabled.
func (s EdgeSpec) RequireMentionSeverity() (model.Severity, bool) {
	switch s.RequireMention {
	case string(model.SeverityWarn):
		return model.SeverityWarn, true
	case string(model.SeverityError):
		return model.SeverityError, true
	}
	return "", false
}

// DerivedEdgeSpec declares an edge inferred from a frontmatter field value.
type DerivedEdgeSpec struct {
	Field string `yaml:"field"`
	// Pattern is a Go regular expression whose first capture group is the
	// referenced document.
	Pattern   string `yaml:"pattern"`
	Edge      string `yaml:"edge"`
	Direction string `yaml:"direction"`
}

// AttrCondition matches one frontmatter attribute. Exactly one operand is set.
// Eq and Not read a scalar; the rest read the value as a list, a scalar being a
// one-element list.
type AttrCondition struct {
	Eq          *string  `yaml:"eq,omitempty"`
	Not         *string  `yaml:"not,omitempty"`
	Contains    *string  `yaml:"contains,omitempty"`
	NotContains *string  `yaml:"not_contains,omitempty"`
	SubsetOf    []string `yaml:"subset_of,omitempty"`
}

// Operands counts the operands an attribute condition sets, which must be one.
func (a AttrCondition) Operands() int {
	set := 0
	for _, operand := range []*string{a.Eq, a.Not, a.Contains, a.NotContains} {
		if operand != nil {
			set++
		}
	}
	if a.SubsetOf != nil {
		set++
	}
	return set
}

// EdgeCondition is one degree clause: the edge type it reads and how many edges
// of it the clause wants. It is written either as the edge name alone, which
// asks for one edge or more, or as a mapping carrying min and max.
type EdgeCondition struct {
	Edge string `yaml:"edge,omitempty"`
	// Min and Max are pointers because absence is not zero: an omitted min asks
	// for one edge, and an omitted max is unbounded, so a written "max: 0" has
	// to be distinguishable from a missing one.
	Min *int `yaml:"min,omitempty"`
	Max *int `yaml:"max,omitempty"`
}

// UnmarshalYAML accepts both spellings of an edge clause: the edge name alone,
// which is sugar for one edge or more, and the mapping form with thresholds.
func (e *EdgeCondition) UnmarshalYAML(src []byte) error {
	var name string
	if err := yaml.Unmarshal(src, &name); err == nil {
		*e = EdgeCondition{Edge: name}
		return nil
	}
	// The alias sheds the method set, so decoding the mapping form does not
	// call this unmarshaler again.
	type mapping EdgeCondition
	var full mapping
	if err := yaml.Unmarshal(src, &full); err != nil {
		return err
	}
	*e = EdgeCondition(full)
	return nil
}

// MarshalYAML writes the scalar form when the thresholds are the defaults the
// scalar already means — one edge or more, no upper bound — and the mapping
// form whenever a written min or max changes that reading. Generated
// configurations stay readable, and a round trip that began as a scalar stays
// a scalar.
func (e EdgeCondition) MarshalYAML() ([]byte, error) {
	if e.Edge != "" && e.scalarForm() {
		return yaml.Marshal(e.Edge)
	}
	type mapping EdgeCondition
	return yaml.Marshal(mapping(e))
}

// scalarForm reports whether the thresholds are what the edge name alone
// already asks for: at least one edge, and no maximum.
func (e EdgeCondition) scalarForm() bool {
	if e.Max != nil {
		return false
	}
	return e.Min == nil || *e.Min == 1
}

// set reports whether an edge clause was written at all, which a clause naming
// no edge type still was: an edge-less threshold is a configuration error, not
// an absent clause.
func (e EdgeCondition) set() bool {
	return e.Edge != "" || e.Min != nil || e.Max != nil
}

// bounds resolves the degree window a clause asks for: at least atLeast edges,
// and at most atMost unless atMost is zero, which is unbounded.
func (e EdgeCondition) bounds() (atLeast, atMost int) {
	atLeast = 1
	if e.Min != nil {
		atLeast = *e.Min
	}
	if e.Max != nil {
		atMost = *e.Max
	}
	return atLeast, atMost
}

// ViaCondition is the one-hop clause: it holds when at least one neighbour
// across the named edge type satisfies every attribute condition. It carries
// attributes alone by construction, so the vocabulary reaches exactly one hop
// and stays inside the bisimulation-invariant fragment the ADR argues for.
type ViaCondition struct {
	Edge string                   `yaml:"edge,omitempty"`
	Attr map[string]AttrCondition `yaml:"attr,omitempty"`
}

// Condition is the fixed, tiny rule vocabulary. Every populated field is ANDed:
// AnyOf holds if any member holds, and Not holds if its condition does not.
type Condition struct {
	Inbound     EdgeCondition            `yaml:"inbound,omitempty"`
	NotInbound  string                   `yaml:"not_inbound,omitempty"`
	Outbound    EdgeCondition            `yaml:"outbound,omitempty"`
	NotOutbound string                   `yaml:"not_outbound,omitempty"`
	Via         *ViaCondition            `yaml:"via,omitempty"`
	ViaInbound  *ViaCondition            `yaml:"via_inbound,omitempty"`
	Attr        map[string]AttrCondition `yaml:"attr,omitempty"`
	AnyOf       []Condition              `yaml:"any_of,omitempty"`
	Not         *Condition               `yaml:"not,omitempty"`
}

// Empty reports whether a condition constrains nothing, which is how a
// projection says it wrote down no when block at all.
func (c Condition) Empty() bool {
	return !c.Inbound.set() && !c.Outbound.set() &&
		c.NotInbound == "" && c.NotOutbound == "" &&
		c.Via == nil && c.ViaInbound == nil &&
		len(c.Attr) == 0 && c.AnyOf == nil && c.Not == nil
}

// Conditions returns this condition and every condition nested inside it, so
// validation and location lookup never miss a clause the matcher evaluates.
func (c Condition) Conditions() []Condition {
	all := []Condition{c}
	for _, alternative := range c.AnyOf {
		all = append(all, alternative.Conditions()...)
	}
	if c.Not != nil {
		all = append(all, c.Not.Conditions()...)
	}
	return all
}

// EdgeClause is one edge requirement of a condition: an edge type, the
// direction it is read in, the degree window it asks for, and whether its
// absence is what the rule wants.
type EdgeClause struct {
	Edge    string
	Inbound bool
	Negate  bool
	// Min is the smallest degree that satisfies the clause and Max the largest,
	// zero meaning unbounded. A negated clause carries neither: absence is not a
	// threshold, and the vocabulary has no negated one.
	Min int
	Max int
}

// Holds reports whether a degree satisfies the clause.
func (c EdgeClause) Holds(degree int) bool {
	if c.Negate {
		return degree == 0
	}
	return degree >= c.Min && (c.Max == 0 || degree <= c.Max)
}

// EdgeClauses enumerates the populated edge clauses of a condition, so the
// validator and the matcher never disagree about the vocabulary. A threshold
// written without an edge type names nothing to count and is left out; the
// validator reports it against the condition itself.
func (c Condition) EdgeClauses() []EdgeClause {
	inboundMin, inboundMax := c.Inbound.bounds()
	outboundMin, outboundMax := c.Outbound.bounds()
	all := []EdgeClause{
		{Edge: c.Inbound.Edge, Inbound: true, Min: inboundMin, Max: inboundMax},
		{Edge: c.NotInbound, Inbound: true, Negate: true},
		{Edge: c.Outbound.Edge, Min: outboundMin, Max: outboundMax},
		{Edge: c.NotOutbound, Negate: true},
	}
	clauses := make([]EdgeClause, 0, len(all))
	for _, clause := range all {
		if clause.Edge != "" {
			clauses = append(clauses, clause)
		}
	}
	if len(clauses) == 0 {
		return nil
	}
	return clauses
}

// ViaClause is one populated one-hop clause: the edge type it crosses, the
// direction it crosses it in, and what the neighbour has to look like.
type ViaClause struct {
	Edge    string
	Inbound bool
	Attr    map[string]AttrCondition
}

// Key names the vocabulary word a one-hop clause was written under.
func (c ViaClause) Key() string {
	if c.Inbound {
		return "via_inbound"
	}
	return "via"
}

// ViaClauses enumerates the populated one-hop clauses of a condition. They are
// kept apart from the edge clauses because a one-hop clause is not an existence
// question: the neighbour has to look a particular way.
func (c Condition) ViaClauses() []ViaClause {
	clauses := make([]ViaClause, 0, 2)
	if c.Via != nil {
		clauses = append(clauses, ViaClause{Edge: c.Via.Edge, Attr: c.Via.Attr})
	}
	if c.ViaInbound != nil {
		clauses = append(clauses, ViaClause{Edge: c.ViaInbound.Edge, Inbound: true, Attr: c.ViaInbound.Attr})
	}
	if len(clauses) == 0 {
		return nil
	}
	return clauses
}

// Rule lint suppression tokens accepted by RuleLint.Allow.
const (
	LintAllowSubsumed = "subsumed"
	LintAllowShadowed = "shadowed"
)

// RuleLint configures per-rule lint suppressions.
type RuleLint struct {
	Allow []string `yaml:"allow"`
}

// Rule is one declarative implication evaluated per node.
type Rule struct {
	Name     string         `yaml:"name"`
	Severity model.Severity `yaml:"severity"`
	When     Condition      `yaml:"when"`
	Message  string         `yaml:"message"`
	Lint     *RuleLint      `yaml:"lint,omitempty"`
}

// A projection reads as a boolean attribute: the string "true" where it holds
// and "false" where it does not, so a projection that reads another writes
// attr: {enforced: {eq: "true"}}. The values live here rather than beside the
// evaluator because a configuration is written against them.
const (
	ProjectionTrue  = "true"
	ProjectionFalse = "false"
)

// ProjectionSpec declares one derived boolean attribute. A projection holds
// where its when block holds, or where any of its alternatives does; exactly
// one of the two is written. The result is readable as an attribute named after
// the projection, from rules, from other projections and from a listing.
type ProjectionSpec struct {
	Name  string          `yaml:"name"`
	When  Condition       `yaml:"when,omitempty"`
	AnyOf []ProjectionAlt `yaml:"any_of,omitempty"`
}

// ProjectionAlt is one alternative of a projection. It carries a when block of
// its own rather than a bare condition, so an alternative reads the way the
// projection it belongs to does.
type ProjectionAlt struct {
	When Condition `yaml:"when"`
}

// Whens returns the conditions a projection holds under: its own when block, or
// the when block of each alternative.
func (p ProjectionSpec) Whens() []Condition {
	if len(p.AnyOf) > 0 {
		out := make([]Condition, 0, len(p.AnyOf))
		for _, alt := range p.AnyOf {
			out = append(out, alt.When)
		}
		return out
	}
	return []Condition{p.When}
}

// Conditions returns every condition a projection evaluates, nested ones
// included, so validation never misses a clause the matcher reaches.
func (p ProjectionSpec) Conditions() []Condition {
	all := []Condition{}
	for _, when := range p.Whens() {
		all = append(all, when.Conditions()...)
	}
	return all
}

// AttrKeys returns every attribute key a projection reads, sorted, the one-hop
// clauses included. A key naming another projection is a dependency: it has to
// be evaluated first.
func (p ProjectionSpec) AttrKeys() []string {
	keys := make(map[string]bool)
	for _, cond := range p.Conditions() {
		for key := range cond.Attr {
			keys[key] = true
		}
		for _, clause := range cond.ViaClauses() {
			for key := range clause.Attr {
				keys[key] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(keys))
}

// ExtendSpec overlays named entries onto an inherited preset without replacing
// whole collections: list entries match by name (replacing in place or
// appending) and map entries merge by key.
type ExtendSpec struct {
	Kinds           map[string]KindSpec       `yaml:"kinds,omitempty"`
	Fields          map[string]FieldSpec      `yaml:"fields,omitempty"`
	Edges           []EdgeSpec                `yaml:"edges,omitempty"`
	Rules           []Rule                    `yaml:"rules,omitempty"`
	Projections     []ProjectionSpec          `yaml:"projections,omitempty"`
	PathConstraints []PathConstraint          `yaml:"path_constraints,omitempty"`
	Structural      map[string]model.Severity `yaml:"structural,omitempty"`
}

// Config is the effective configuration. A preset is nothing more than a
// built-in Config value, so every field is expressible in docdag.yaml.
type Config struct {
	Preset string `yaml:"preset,omitempty"`
	// PresetVersion is the revision of the preset the corpus is written
	// against. It is carried in the output headers so a repository can pin the
	// revision its documents were checked under.
	PresetVersion int    `yaml:"preset_version,omitempty"`
	Dir           string `yaml:"dir,omitempty"`
	// ID declares the anchored RE2 identifier pattern for a single-kind corpus,
	// using the same syntax as kinds.<k>.id.
	ID      string `yaml:"id,omitempty"`
	IDWidth int    `yaml:"id_width,omitempty"`
	// Kinds declares the document kinds of a multi-kind corpus, keyed by kind
	// name. A configuration that declares none is single-kind: Dir, IDWidth and
	// StatusValues describe that one kind, exactly as they always have.
	Kinds map[string]KindSpec `yaml:"kinds,omitempty"`
	// Fields declares the lifecycle of the frontmatter keys the documents
	// write: which of them are retired, where their values move and when they
	// stop being tolerated. A key nobody declares is not unknown, only
	// undeclared, so a corpus pays for this only where it migrates something.
	Fields map[string]FieldSpec `yaml:"fields,omitempty"`
	// Period declares where the documents of a corpus that names no kinds write
	// the days they are in force between, and the default for the kinds of one
	// that does — a kind's own declaration wins, the way its status vocabulary
	// and its field declarations do.
	Period *PeriodSpec `yaml:"period,omitempty"`
	// Sections declares the required body sections for a single-kind corpus,
	// or the default for kinds that do not declare their own.
	Sections     *SectionsSpec     `yaml:"sections,omitempty"`
	StatusField  string            `yaml:"status_field,omitempty"`
	StatusValues []string          `yaml:"status_values,omitempty"`
	Edges        []EdgeSpec        `yaml:"edges,omitempty"`
	DerivedEdges []DerivedEdgeSpec `yaml:"derived_edges,omitempty"`
	Rules        []Rule            `yaml:"rules,omitempty"`
	Projections  []ProjectionSpec  `yaml:"projections,omitempty"`
	// PathConstraints declares the invariants over two composed edges that an
	// edge's own target condition cannot state. Neither preset declares any, so
	// a corpus pays for them only where it writes one down.
	PathConstraints []PathConstraint `yaml:"path_constraints,omitempty"`
	// Binding names the projection that defines the set of documents in force.
	// It is a preset's answer to "what is current", not a hard-coded one.
	Binding       string         `yaml:"binding,omitempty"`
	Template      string         `yaml:"template,omitempty"`
	Filename      string         `yaml:"filename,omitempty"`
	SupersedeNote string         `yaml:"supersede_note,omitempty"`
	References    ReferencesSpec `yaml:"references,omitempty"`
	AcyclicUnion  bool           `yaml:"acyclic_union,omitempty"`
	// Structural raises the severity of a built-in check. Lowering one is a
	// configuration error: the checks are the contract, not a preference.
	Structural map[string]model.Severity `yaml:"structural,omitempty"`
	// Extend overlays named entries onto the inherited preset during Merge.
	// Written config files round-trip with Extend intact; resolved configs have
	// it applied and cleared.
	Extend *ExtendSpec `yaml:"extend,omitempty"`

	// extendErr carries an extend validation failure detected during Merge into
	// Validate without changing Merge's stable Config return signature.
	extendErr error
}

// DefaultFilename is the name template a created document is written under.
// `{id}` is the padded identifier and `{slug}` the kebab-cased title.
const DefaultFilename = "{id}-{slug}.md"

// FilenameTemplate returns the configured document name template, or the
// default when the corpus configures none.
func (c Config) FilenameTemplate() string {
	if c.Filename == "" {
		return DefaultFilename
	}
	return c.Filename
}

// validateFilename holds the name template to what discovery can find again:
// a document is identified by the identifier in its name, and it lives in the
// documents directory rather than below it.
func (c Config) validateFilename() error {
	if c.Filename == "" {
		return nil
	}
	if !strings.Contains(c.Filename, "{id}") {
		return fmt.Errorf("filename %q carries no {id}: %w", c.Filename, model.ErrInvalidConfig)
	}
	if strings.ContainsAny(c.Filename, `/\`) {
		return fmt.Errorf("filename %q carries a path separator: %w", c.Filename, model.ErrInvalidConfig)
	}
	return nil
}

func (c Config) validateSupersedeNote() error {
	if c.SupersedeNote == "" {
		return nil
	}
	s := c.SupersedeNote
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '{':
			end := strings.IndexByte(s[i+1:], '}')
			if end < 0 {
				return fmt.Errorf("supersede_note %q has an unclosed brace: %w", c.SupersedeNote, model.ErrInvalidConfig)
			}
			token := s[i+1 : i+1+end]
			if token != "id" && token != "date" {
				return fmt.Errorf("supersede_note %q has unknown placeholder {%s}, only {id} and {date} are allowed: %w",
					c.SupersedeNote, token, model.ErrInvalidConfig)
			}
			i += end + 1
		case '}':
			return fmt.Errorf("supersede_note %q has an unmatched closing brace: %w", c.SupersedeNote, model.ErrInvalidConfig)
		}
	}
	return nil
}

// structuralSeverities is the severity every built-in check reports at, and
// therefore the set of names a structural escalation may address.
var structuralSeverities = map[string]model.Severity{
	model.RuleCycle:                  model.SeverityError,
	model.RuleDanglingRef:            model.SeverityError,
	model.RuleIDCollision:            model.SeverityError,
	model.RuleInvalidFrontmatter:     model.SeverityError,
	model.RuleMissingFrontmatter:     model.SeverityWarn,
	model.RuleUnknownStatus:          model.SeverityError,
	model.RuleDerivedConflict:        model.SeverityError,
	model.RuleUnstructuredSupersedes: model.SeverityWarn,
	model.RuleInvalidRef:             model.SeverityError,
	model.RuleInvalidRetraction:      model.SeverityError,
	model.RulePaddingMismatch:        model.SeverityError,
	model.RuleEmptyEdge:              model.SeverityError,
	model.RuleInverseMismatch:        model.SeverityError,
	model.RuleCardinality:            model.SeverityError,
	model.RuleEdgeAttrUnknown:        model.SeverityError,
	model.RuleEdgeAttrMissing:        model.SeverityError,
	model.RuleEdgeAttrInvalid:        model.SeverityError,
	model.RuleIDMismatch:             model.SeverityError,
	model.RuleKindMismatch:           model.SeverityError,
	model.RuleUnknownField:           model.SeverityError,
	model.RuleEdgeKindMismatch:       model.SeverityError,
	// The three a fields: declaration turns on. A corpus that declares no
	// vocabulary and requires no key never sees them.
	model.RuleUnknownFieldValue: model.SeverityError,
	model.RuleMissingField:      model.SeverityError,
	// Both read the modality vocabulary and the edges that carry exceptions, so
	// they answer only for a configuration that declares them.
	model.RuleModalityConflict: model.SeverityError,
	model.RuleExceptsStrict:    model.SeverityError,
	// Both fire only where a configuration declares what they read — a target
	// condition, a path constraint — so a corpus that declares neither never
	// sees them, and one that does asked for the invariant to hold.
	model.RuleStaleTarget:  model.SeverityError,
	model.RulePathMismatch: model.SeverityError,
	// A deprecation warns while the field is still tolerated. Past its sunset
	// the check speaks at error whatever is written here: the day is the
	// corpus's own deadline, and structural: raises the form before it.
	model.RuleDeprecatedField: model.SeverityWarn,
	// The three a period: declaration turns on. A corpus whose kinds declare
	// none never sees them: there is no day to read and nothing to end.
	model.RulePeriodInvalid:    model.SeverityError,
	model.RulePeriodConflict:   model.SeverityError,
	model.RuleExpiredDeviation: model.SeverityWarn,
	model.RuleUnmanagedFile:    model.SeverityWarn,
	// The two a sections: declaration turns on. A corpus that declares no
	// sections: block never sees them, and one that does asked for the body
	// structure to hold.
	model.RuleMissingSection: model.SeverityError,
	model.RuleSectionOrder:   model.SeverityError,
}

// Severity reports the severity a structural check speaks at, after whatever
// escalation the configuration applies.
func (c Config) Severity(rule string) model.Severity {
	if raised, ok := c.Structural[rule]; ok {
		return raised
	}
	return structuralSeverities[rule]
}

// Multikind reports whether the configuration declares document kinds. A
// configuration that declares none is the single-kind corpus DocDag has always
// managed, and every kind-aware code path falls back on that behaviour.
func (c Config) Multikind() bool { return len(c.Kinds) > 0 }

// AppendOnlyKinds names the kinds that opt into the append-only history check,
// sorted. A multi-kind corpus without any is what --immutable-since still
// refuses: there is nothing for the check to read.
func (c Config) AppendOnlyKinds() []string {
	names := make([]string, 0, len(c.Kinds))
	for name, spec := range c.Kinds {
		if spec.AppendOnly {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// Kind returns the spec of one declared kind.
func (c Config) Kind(name string) (KindSpec, bool) {
	spec, ok := c.Kinds[name]
	return spec, ok
}

// KindNames returns the declared kinds sorted by name. Sorted rather than
// written order because a map has no order to keep, and every answer derived
// from the kinds — which one resolves a reference, which directory is read
// first — has to be the same on every run.
func (c Config) KindNames() []string { return slices.Sorted(maps.Keys(c.Kinds)) }

// KindPeriod returns the period declaration a kind's documents answer to — its
// own where it declares one, the top-level one otherwise — and whether there is
// one at all. A kind without a period has documents that are in force whatever
// day is asked about.
func (c Config) KindPeriod(kind string) (PeriodSpec, bool) {
	if spec, ok := c.Kinds[kind]; ok && spec.Period != nil {
		return *spec.Period, true
	}
	if c.Period != nil {
		return *c.Period, true
	}
	return PeriodSpec{}, false
}

// KindSections returns the sections specification a kind's documents answer to —
// its own where it declares one, the top-level one otherwise — and whether there is
// one at all.
func (c Config) KindSections(kind string) (SectionsSpec, bool) {
	if spec, ok := c.Kinds[kind]; ok && spec.Sections != nil {
		return *spec.Sections, true
	}
	if c.Sections != nil {
		return *c.Sections, true
	}
	return SectionsSpec{}, false
}

// Periods reports whether anything declares a period, which is what makes an
// answer about this corpus depend on the day it is asked on. A configuration
// that declares none answers the same on every day, and says so by leaving the
// as-of date out of the reports a person reads.
func (c Config) Periods() bool {
	if c.Period != nil {
		return true
	}
	for _, spec := range c.Kinds {
		if spec.Period != nil {
			return true
		}
	}
	return false
}

// DocumentDirs names the directories a configuration reads documents from,
// keyed by kind — the empty key being the one directory a single-kind corpus
// has. It is what a revision's tree and a fixture's tree are laid out against,
// so the three callers that read a corpus from somewhere else agree on what
// "somewhere else" has to hold.
func (c Config) DocumentDirs() map[string]string {
	if !c.Multikind() {
		return map[string]string{"": c.Dir}
	}
	dirs := make(map[string]string, len(c.Kinds))
	for name, spec := range c.Kinds {
		dirs[name] = spec.Dir
	}
	return dirs
}

// Reroot returns the configuration reading its documents from the given
// directories instead of its own. It is how one configuration is evaluated
// against a second corpus — a revision's, or a fixture's — without any of the
// checks knowing there is more than one.
func (c Config) Reroot(dirs map[string]string) Config {
	if !c.Multikind() {
		c.Dir = dirs[""]
		return c
	}
	kinds := make(map[string]KindSpec, len(c.Kinds))
	for name, spec := range c.Kinds {
		if dir, ok := dirs[name]; ok {
			spec.Dir = dir
		}
		kinds[name] = spec
	}
	c.Kinds = kinds
	return c
}

// KindStatusValues returns the status vocabulary a kind answers to: its own
// when it declares one, the top-level vocabulary otherwise. A kind that says
// nothing about status is not a kind without status.
func (c Config) KindStatusValues(name string) []string {
	if spec, ok := c.Kinds[name]; ok && len(spec.StatusValues) > 0 {
		return spec.StatusValues
	}
	return c.StatusValues
}

// FieldSpecs returns the field declarations a document of one kind reads: the
// top-level ones, with the kind's own replacing them by name. A kind that
// declares a field is describing that key for its own documents, so its
// declaration wins wherever the two speak about the same key.
func (c Config) FieldSpecs(kind string) map[string]FieldSpec {
	own := c.Kinds[kind].Fields
	if len(own) == 0 {
		return c.Fields
	}
	merged := make(map[string]FieldSpec, len(c.Fields)+len(own))
	maps.Copy(merged, c.Fields)
	maps.Copy(merged, own)
	return merged
}

// Field returns one field declaration as a document of a kind reads it.
func (c Config) Field(kind, name string) (FieldSpec, bool) {
	spec, ok := c.FieldSpecs(kind)[name]
	return spec, ok
}

// DeclaredFields returns every field name the configuration declares, at the
// top level or under a kind, sorted. A report over the whole corpus reads them
// all: a migration is finished exactly when a retired field's count reaches
// zero, so the row has to survive the last document that wrote it.
func (c Config) DeclaredFields() []string {
	names := make(map[string]bool, len(c.Fields))
	for name := range c.Fields {
		names[name] = true
	}
	for _, spec := range c.Kinds {
		for name := range spec.Fields {
			names[name] = true
		}
	}
	return slices.Sorted(maps.Keys(names))
}

// FieldDeprecated reports whether any declaration of a name retires it. A
// corpus-wide report aggregates the kinds, so a field one kind retired is
// flagged there; what a particular document reads comes from Field.
func (c Config) FieldDeprecated(name string) bool {
	if c.Fields[name].Deprecated {
		return true
	}
	for _, spec := range c.Kinds {
		if spec.Fields[name].Deprecated {
			return true
		}
	}
	return false
}

// KnownFrontmatterKeys returns the frontmatter keys a closed kind accepts,
// sorted: the keys the engine itself reads, the status field, every key the
// configured edges declare or mirror or a derived edge reads, and every field
// the configuration declares for that kind. It is built from the configuration
// rather than written down, so a corpus that renames a key does not also have
// to widen the set, and declaring a field under fields: is how a closed kind
// admits a key nothing else in the configuration mentions.
func (c Config) KnownFrontmatterKeys(kind string) []string {
	keys := map[string]bool{
		KeyTitle:            true,
		KeyDate:             true,
		KeyID:               true,
		KeyKind:             true,
		KeyRetracts:         true,
		c.EffectiveStatus(): true,
	}
	for _, spec := range c.Edges {
		keys[spec.Key] = true
		if spec.Inverse != "" {
			keys[spec.Inverse] = true
		}
	}
	for _, spec := range c.DerivedEdges {
		keys[spec.Field] = true
	}
	// A deprecated field is still a declared one: a closed kind that reported
	// it as unknown would say the key is a mistake rather than a migration.
	for name := range c.FieldSpecs(kind) {
		keys[name] = true
	}
	// A period names the keys its documents write their days under, so those
	// keys are declared by the same act that reads them.
	if period, ok := c.KindPeriod(kind); ok {
		for _, name := range period.Fields() {
			keys[name] = true
		}
	}
	return slices.Sorted(maps.Keys(keys))
}

// EffectiveStatus names the frontmatter key statuses are read from, which is
// the default wherever a configuration renames nothing.
func (c Config) EffectiveStatus() string {
	if c.StatusField == "" {
		return DefaultStatusField
	}
	return c.StatusField
}

// Edge returns the spec of one typed edge.
func (c Config) Edge(name model.EdgeType) (EdgeSpec, bool) {
	for _, spec := range c.Edges {
		if spec.Name == name.String() {
			return spec, true
		}
	}
	return EdgeSpec{}, false
}

// EdgeTypes returns every declared edge type in declaration order.
func (c Config) EdgeTypes() []model.EdgeType {
	types := make([]model.EdgeType, 0, len(c.Edges))
	for _, spec := range c.Edges {
		types = append(types, model.EdgeType(spec.Name))
	}
	return types
}

// Projection returns the spec of one declared projection.
func (c Config) Projection(name string) (ProjectionSpec, bool) {
	for _, spec := range c.Projections {
		if spec.Name == name {
			return spec, true
		}
	}
	return ProjectionSpec{}, false
}

// ProjectionNames returns every declared projection name in declaration order.
func (c Config) ProjectionNames() []string {
	names := make([]string, 0, len(c.Projections))
	for _, spec := range c.Projections {
		names = append(names, spec.Name)
	}
	return names
}

// BindingProjection returns the projection that defines the binding set, and
// whether the configuration resolves one at all. A configuration that declares
// no projections resolves none, and the caller falls back on the built-in
// definition rather than reporting every document as current.
func (c Config) BindingProjection() (ProjectionSpec, bool) {
	if c.Binding == "" {
		return ProjectionSpec{}, false
	}
	return c.Projection(c.Binding)
}

// AcyclicEdgeTypes returns the edge types that must stay acyclic.
func (c Config) AcyclicEdgeTypes() []model.EdgeType {
	types := make([]model.EdgeType, 0, len(c.Edges))
	for _, spec := range c.Edges {
		if spec.Acyclic {
			types = append(types, model.EdgeType(spec.Name))
		}
	}
	return types
}

// Validate reports schema problems such as an unknown direction, a rule with an
// unknown severity or a derived edge pointing at an undeclared edge type.
func (c Config) Validate() error {
	if c.extendErr != nil {
		return c.extendErr
	}
	if err := validateExtend(Config{}, c); err != nil {
		return err
	}
	if c.IDWidth < 0 {
		return fmt.Errorf("id_width %d is negative: %w", c.IDWidth, model.ErrInvalidConfig)
	}
	if err := c.validateKinds(); err != nil {
		return err
	}
	if err := c.validateEdges(); err != nil {
		return err
	}
	if err := c.validateFields(); err != nil {
		return err
	}
	if err := c.validateRules(); err != nil {
		return err
	}
	if err := c.validateProjections(); err != nil {
		return err
	}
	if err := c.validateModalDepth(); err != nil {
		return err
	}
	if err := c.validatePathConstraints(); err != nil {
		return err
	}
	if err := c.validateFilename(); err != nil {
		return err
	}
	if err := c.validateSupersedeNote(); err != nil {
		return err
	}
	if err := c.validateReferences(); err != nil {
		return err
	}
	if err := c.validateStructural(); err != nil {
		return err
	}
	if err := c.validateSections(); err != nil {
		return err
	}
	return c.validateDerivedEdges()
}

func (c Config) validateStructural() error {
	for _, rule := range slices.Sorted(maps.Keys(c.Structural)) {
		want := c.Structural[rule]
		base, known := structuralSeverities[rule]
		switch {
		case !known:
			return fmt.Errorf("structural: %q is not a structural check: %w", rule, model.ErrInvalidConfig)
		case want != model.SeverityError && want != model.SeverityWarn:
			return fmt.Errorf("structural %q: unknown severity %q: %w", rule, want, model.ErrInvalidConfig)
		case want.Rank() > base.Rank():
			return fmt.Errorf("structural %q: %q cannot be lowered to %q: %w", rule, base, want, model.ErrInvalidConfig)
		}
	}
	return nil
}

func (c Config) validateReferences() error {
	if _, on := c.ReferenceSeverity(); !on && c.References.Dangling != "" && c.References.Dangling != ReferencesOff {
		return fmt.Errorf("references: unknown dangling mode %q, want %s, %s or %s: %w",
			c.References.Dangling, ReferencesOff, model.SeverityWarn, model.SeverityError, model.ErrInvalidConfig)
	}
	for _, region := range c.References.Scan {
		if region != ScanBody && region != ScanFrontmatter {
			return fmt.Errorf("references: unknown scan region %q, want %s or %s: %w",
				region, ScanBody, ScanFrontmatter, model.ErrInvalidConfig)
		}
	}
	if c.References.Pattern == "" {
		return nil
	}
	if _, err := regexp.Compile(c.References.Pattern); err != nil {
		return fmt.Errorf("references: pattern %q: %v: %w", c.References.Pattern, err, model.ErrInvalidConfig)
	}
	return nil
}

// validateKinds holds the declared kinds to what the parser can read: a named
// kind with a directory of its own and, where it declares one, an identifier
// pattern that compiles. Two kinds sharing a directory would make the kind of a
// document — and therefore its identity — depend on which one was looked at
// first, so the directories have to be distinct.
func (c Config) validateKinds() error {
	if !c.Multikind() {
		if c.ID != "" {
			if _, err := IDPattern(c.ID); err != nil {
				return fmt.Errorf("id %q: %v: %w", c.ID, err, model.ErrInvalidConfig)
			}
		}
		return c.validatePeriod("configuration", c.Period)
	}
	if c.ID != "" {
		return fmt.Errorf("id %q describes nothing beside kinds, which declare their own id patterns: %w",
			c.ID, model.ErrInvalidConfig)
	}
	// A corpus whose kinds declare their own directories has nothing for a
	// top-level dir to describe, and one written anyway — in the file or as
	// --dir — names a directory no kind would claim the documents of.
	if c.Dir != "" {
		return fmt.Errorf("dir %q describes nothing beside kinds, which declare their own directories: %w",
			c.Dir, model.ErrInvalidConfig)
	}
	if err := c.validatePeriod("configuration", c.Period); err != nil {
		return err
	}
	dirs := make(map[string]string, len(c.Kinds))
	for _, name := range c.KindNames() {
		spec := c.Kinds[name]
		switch {
		case name == "":
			return fmt.Errorf("kind without a name: %w", model.ErrInvalidConfig)
		case spec.Dir == "":
			return fmt.Errorf("kind %q without a dir: %w", name, model.ErrInvalidConfig)
		}
		dir := path.Clean(filepath.ToSlash(spec.Dir))
		if owner, taken := dirs[dir]; taken {
			return fmt.Errorf("kind %q: dir %q already holds kind %q: %w", name, spec.Dir, owner, model.ErrInvalidConfig)
		}
		dirs[dir] = name
		if err := c.validatePeriod(fmt.Sprintf("kind %q", name), spec.Period); err != nil {
			return err
		}
		if spec.ID == "" {
			continue
		}
		if _, err := IDPattern(spec.ID); err != nil {
			return fmt.Errorf("kind %q: id %q: %v: %w", name, spec.ID, err, model.ErrInvalidConfig)
		}
	}
	return nil
}

// validatePeriod holds a period declaration to what the engine can read: a key
// for at least one end of the interval, two different keys where it names both,
// and neither of them a key that already carries a relation. A period written
// empty says nothing the corpus did not already say, and one whose two ends are
// one key describes an interval of no days — both are typos rather than
// opinions, and neither would ever show its effect.
func (c Config) validatePeriod(subject string, period *PeriodSpec) error {
	if period == nil {
		return nil
	}
	switch {
	case period.From == "" && period.Until == "":
		return fmt.Errorf("%s: period names no frontmatter key, write from: or until:: %w", subject, model.ErrInvalidConfig)
	case period.From != "" && period.From == period.Until:
		return fmt.Errorf("%s: period from and until are both %q, which is an interval of no days: %w",
			subject, period.From, model.ErrInvalidConfig)
	}
	owners := c.edgeKeyOwners()
	for _, field := range period.Fields() {
		if owner, taken := owners[field]; taken {
			return fmt.Errorf("%s: period names %q, which is the frontmatter key of edge %q: %w",
				subject, field, owner, model.ErrInvalidConfig)
		}
	}
	return nil
}

// validateEdgeKinds holds an edge's endpoint constraints to the declared
// vocabulary: a kind nobody declares constrains nothing, and a constraint on a
// corpus without kinds could never be violated, so both are typos rather than
// opinions.
func (c Config) validateEdgeKinds(spec EdgeSpec) error {
	for _, side := range []struct {
		key   string
		kinds []string
	}{{"from", spec.From}, {"to", spec.To}} {
		for _, name := range side.kinds {
			if !c.Multikind() {
				return fmt.Errorf("edge %q: %s names kind %q, which the configuration does not declare: %w",
					spec.Name, side.key, name, model.ErrInvalidConfig)
			}
			if _, ok := c.Kind(name); !ok {
				return fmt.Errorf("edge %q: %s names undeclared kind %q, declare it under kinds: %w",
					spec.Name, side.key, name, model.ErrInvalidConfig)
			}
		}
	}
	return nil
}

// validateEdgeTarget holds an edge's target condition to the depth the
// vocabulary fixes. The condition is evaluated one hop away, on the document
// the edge points at, so it may say anything a rule says about a document —
// attributes, degrees, the combinators — and nothing about that document's own
// neighbours: `via` there would be a second hop, and an unbounded modal depth
// is exactly what the fixed vocabulary buys freedom from.
func (c Config) validateEdgeTarget(spec EdgeSpec) error {
	if spec.Target == nil {
		return nil
	}
	subject := fmt.Sprintf("edge %q target", spec.Name)
	if spec.Target.Empty() {
		return fmt.Errorf("%s: constrains nothing: %w", subject, model.ErrInvalidConfig)
	}
	if leaf := spec.Target.LeafOf; leaf != "" {
		if _, ok := c.Edge(model.EdgeType(leaf)); !ok {
			return fmt.Errorf("%s: leaf_of names undeclared edge type %q, declare it under edges: %w",
				subject, leaf, model.ErrInvalidConfig)
		}
	}
	for _, cond := range spec.Target.Conditions() {
		if clauses := cond.ViaClauses(); len(clauses) > 0 {
			return fmt.Errorf("%s: %s reaches a second hop, which a target condition may not: it sees the target's own attributes and edges: %w",
				subject, clauses[0].Key(), model.ErrInvalidConfig)
		}
		if err := c.validateCondition(subject, cond); err != nil {
			return err
		}
	}
	return nil
}

// validatePathConstraints holds the declared path constraints to the fragment
// the checker walks: named, distinct, comparing against exactly one of the two
// right-hand sides, and over paths of one or two declared edges. A longer path,
// a repetition or a pattern is a configuration error rather than a feature —
// see the comment on MaxPathSteps.
//
// A constraint that D1 could state as an edge's own `target:` is not rejected
// here: it holds the same way, and ADR-0004's `lint` is where preferring the
// shorter spelling belongs, as a warning about style rather than an error
// about meaning.
func (c Config) validatePathConstraints() error {
	declared := make(map[string]bool, len(c.PathConstraints))
	for _, constraint := range c.PathConstraints {
		switch {
		case constraint.Name == "":
			return fmt.Errorf("path constraint without a name: %w", model.ErrInvalidConfig)
		case declared[constraint.Name]:
			return fmt.Errorf("path constraint %q is declared twice: %w", constraint.Name, model.ErrInvalidConfig)
		}
		declared[constraint.Name] = true
		subject := fmt.Sprintf("path constraint %q", constraint.Name)
		switch {
		case constraint.Equals != "" && constraint.SubsetOf != nil:
			return fmt.Errorf("%s: equals and subset_of are alternatives, write one: %w", subject, model.ErrInvalidConfig)
		case constraint.Equals == "" && constraint.SubsetOf == nil:
			return fmt.Errorf("%s: needs equals or subset_of: %w", subject, model.ErrInvalidConfig)
		case constraint.Equals != "" && constraint.Equals != PathEqualsNone:
			return fmt.Errorf("%s: equals %q names no set, want %s or a subset_of path: %w",
				subject, constraint.Equals, PathEqualsNone, model.ErrInvalidConfig)
		}
		if err := c.validatePath(subject, "path", constraint.Path); err != nil {
			return err
		}
		if constraint.SubsetOf == nil {
			continue
		}
		if err := c.validatePath(subject, "subset_of", constraint.SubsetOf); err != nil {
			return err
		}
	}
	return nil
}

func (c Config) validatePath(subject, key string, elements []string) error {
	if len(elements) < 1 || len(elements) > MaxPathSteps {
		return fmt.Errorf("%s: %s walks %d edges, want 1 or %d: %w",
			subject, key, len(elements), MaxPathSteps, model.ErrInvalidConfig)
	}
	for _, step := range PathSteps(elements) {
		if step.Edge == "" {
			return fmt.Errorf("%s: %s step %q names no edge type: %w", subject, key, step, model.ErrInvalidConfig)
		}
		if _, ok := c.Edge(model.EdgeType(step.Edge)); !ok {
			return fmt.Errorf("%s: %s names undeclared edge type %q, declare it under edges or prefix %s to walk a declared one backwards: %w",
				subject, key, step.Edge, PathReverse, model.ErrInvalidConfig)
		}
	}
	return nil
}

func (c Config) validateEdges() error {
	declared := make(map[string]bool, len(c.Edges))
	keys := make(map[string]bool, len(c.Edges))
	for _, spec := range c.Edges {
		switch {
		case spec.Name == "":
			return fmt.Errorf("edge without a name: %w", model.ErrInvalidConfig)
		case spec.Key == "":
			return fmt.Errorf("edge %q without a frontmatter key: %w", spec.Name, model.ErrInvalidConfig)
		case spec.Key == KeyRetracts:
			return fmt.Errorf("edge %q: key %q is reserved for retractions: %w", spec.Name, spec.Key, model.ErrInvalidConfig)
		case declared[spec.Name]:
			return fmt.Errorf("edge %q is declared twice: %w", spec.Name, model.ErrInvalidConfig)
		}
		if err := validDirection(spec.Direction); err != nil {
			return fmt.Errorf("edge %q: %w", spec.Name, err)
		}
		if err := validBounds(spec); err != nil {
			return err
		}
		if err := validEdgeAttrs(spec); err != nil {
			return err
		}
		if err := c.validateEdgeKinds(spec); err != nil {
			return err
		}
		if err := c.validateEdgeTarget(spec); err != nil {
			return err
		}
		if _, on := spec.RequireMentionSeverity(); !on && spec.RequireMention != "" {
			return fmt.Errorf("edge %q: unknown require_mention %q, want %s or %s: %w",
				spec.Name, spec.RequireMention, model.SeverityWarn, model.SeverityError, model.ErrInvalidConfig)
		}
		declared[spec.Name] = true
		keys[spec.Key] = true
	}
	return c.validateInverseKeys(keys)
}

// validateInverseKeys keeps an inverse key out of every other role: a key that
// also declares edges would make one relation two contradictory things.
func (c Config) validateInverseKeys(keys map[string]bool) error {
	inverses := make(map[string]bool, len(c.Edges))
	for _, spec := range c.Edges {
		switch {
		case spec.Inverse == "":
			continue
		case spec.Inverse == KeyRetracts:
			return fmt.Errorf("edge %q: inverse key %q is reserved for retractions: %w", spec.Name, spec.Inverse, model.ErrInvalidConfig)
		case keys[spec.Inverse]:
			return fmt.Errorf("edge %q: inverse key %q already declares edges: %w", spec.Name, spec.Inverse, model.ErrInvalidConfig)
		case inverses[spec.Inverse]:
			return fmt.Errorf("edge %q: inverse key %q is already the inverse of another edge: %w", spec.Name, spec.Inverse, model.ErrInvalidConfig)
		}
		inverses[spec.Inverse] = true
	}
	return nil
}

// validateFields holds the field declarations to what the deprecation check can
// answer: a name of its own, a lifecycle written only where something is being
// retired, and a sunset the check can compare a day against.
func (c Config) validateFields() error {
	owners := c.edgeKeyOwners()
	if err := validateFieldSpecs("", c.Fields, owners); err != nil {
		return err
	}
	for _, name := range c.KindNames() {
		if err := validateFieldSpecs(fmt.Sprintf("kind %q: ", name), c.Kinds[name].Fields, owners); err != nil {
			return err
		}
	}
	return nil
}

// edgeKeyOwners names, per frontmatter key an edge declares or mirrors, the
// edge that owns it. A field declaration on such a key would give one key two
// lifecycles, and retiring it would say the relation is over without retiring
// the edge that holds it.
func (c Config) edgeKeyOwners() map[string]string {
	owners := make(map[string]string, 2*len(c.Edges))
	for _, spec := range c.Edges {
		owners[spec.Key] = spec.Name
		if spec.Inverse != "" {
			owners[spec.Inverse] = spec.Name
		}
	}
	return owners
}

func validateFieldSpecs(where string, fields map[string]FieldSpec, owners map[string]string) error {
	for _, name := range slices.Sorted(maps.Keys(fields)) {
		if name == "" {
			return fmt.Errorf("%sfield without a name: %w", where, model.ErrInvalidConfig)
		}
		if name == KeyRetracts {
			return fmt.Errorf("%sfield %q is reserved for retractions: %w", where, name, model.ErrInvalidConfig)
		}
		spec := fields[name]
		subject := fmt.Sprintf("%sfield %q", where, name)
		if owner, taken := owners[name]; taken {
			return fmt.Errorf("%s is the frontmatter key of edge %q, which carries its own lifecycle: %w",
				subject, owner, model.ErrInvalidConfig)
		}
		if spec.Since < 0 {
			return fmt.Errorf("%s: since %d is negative: %w", subject, spec.Since, model.ErrInvalidConfig)
		}
		if _, ok := spec.SunsetDate(); spec.Sunset != "" && !ok {
			return fmt.Errorf("%s: sunset %q is not a date as YYYY-MM-DD: %w", subject, spec.Sunset, model.ErrInvalidConfig)
		}
		if err := validateFieldVocabulary(subject, spec); err != nil {
			return err
		}
		if spec.Deprecated {
			continue
		}
		// The other three keys describe a retirement, so writing one without
		// deprecated: true is a declaration that says nothing and reports
		// nothing — a typo the corpus would never see the effect of.
		for _, written := range []struct {
			key     string
			written bool
		}{
			{"since", spec.Since != 0},
			{"migrate_to", spec.MigrateTo != ""},
			{"sunset", spec.Sunset != ""},
		} {
			if written.written {
				return fmt.Errorf("%s: %s describes nothing without deprecated: true: %w",
					subject, written.key, model.ErrInvalidConfig)
			}
		}
	}
	return nil
}

// validateFieldVocabulary holds the value half of a field declaration to what
// the checks can answer: a vocabulary of distinct, non-empty words, and neither
// half written about a field the corpus is retiring. A required field that is
// also deprecated would say a document must write a key it is reported for
// writing, and a vocabulary for a key on its way out constrains a value nobody
// should be writing at all.
func validateFieldVocabulary(subject string, spec FieldSpec) error {
	if spec.Type != "" && spec.Type != FieldTypeScalar && spec.Type != FieldTypeList {
		return fmt.Errorf("%s: unknown type %q, want %s or %s: %w",
			subject, spec.Type, FieldTypeScalar, FieldTypeList, model.ErrInvalidConfig)
	}
	if spec.MinItems < 0 {
		return fmt.Errorf("%s: min_items %d is negative: %w", subject, spec.MinItems, model.ErrInvalidConfig)
	}
	if spec.MinItems > 0 && spec.FieldType() != FieldTypeList {
		return fmt.Errorf("%s: min_items requires type: %s: %w", subject, FieldTypeList, model.ErrInvalidConfig)
	}
	seen := make(map[string]bool, len(spec.OneOf))
	for _, value := range spec.OneOf {
		switch {
		case value == "":
			return fmt.Errorf("%s: one_of holds an empty value: %w", subject, model.ErrInvalidConfig)
		case seen[value]:
			return fmt.Errorf("%s: one_of names %q twice: %w", subject, value, model.ErrInvalidConfig)
		}
		seen[value] = true
	}
	if !spec.Deprecated {
		return nil
	}
	for _, written := range []struct {
		key     string
		written bool
	}{
		{"type", spec.Type != ""},
		{"one_of", len(spec.OneOf) > 0},
		{"required", spec.Required},
		{"min_items", spec.MinItems > 0},
	} {
		if written.written {
			return fmt.Errorf("%s: %s describes a field the corpus keeps, not one deprecated: true retires: %w",
				subject, written.key, model.ErrInvalidConfig)
		}
	}
	return nil
}

func (c Config) validateRules() error {
	for _, rule := range c.Rules {
		if rule.Name == "" {
			return fmt.Errorf("rule without a name: %w", model.ErrInvalidConfig)
		}
		if rule.Severity != model.SeverityError && rule.Severity != model.SeverityWarn {
			return fmt.Errorf("rule %q: unknown severity %q: %w", rule.Name, rule.Severity, model.ErrInvalidConfig)
		}
		subject := fmt.Sprintf("rule %q", rule.Name)
		if err := validateRuleLint(subject, rule.Lint); err != nil {
			return err
		}
		for _, cond := range rule.When.Conditions() {
			if err := c.validateCondition(subject, cond); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateRuleLint(subject string, lint *RuleLint) error {
	if lint == nil {
		return nil
	}
	for _, token := range lint.Allow {
		if token != LintAllowSubsumed && token != LintAllowShadowed {
			return fmt.Errorf("%s: lint.allow: unknown token %q, want %s or %s: %w",
				subject, token, LintAllowSubsumed, LintAllowShadowed, model.ErrInvalidConfig)
		}
	}
	return nil
}

// validateProjections holds the projections to the shape the evaluator can
// answer: named, distinct, written one way, over declared edges, and acyclic.
func (c Config) validateProjections() error {
	declared := make(map[string]bool, len(c.Projections))
	for _, spec := range c.Projections {
		switch {
		case spec.Name == "":
			return fmt.Errorf("projection without a name: %w", model.ErrInvalidConfig)
		case declared[spec.Name]:
			return fmt.Errorf("projection %q is declared twice: %w", spec.Name, model.ErrInvalidConfig)
		case spec.Name == AttrInForce:
			// A projection shadows the attribute spelled the same way, so one of
			// this name would mask the very value the engine computes from the
			// kinds' period: declarations — and every condition reading
			// in_force would silently be reading the projection instead.
			return fmt.Errorf("projection %q is reserved: the engine computes it from the kinds' period: declarations: %w",
				spec.Name, model.ErrInvalidConfig)
		}
		declared[spec.Name] = true
		subject := fmt.Sprintf("projection %q", spec.Name)
		switch {
		case !spec.When.Empty() && len(spec.AnyOf) > 0:
			return fmt.Errorf("%s: when and any_of are alternatives, write one: %w", subject, model.ErrInvalidConfig)
		case spec.When.Empty() && len(spec.AnyOf) == 0:
			return fmt.Errorf("%s: needs a when block or any_of alternatives: %w", subject, model.ErrInvalidConfig)
		}
		for _, alt := range spec.AnyOf {
			if alt.When.Empty() {
				return fmt.Errorf("%s: alternative without a when block: %w", subject, model.ErrInvalidConfig)
			}
		}
		for _, cond := range spec.Conditions() {
			if err := c.validateCondition(subject, cond); err != nil {
				return err
			}
		}
	}
	if err := c.validateProjectionCycles(); err != nil {
		return err
	}
	// A binding that names nothing is how a configuration without projections
	// asks for the built-in definition; one that names a projection nobody
	// declared is a typo the evaluator cannot answer.
	if len(c.Projections) > 0 && c.Binding != "" && !declared[c.Binding] {
		return fmt.Errorf("binding %q is not a declared projection: %w", c.Binding, model.ErrInvalidConfig)
	}
	return nil
}

// validateProjectionCycles rejects projections that read each other in a loop.
// The dependency graph is over the specs, not the documents, so it is as small
// as the configuration and a plain depth-first walk over it terminates.
func (c Config) validateProjectionCycles() error {
	const (
		white = iota
		gray
		black
	)
	color := make(map[string]int, len(c.Projections))
	var path []string
	var visit func(spec ProjectionSpec) error
	visit = func(spec ProjectionSpec) error {
		color[spec.Name] = gray
		path = append(path, spec.Name)
		for _, key := range spec.AttrKeys() {
			next, ok := c.Projection(key)
			if !ok {
				continue
			}
			switch color[key] {
			case gray:
				// The walk may have reached the loop from outside it, so the
				// message names the loop rather than the way in.
				loop := path[slices.Index(path, key):]
				return fmt.Errorf("projection %q: reference cycle %s -> %s: %w",
					spec.Name, strings.Join(loop, " -> "), key, model.ErrInvalidConfig)
			case white:
				if err := visit(next); err != nil {
					return err
				}
			}
		}
		path = path[:len(path)-1]
		color[spec.Name] = black
		return nil
	}
	for _, spec := range c.Projections {
		if color[spec.Name] != white {
			continue
		}
		if err := visit(spec); err != nil {
			return err
		}
	}
	return nil
}

const maxModalDepth = 2

type projectionMetrics struct {
	depth  int
	hasVia bool
}

// validateModalDepth enforces the modal-depth ceiling across projections,
// rules, and edge target conditions. It assumes validateProjectionCycles has
// already established that projection dependencies are acyclic.
func (c Config) validateModalDepth() error {
	metrics := make(map[string]projectionMetrics, len(c.Projections))
	var compute func(spec ProjectionSpec) (projectionMetrics, error)
	compute = func(spec ProjectionSpec) (projectionMetrics, error) {
		if m, done := metrics[spec.Name]; done {
			return m, nil
		}
		for _, key := range spec.AttrKeys() {
			dep, ok := c.Projection(key)
			if !ok {
				continue
			}
			if _, err := compute(dep); err != nil {
				return projectionMetrics{}, err
			}
		}
		m := conditionsMetrics(spec.Conditions(), metrics)
		if m.depth > maxModalDepth {
			return projectionMetrics{}, fmt.Errorf("projection %q: modal depth %d exceeds maximum %d: %w",
				spec.Name, m.depth, maxModalDepth, model.ErrInvalidConfig)
		}
		metrics[spec.Name] = m
		return m, nil
	}
	for _, spec := range c.Projections {
		if _, err := compute(spec); err != nil {
			return err
		}
	}
	for _, rule := range c.Rules {
		m := conditionsMetrics(rule.When.Conditions(), metrics)
		if m.depth > maxModalDepth {
			return fmt.Errorf("rule %q: modal depth %d exceeds maximum %d: %w",
				rule.Name, m.depth, maxModalDepth, model.ErrInvalidConfig)
		}
	}
	for _, spec := range c.Edges {
		if spec.Target == nil {
			continue
		}
		for _, cond := range spec.Target.Conditions() {
			for _, key := range slices.Sorted(maps.Keys(cond.Attr)) {
				m, ok := metrics[key]
				if !ok {
					continue
				}
				if m.depth > 1 {
					return fmt.Errorf("edge %q target: reads projection %q with modal depth %d, exceeding maximum 1 inside target: %w",
						spec.Name, key, m.depth, model.ErrInvalidConfig)
				}
				if m.hasVia {
					return fmt.Errorf("edge %q target: reads projection %q which uses via, reaching a second hop from the target: %w",
						spec.Name, key, model.ErrInvalidConfig)
				}
			}
		}
	}
	return nil
}

func conditionsMetrics(conds []Condition, metrics map[string]projectionMetrics) projectionMetrics {
	var out projectionMetrics
	for _, cond := range conds {
		for key := range cond.Attr {
			if m, ok := metrics[key]; ok {
				out.depth = max(out.depth, m.depth)
				out.hasVia = out.hasVia || m.hasVia
			}
		}
		if len(cond.EdgeClauses()) > 0 {
			out.depth = max(out.depth, 1)
		}
		for _, clause := range cond.ViaClauses() {
			out.hasVia = true
			viaMax := 0
			for key := range clause.Attr {
				if m, ok := metrics[key]; ok {
					viaMax = max(viaMax, m.depth)
				}
			}
			out.depth = max(out.depth, 1+viaMax)
		}
	}
	return out
}

func (c Config) validateCondition(subject string, cond Condition) error {
	if cond.AnyOf != nil && len(cond.AnyOf) == 0 {
		return fmt.Errorf("%s: any_of without alternatives: %w", subject, model.ErrInvalidConfig)
	}
	if err := c.validateEdgeClauses(subject, cond); err != nil {
		return err
	}
	if err := c.validateViaClauses(subject, cond); err != nil {
		return err
	}
	return validateAttrs(subject, "", cond.Attr)
}

func (c Config) validateEdgeClauses(subject string, cond Condition) error {
	for _, clause := range cond.EdgeClauses() {
		if _, ok := c.Edge(model.EdgeType(clause.Edge)); !ok {
			return fmt.Errorf("%s: undeclared edge type %q, declare it under edges or replace rules: %w", subject, clause.Edge, model.ErrInvalidConfig)
		}
	}
	for _, written := range []struct {
		key    string
		clause EdgeCondition
	}{{"inbound", cond.Inbound}, {"outbound", cond.Outbound}} {
		if err := validateEdgeBounds(subject, written.key, written.clause); err != nil {
			return err
		}
	}
	return nil
}

// validateEdgeBounds holds a degree threshold to a window a document can land
// in: at least one edge, and at most no fewer than it asks for at least.
func validateEdgeBounds(subject, key string, clause EdgeCondition) error {
	if !clause.set() {
		return nil
	}
	if clause.Edge == "" {
		return fmt.Errorf("%s: %s without an edge type: %w", subject, key, model.ErrInvalidConfig)
	}
	atLeast, atMost := clause.bounds()
	switch {
	case atLeast < 1:
		return fmt.Errorf("%s: %s min %d is below 1, absence is not_%s: %w", subject, key, atLeast, key, model.ErrInvalidConfig)
	case clause.Max != nil && atMost < 1:
		return fmt.Errorf("%s: %s max %d is below 1, absence is not_%s: %w", subject, key, atMost, key, model.ErrInvalidConfig)
	case atMost > 0 && atLeast > atMost:
		return fmt.Errorf("%s: %s min %d is above max %d: %w", subject, key, atLeast, atMost, model.ErrInvalidConfig)
	}
	return nil
}

func (c Config) validateViaClauses(subject string, cond Condition) error {
	for _, clause := range cond.ViaClauses() {
		if clause.Edge == "" {
			return fmt.Errorf("%s: %s without an edge type: %w", subject, clause.Key(), model.ErrInvalidConfig)
		}
		if _, ok := c.Edge(model.EdgeType(clause.Edge)); !ok {
			return fmt.Errorf("%s: %s names undeclared edge type %q, declare it under edges or replace rules: %w",
				subject, clause.Key(), clause.Edge, model.ErrInvalidConfig)
		}
		if err := validateAttrs(subject, clause.Key()+" ", clause.Attr); err != nil {
			return err
		}
	}
	return nil
}

func validateAttrs(subject, where string, attrs map[string]AttrCondition) error {
	for _, key := range slices.Sorted(maps.Keys(attrs)) {
		if attrs[key].Operands() != 1 {
			return fmt.Errorf("%s: %sattribute %q needs exactly one of eq, not, contains, not_contains and subset_of: %w",
				subject, where, key, model.ErrInvalidConfig)
		}
	}
	return nil
}

func (c Config) validateDerivedEdges() error {
	for _, spec := range c.DerivedEdges {
		if spec.Field == "" {
			return fmt.Errorf("derived edge without a field: %w", model.ErrInvalidConfig)
		}
		if _, ok := c.Edge(model.EdgeType(spec.Edge)); !ok {
			return fmt.Errorf("derived edge on %q: undeclared edge type %q: %w", spec.Field, spec.Edge, model.ErrInvalidConfig)
		}
		compiled, err := regexp.Compile(spec.Pattern)
		if err != nil {
			return fmt.Errorf("derived edge on %q: pattern %q: %v: %w", spec.Field, spec.Pattern, err, model.ErrInvalidConfig)
		}
		if compiled.NumSubexp() < 1 {
			return fmt.Errorf("derived edge on %q: pattern %q captures no reference: %w", spec.Field, spec.Pattern, model.ErrInvalidConfig)
		}
		if err := validDirection(spec.Direction); err != nil {
			return fmt.Errorf("derived edge on %q: %w", spec.Field, err)
		}
	}
	return nil
}

// validEdgeAttrs holds an attribute declaration to a vocabulary the checker can
// answer: a name of its own that is not the reserved reference key, one of the
// three value types, and one_of only where the values are strings.
func validEdgeAttrs(spec EdgeSpec) error {
	for _, name := range spec.AttrNames() {
		attr := spec.Attrs[name]
		switch {
		case name == "":
			return fmt.Errorf("edge %q: attribute without a name: %w", spec.Name, model.ErrInvalidConfig)
		case name == EdgeRefKey:
			return fmt.Errorf("edge %q: attribute %q is reserved for the reference itself: %w",
				spec.Name, name, model.ErrInvalidConfig)
		case attr.Type != "" && attr.Type != AttrTypeString && attr.Type != AttrTypeNumber && attr.Type != AttrTypeDate:
			return fmt.Errorf("edge %q: attribute %q: unknown type %q, want %s, %s or %s: %w",
				spec.Name, name, attr.Type, AttrTypeString, AttrTypeNumber, AttrTypeDate, model.ErrInvalidConfig)
		case len(attr.OneOf) > 0 && attr.ValueType() != AttrTypeString:
			return fmt.Errorf("edge %q: attribute %q: one_of reads a %s, not a %s: %w",
				spec.Name, name, AttrTypeString, attr.ValueType(), model.ErrInvalidConfig)
		}
	}
	return nil
}

func validBounds(spec EdgeSpec) error {
	bounds := []struct {
		name  string
		value int
	}{
		{"max_inbound", spec.MaxInbound},
		{"max_outbound", spec.MaxOutbound},
		{"min_outbound", spec.MinOutbound},
	}
	for _, bound := range bounds {
		if bound.value < 0 {
			return fmt.Errorf("edge %q: %s %d is negative: %w", spec.Name, bound.name, bound.value, model.ErrInvalidConfig)
		}
	}
	if spec.MaxOutbound > 0 && spec.MinOutbound > spec.MaxOutbound {
		return fmt.Errorf("edge %q: min_outbound %d is above max_outbound %d: %w",
			spec.Name, spec.MinOutbound, spec.MaxOutbound, model.ErrInvalidConfig)
	}
	return nil
}

func validDirection(direction string) error {
	if direction != DirectionForward && direction != DirectionReverse {
		return fmt.Errorf("unknown direction %q: %w", direction, model.ErrInvalidConfig)
	}
	return nil
}

func (c Config) validateSections() error {
	if err := c.validateSectionsSpec("sections", c.Sections); err != nil {
		return err
	}
	for _, name := range c.KindNames() {
		if err := c.validateSectionsSpec(fmt.Sprintf("kind %q: sections", name), c.Kinds[name].Sections); err != nil {
			return err
		}
	}
	return nil
}

func (c Config) validateSectionsSpec(subject string, spec *SectionsSpec) error {
	if spec == nil {
		return nil
	}
	if spec.Level != 0 && (spec.Level < 1 || spec.Level > 6) {
		return fmt.Errorf("%s: level %d is outside 1..6: %w", subject, spec.Level, model.ErrInvalidConfig)
	}
	seen := make(map[string]bool)
	for _, entry := range spec.Required {
		if strings.TrimSpace(entry) == "" {
			return fmt.Errorf("%s: empty section name: %w", subject, model.ErrInvalidConfig)
		}
		alts := strings.Split(entry, "|")
		for _, alt := range alts {
			norm := normalizeHeadingText(alt)
			if norm == "" {
				return fmt.Errorf("%s: empty section name: %w", subject, model.ErrInvalidConfig)
			}
			if seen[norm] {
				return fmt.Errorf("%s: duplicate section name %q: %w", subject, strings.TrimSpace(alt), model.ErrInvalidConfig)
			}
			seen[norm] = true
		}
	}
	return nil
}

func normalizeHeadingText(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimRight(s, ":")
	s = strings.TrimSpace(s)
	return strings.ToLower(s)
}
