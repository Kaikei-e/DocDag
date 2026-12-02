# Architecture decision records

Twenty records stand behind the design DocDag ships. They are the reasoning;
[configuration.md](../configuration.md) and [checks.md](../checks.md) are what the binary does, so a
record is read for *why* a key exists and the reference pages for what it accepts today. The records
are written in Japanese, the language they were argued in.

Read **0001 first**: it establishes the vocabulary — kinds, edge attributes, projections, the `spec`
preset — that the other four extend. 0002 through 0005 are independent of one another and can be
read in any order, or singly, when a particular check needs an explanation. **0006** is the contract
for importing the configuration from Go: what is stable, how YAML round-trips, and which kinds
`--immutable-since` may read. **0007** through **0009** came out of one release: they make DocDag fail
when a check could not actually run, let a corpus require body sections, and stop `resolve` at a
successor that is not binding yet. **0010** establishes the agent-facing routing layer: `docdag prime`,
`context` excerpt fallbacks and path resolution, and dual-native plugins for Claude Code and
Antigravity. **0011** hardens that layer against observed agent bypasses with full-section `--section`
extraction, Go-centralized shell-probe detection (`prime --hint-command`) with opt-in strict blocking
for Claude Code `Bash`, per-target Antigravity hints, and playbook/Red-Flag agent rules. **0012**
through **0020** close the remaining soundness, ergonomics, and platform gaps: historical `--at`
snapshots (**0012**), name-keyed preset `extend:` (**0013**), single-kind `id:` shapes (**0014**),
general declared-edge writing in `docdag new` (**0015**), authoritative frontmatter `status` with
opt-in `supersede_note` (**0016**), versioned JSON everywhere with opt-in `--envelope` (**0017**),
Go-native `docdag hook` with thin shims (**0018**), truncated explicit `--section` with width-aware
token estimates (**0019**), and a Lean 4 reference model for `lint` soundness (**0020**).

Every record is **Accepted**, and the four that were implemented after acceptance carry their
departures inline rather than in a superseding record: 0002 under 実装時の注記 and 0005 under 実装時の逸脱. A
decision the implementation took differently is recorded where the decision is, because a reader who
has found the record has found the only place the difference matters.

[`../../docdag.yaml`](../../docdag.yaml) adopts the `adr` preset for this directory, requires
frontmatter, and requires the body sections every record carries (0008). The `depends-on` edges
record which decision each one rests on. CI validates the records, checks that these twenty records
are the binding set, and lints
the configuration. Run the same checks locally with `go run ./cmd/docdag validate`,
`go run ./cmd/docdag query --binding`, and `go run ./cmd/docdag lint` from the repository root.

## [0001 — the `spec` preset, without an expression language](0001-extend-docdag-with-spec-preset-without-expression-language.md)

The record that opens the series. It decides that a corpus may hold several `kinds:` of document,
each in a directory of its own and with an identity of its own; that an edge may carry attributes;
that `projections:` derive named boolean attributes and `binding:` names the one that defines what
is in force; that `fields:` declares the lifecycle of a frontmatter key against a `preset_version:`;
and that all of it ships as a second preset, `spec`, describing a normative standard as a graph.
What it declines is the obvious way to get there: no expression language, no embedded CUE or Nickel
schema, no Datalog engine — the rule vocabulary stays fixed and finite, which is what every later
record is able to reason about mechanically.

## [0002 — target conditions and path constraints](0002-target-conditions-and-path-constraints.md)

An invariant like "a conformance test enforces the current clause, not the one its successor
replaced" is about the document at the *far* end of an edge, which a one-hop rule cannot say. The
record decides two answers: `target:` on an edge spec, holding the same `when` vocabulary against
the document the edge points at and reported as the fixed error `stale_target`; and
`path_constraints:`, comparing what two composed edges reach. It declines everything that would make
those constraints a query language — regular path expressions, wildcards, paths of three steps or
more, deciding implication between constraints, and nesting `via` inside a target — because the
decidable fragment is the whole point. Its note records that the staged rollout it prescribed for
`path_constraints:` was skipped: the series shipped at once, so the demand it wanted to wait for was
never observed.

## [0003 — modality, strong permission and conflict detection](0003-modality-strong-permission-and-conflict-detection.md)

A clause that says `MAY` is indistinguishable, in a graph, from a clause the standard never wrote —
so a later `SHOULD NOT` silently overwrites the permission. The record decides that a clause holds
`modality` in the five BCP 14 keywords rather than a strength and a polarity; that a subject is a
`topic` document and `about` an edge, so two clauses can be known to speak about one thing; that a
permission standing against a prohibition is the structural finding `modality_conflict`; that an
exception is an `excepts` edge carrying a written `scope`, which suppresses the weak conflicts it
answers and is refused against a strict rule; and that RFC 2119 §5's interoperability obligation is
an `interop` edge. It declines free-choice permission semantics, any machine reading of the `scope`
prose, and guessing which of two colliding clauses is the wrong one.

## [0004 — `docdag lint`: vacuity, contradiction and silence](0004-preset-lint-vacuity-and-conflict-detection.md)

A check that never fires is either a healthy corpus or a rule that cannot fire, and nothing in the
output tells the two apart. The record decides a command that asks about the configuration in three
layers: the rules alone, expanded to disjunctive normal form and judged by set operations over the
declared finite vocabularies; the rules against the current vault; and each rule against its own
`ruleid/` and `ok/` fixtures, the pair that proves a silent rule *can* speak. It declines a general
SAT or SMT solver — the judgement closes over finite domains without one — reading any prose,
letting a lint result change what `validate` decides, and walking the whole history to find when a
rule last fired.

## [0005 — in-force periods and the as-of projection](0005-in-force-periods-and-as-of-projection.md)

"B replaces A, but B is still in trial, so A is what binds" had no vocabulary: the moment B declared
`supersedes: [A]`, A stopped binding and its status became an error. The record decides that a kind
declares a `period:` naming the two frontmatter keys its documents write their days in; that the
engine computes one virtual attribute, `in_force`, from the period and the day the run is about, so
the rule vocabulary gains no date literal and no arithmetic; that an unwritten end is derived from
the day an accepted successor begins; that `status_drift` becomes time-dependent and gains
`pending_successor` and `premature_superseded` beside it; and that `--as-of` and `--at` are
independent axes, valid time and transaction time. It declines annulment, retroactivity, any
granularity finer than a day, timezones, an Allen-relation vocabulary for comparing intervals, and
scanning history for the moment a document stopped binding. Its deviation section records five
places the implementation differs, the largest being that only the JSON reports always carry `as_of`
— a text report carries the day only where some kind declares a period, because changing the first
line of every text report would break every golden file and problem matcher that reads it.

## [0006 — public `config`, YAML round-trip and append-only kinds](0006-public-config-yaml-roundtrip-and-append-only.md)

A vault configuration is the same contract whether a person writes `docdag.yaml` or a Go program
assembles a `Config` and marshals it. The record moves `config` and `model` out of `internal/`,
names what is stable (field names and YAML tags, the presets, `Load` / `Merge` / `Validate`,
severities, and the fields of a `Finding` that `lint.Check` returns), requires a deterministic YAML
round trip including the scalar form of an `EdgeCondition`, and lets `--immutable-since` read a
multi-kind corpus only under kinds that declare `append_only: true`. It declines embedding the wide
`internal/lint` surface, duplicating `Severity` into `config`, and treating `Resolve` as the
stable validation entry.

## [0007 — fail closed when enforcement cannot run](0007-fail-closed-when-enforcement-cannot-run.md)

This repository's own CI once passed `validate` with `OK: 0 docs`: `dir:` named `docs/ADR` while the
records were still in `docs/adr`. The record lists every path where exit 0 meant "nothing was checked"
rather than "the check passed", and closes each one. An empty corpus exits 3. `docdag.yaml` is
decoded strictly. An explicit `dir:` must exist with its on-disk case. A stray Markdown file is
reported as `unmanaged_file` instead of being dropped. The Claude Code hook blocks on an unexpected
docdag failure. Every built-in rule must have a fixture that makes it fire. It declines an opt-in
`--strict`, warn-level empty corpora, and per-document suppression.

## [0008 — body sections, opt-in](0008-opt-in-body-sections.md)

Before this record, the body was read by exactly one check, dangling references. The record decides
a declarative `sections:` block, at the top level or per kind. It lists required headings, where `|`
separates alternatives that absorb MADR, Nygard and in-corpus variation. It can also fix the heading
level and order and limit the check to some statuses. Violations are reported as `missing_section` and
`section_order`. No preset enables it. It declines checking prose against frontmatter, heading
regular expressions, and judging whether a section is empty.

## [0009 — `resolve` stops at non-binding successors](0009-resolve-stops-at-non-binding-successors.md)

0005 made `resolve` agree with `--binding` only where a kind declares a period. Elsewhere, a
`proposed` successor was reported as the current record. The record makes the walk follow only an
accepted successor that is in force, and report the rest as pending. It declines a warning-only
answer and an opt-in flag. It notes as open work that the condition is not yet shared with the
`binding:` projection.

## [0010 — agent routing, `docdag prime`, and dual-native plugins](0010-agent-routing-prime-and-dual-native-plugins.md)

Coding agents fell back to `Read`/`Glob`/`Grep` instead of `docdag context` because the on-demand
skill did not always fire, `SessionStart` gave no command routing, Antigravity had no native plugin
or hook contract, and `context` returned empty excerpts for non-English headings, H3-split sections,
and H1-only `spec` clauses. The record adds `docdag prime` (including `--if-present` and `--hint`),
backwards-compatible `context` excerpt fallbacks and path reference resolution, non-blocking read
advisory hooks, and dual-native plugin support for Claude Code and Antigravity. It declines adding
an MCP server, blocking `Read`/`Glob`, or introducing a new `docdag.yaml` key for context sections.

## [0011 — full-section `--section`, shell-probe hooks, and agent playbooks](0011-context-full-section-shell-probe-hooks-and-agent-playbooks.md)

Real-world usage on large ADR corpora showed agents still slipping back to shell `grep`/`sed`/`cat`/
`head`, skipping pre-work grounding, and adding `depends-on` edges from titles alone — and auditing
`brief.Section` confirmed that explicit `--section` truncated after the first paragraph before tables.
The record upgrades explicit `--section` to return the full section (tables, lists, subheadings, code
blocks) for `<ref>` while keeping neighbours concise and JSON `schema_version: 2` unchanged; adds
`docdag prime --hint-command` in Go and `--section` / linking guidance in `prime`; extends Claude Code
`PreToolUse` to `Bash` (advisory by default, opt-in `DOCDAG_HOOK_STRICT=1` deny) and Antigravity
`PostToolUse` to `run_command` with per-target deduplication; and restructures `SKILL.md` and
`rules/AGENTS.md` around ordered playbooks, read-before-linking gates, worker briefs, and Red Flags.

## [0012 — `--at` evaluates the revision's own snapshot](0012-at-rev-evaluates-the-revision-snapshot.md)

Evaluating `--at <rev>` previously leaked working-tree state and `HEAD` through four paths: `brief`
and `CheckSections` re-read `n.Path` from disk, `CheckUnmanaged` scanned the working tree, `loadCorpus`
read working-tree `docdag.yaml`, and `asOfCommitted` defaulted to `HEAD`'s committer date. The record
decides that `--at <rev>` evaluates `<rev>`'s own snapshot alone—keeping parsed body and start line on
`model.Node`, scanning the checked-out temporary tree for unmanaged files, resolving `<rev>:docdag.yaml`
unless `--config` is explicit (falling back to working-tree config with a stderr note when absent and
failing closed with exit 3 when invalid), and defaulting `as-of` to `<rev>`'s committer date—while
keeping `docdag diff` comparing both sides under the target configuration. It declines keeping
working-tree `docdag.yaml`, retaining temp-tree paths on `model.Node` to re-read from disk, and
exiting 3 when a pre-DocDag revision has no `docdag.yaml`.

## [0013 — name-keyed `extend:` on presets](0013-extend-presets-by-name.md)

Top-level collection keys in `docdag.yaml` replace inherited preset lists wholesale, forcing a corpus
that adds a single rule or edge to copy and freeze the entire preset definition. The record decides a
top-level `extend:` block that adds or whole-replaces entries by name across seven keys (`edges`,
`rules`, `projections`, `path_constraints`, `fields`, `kinds`, `structural`, excluding nameless
`derived_edges`), applies preset → top-level → `extend:`, rejects mixing top-level and `extend:` on
the same key or duplicate names with exit 3, preserves `extend:` across YAML round-trips, and maps
`docdag lint` findings for extended entries to their `docdag.yaml` lines while keeping `<preset:...>`
for untouched entries. It declines changing top-level keys to name-keyed merges, introducing JSON
Patch or strategic-merge/deletion directives, and adding per-collection `*_add:` keys.

## [0014 — single-kind `id:` shape](0014-single-kind-id-shape.md)

Custom identifier patterns were available only under `kinds.<k>.id`, leaving single-kind corpora with
non-numeric IDs (such as `RFC-001` or `ADR-2025-01`) restricted to `ADRNormalizer` unless they
adopted single-entry `kinds:` scaffolding. The record decides a top-level `id:` key for single-kind
corpora using the same anchored Go RE2 pattern (`PatternNormalizer`), rejects combining `id:` with
`kinds:` or an explicit `id_width:` (exit 3), extracts IDs from frontmatter `id:` or the filename
stem, and requires `--id` (without `--kind`) in `docdag new` writing `<id>.md`, leaving corpora
without `id:` unchanged. It declines forcing non-numeric single-kind corpora onto `kinds:`, adding
`id_prefix:` alongside `id_width:`, and introducing glob patterns as a second pattern language.

## [0015 — `docdag new` writes any declared edge (`--edge`, `--edge-attr`, `--retract`)](0015-new-writes-any-declared-edge.md)

`docdag new` hardcoded `--supersedes` and `--depends-on`, failed unconditionally on edges with
required attributes such as `spec`'s `supersedes.attrs.reason` (misclassifying the failure as exit 3),
and could not author `retracts:`. The record decides repeatable `--edge <type>=<ref>` (keeping
`--supersedes`/`--depends-on` as shorthands and rewriting predecessors only when the new record starts
binding per 0009), `--edge-attr` (`<type>.<key>=<value>` and `<type>@<ref>.<key>=<value>`) validated
against `EdgeAttrSpec.Accepts`, and `--retract <from>,<edge>,<to>`, classifying caller input errors as
exit 2 with deterministic output ordering. It declines generating dynamic per-edge CLI flags,
accepting unvalidated raw YAML on stdin, and keeping only the two ADR edge flags.

## [0016 — frontmatter `status` is authoritative, opt-in `supersede_note`](0016-frontmatter-status-is-authoritative.md)

Under `--immutable-since`, superseding a record updates frontmatter `status:` while leaving body
`## Status` prose frozen as `Accepted`. The record decides that frontmatter `status:` is the sole
authoritative lifecycle state and DocDag never parses or edits body prose; it adds an opt-in
top-level `supersede_note:` string (expanding `{id}` and `{date}` only) appended as a trailing body
line when `docdag new` rewrites a predecessor under 0009—preserving LF/CRLF and remaining compatible
with `--immutable-since` and `sections:`—and surfaces the same note in `status_drift`'s `fix:` hint
when configured. It declines editing `## Status` in place, shipping a default note enabled out of the
box, and requiring a new body heading such as `## Supersession History`.

## [0017 — versioned JSON everywhere, opt-in `--envelope`, Go API unchanged](0017-versioned-json-everywhere.md)

Six object-shaped CLI JSON outputs lacked `schema_version` (and some omitted `preset_version`/`at`),
while `query` and `resolve` emitted bare JSON arrays with no place for version or temporal headers.
The record fixes the machine contract on CLI `--format json` without expanding the public Go API
beyond 0006 (`config`, `model`, `lint.Check`), adds `schema_version` and applicable metadata headers
additively to `stats`, `stats --fields`, `export --format json`, `new`, `new --fixture`, and
`prime --hint`/`--hint-command`, moves `resolve` JSON encoding into `internal/render`, and keeps
`query`/`resolve` bare arrays by default while offering opt-in `--envelope` (valid only with
`--format json`, wrapping `results` in a versioned object until 1.0). It declines switching
`query`/`resolve` defaults immediately, promoting `internal/parse`/`graph`/`brief` into public Go
packages, and adding an environment variable to toggle the JSON shape.

## [0018 — hook logic in `docdag hook`](0018-hook-logic-in-docdag-hook.md)

The six POSIX hook scripts duplicated `has_corpus` discovery and `prime` AWK fallbacks, hard-required
`jq` (blocking Windows and spawning up to six `jq` processes per Antigravity tool call), diverged on
relative `docdag.yaml` matching, missed nested monorepo corpora, and lacked Claude Code per-target
deduplication. The record moves all hook payload handling, upward `docdag.yaml` discovery, base-name
config matching, and per-session/target hint deduplication into `docdag hook claude ...` and
`docdag hook agy ...` (sharing Go discovery and managed-path predicates and running behaviour tests
across all OSes in `cmd/hook_test.go`), reducing `scripts/*.sh` to thin POSIX shims while keeping
`hooks.json` paths unchanged. It declines patching the scripts via a shared `lib.sh` (keeping `jq`
and shell/Go drift) and invoking `docdag` directly from `hooks.json` (turning a missing binary into a
hook error instead of a non-blocking notice).

## [0019 — explicit `--section` truncated not dropped, width-aware token estimate](0019-explicit-section-is-truncated-not-dropped.md)

Under 0011, an explicit `--section` whose full text exceeded the 2000-token default budget was
emptied whole by `applyBudget` with no `--budget 0` hint in the footer, and the UTF-8 byte-based
`tokens(s)` charged Japanese prose roughly 3x per character. The record ensures an explicit
`--section` on `<ref>` is never dropped—degrading neighbours first, truncating at a line (or rune)
boundary with a `--budget 0` marker, and adding an additive `truncated: true` field under
`schema_version: 2`—suggests `--budget 0` in text and Markdown budget footers, and replaces byte
counting with a rune-width estimate (narrow = 1 unit, wide CJK/fullwidth = 2 units,
`ceil(units/4)`), leaving non-explicit calls unchanged. It declines raising the default budget,
embedding a model-specific tokenizer, or ignoring `--budget`.

## [0020 — Lean 4 reference model for `lint` soundness](0020-lean-reference-model-for-lint-soundness.md)

Auditing `internal/lint` exposed an unreachable `contains` branch from literal sort order,
`unfirable_rule` reported on truncated DNF without checking `complete`, case-folding divergence from
runtime `matchAttr`, and an unsound proposal to mark disjoint `subset_of` clauses contradictory even
though an empty list satisfies every `subset_of`. The record introduces a dependency-free core Lean 4
reference model in `formal/` over `eq`/`not`/`contains`/`not_contains`/`subset_of` (including missing
keys, empty lists, and case folding), proves UNSAT soundness and the empty-list witness, checks in
deterministic JSON test vectors (`internal/lint/testdata/formal/vectors.json`) replayed against both
the runtime evaluator and `lint` in `go test`, and adds a path-filtered CI job verifying `lake build`
and vector freshness without altering the shipped binary. It declines Go fuzzing alone, Mathlib,
bounded TLA+/Alloy checking, direct Go verification with Gobra, and formalizing graph traversal,
periods, YAML parsing, or binding resolution.
