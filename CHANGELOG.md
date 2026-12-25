# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.10.0] - 2026-12-26

v0.10.0 stops a document template from silently dropping what `docdag new` was asked to write. A
`template:` is free text, so one that never wrote `{{ .EdgeBlock }}` used to lose a requested
`--supersedes` or `--depends-on` and still exit `0`; the rendered document is now read back before
anything is written, and one that lost an edge is refused. `docdag query` answers without a
reference. Three behaviours change (see **Changed**), and the first can turn a run that used to
exit `0` into exit `3`: a corpus whose own `template:` predates this release should be tried once
with `docdag new "Probe" --depends-on <ref> --dry-run`, which names any field the template lacks.
No configuration key changes, and there are no new dependencies.

### Added

- `{{ .TitleBlock }}` in a document template writes the `title:` line, quoted where YAML needs it.
  [docs/configuration.md](docs/configuration.md#template-fields) now lists every field a `template:`
  may carry, with a complete example.

### Changed

- **`docdag new` reads the document back before it writes it.** A `template:` that drops a requested
  edge, edge attribute, retraction or the identifier now fails with exit `3`, writes nothing and
  rewrites no predecessor; so does one whose status differs from the opening status when the request
  supersedes something, and one whose frontmatter does not parse or misreads the title. The message
  names the template, what was lost and the field to add. A lost title, date or (without a
  supersession) status is a `warning:` on stderr and the document is still written. `--dry-run`
  reports and exits the same way. Until now all of these exited `0`.
- `docdag new` refuses a title whose file name no command would read as a document, such as a
  Japanese title under the default `{id}-{slug}.md`: exit `2`, or exit `3` where the `filename:`
  template can name no document at all. `filename: "{id}.md"` takes any title.
- `docdag query` without a reference answers as `docdag query --binding` instead of exiting `2`.
  `--ancestors`, `--descendants`, `--edge` and `--include-refs` still need a reference.

### Fixed

- A title holding `: ` or ` #`, or opening with `[`, `-`, a quote or another YAML indicator, is
  quoted by every built-in template instead of producing `invalid_frontmatter` or a truncated title.
- The built-in single-kind template writes the opening status under the configured `status_field:`
  rather than always under `status:`.
- The README tour and [docs/agents.md](docs/agents.md) describe what `docdag new --supersedes` has done
  since v0.9.0: a record that opens `proposed` leaves the one it replaces untouched until it is
  accepted.

## [0.9.0] - 2026-12-02

v0.9.0 closes the gaps a strategy review of DocDag found up to its second chapter. `--at <rev>`
now evaluates the revision's own snapshot instead of mixing in working-tree bodies, configuration
and dates; presets can be extended entry by entry; `docdag new` writes every declared edge; every
JSON output is versioned; hook logic moves from shell and `jq` into `docdag hook`; and `docdag lint`
is checked against a Lean 4 reference model whose proofs show its contradiction reports are sound.
ADRs 0011–0020 record the decisions. Three behaviours change (see **Changed**): `resolve` follows
the configured binding definition, `--at` uses the revision's configuration and committer date, and
`docdag new` leaves predecessors alone when the new record opens non-binding. The release binary
gains no new dependencies; the Lean project under `formal/` is used only by tests and CI.

### Added

- **Full-section extraction for `docdag context --section <heading>` (ADR 0011):** When `--section`
  is explicitly passed, `<ref>` receives the full matched H2/H3 section (`FullSection` — multiple
  paragraphs, Markdown tables, bullet lists, child subheadings, and fenced code blocks up to the
  next same-or-higher heading) while neighbour entries keep their first paragraph.
- **Shell-probe guidance and strict opt-in (ADR 0011):** `docdag prime` adds `--section` guidance,
  shell-avoidance and read-before-linking lines, and `--hint-command <shell-cmd>` (config-only,
  mutually exclusive with `--hint`, exit `2` on conflict) for shell inspection pipelines (`grep`,
  `rg`, `sed`, `head`, `awk`, `cat`, `ls`, `find`, `for` loops, `cd`); Claude Code `PreToolUse`
  now matches `Read|Glob|Grep|Bash` with opt-in `DOCDAG_HOOK_STRICT=1` to deny raw `Bash` reads
  while keeping `Read`/`Glob`/`Grep` advisory; Antigravity `PostToolUse` now covers `run_command`
  with per-target deduplication.
- **Agent playbooks and anti-rationalization gates (ADR 0011):** `skills/docdag/SKILL.md` adds
  ordered Playbooks (pre-implementation/delegation grounding and mandatory read-before-linking
  `docdag context <id>` gates) plus a Red Flags table; `rules/AGENTS.md` and `docs/agents.md` add
  matching guidance and instructions for project-local writer skills.
- **Partial preset extension via `extend:` (ADR 0013):** Top-level `extend:` block overlays named
  entries onto `edges`, `rules`, `projections`, `path_constraints` (by `name`) and `fields`,
  `kinds`, `structural` (by key) without replacing whole preset collections, preserving `extend:`
  on YAML round-trip and locating entries in `docdag.yaml` under `docdag lint`.
- **Single-kind `id:` pattern (ADR 0014):** Top-level `id:` declares an anchored Go RE2 pattern
  for single-kind corpora (sharing syntax and `<id>.md` / frontmatter `id:` identity rules with
  `kinds.<k>.id`; mutually exclusive with `kinds:` and explicit `id_width:`, exit `3`), requiring
  `--id` on `docdag new` (exit `2` if omitted).
- **Generic edges, edge attributes, retractions, and section skeletons in `docdag new` (ADR 0015):**
  Added repeatable `--edge <type>=<ref>`, `--edge-attr <type>.<key>=<value>` /
  `<type>@<ref>.<key>=<value>`, and `--retract <from>,<edge>,<to>` with deterministic YAML output
  order and exit-`2` validation for invalid creation inputs; when no custom `template:` is set and
  `sections.required` is declared, `new` appends empty required-section headings in declared order.
- **Optional `supersede_note:` on predecessor rewrites (ADR 0016):** Top-level `supersede_note:`
  string (supporting `{id}` and `{date}` placeholders; exit `3` on invalid braces or placeholders)
  is appended after a blank line at the end of a predecessor's body when `docdag new` rewrites its
  status to `superseded`, preserving LF/CRLF line endings.
- **Versioned JSON everywhere and `--envelope` on `query`/`resolve` (ADR 0017):** Added
  `schema_version: 1` (plus `preset_version`, `as_of`, and `at` where evaluated) to `stats`,
  `stats --fields`, `export --format json`, `new`, `new --fixture`, and `prime --hint` /
  `--hint-command`; added opt-in `--envelope` on `query --format json` and `resolve --format json`
  wrapping records in `{"schema_version": 1, ..., "results": [...]}` (exit `2` on non-JSON
  formats).
- **In-process `docdag hook` subcommand and thin shims (ADR 0018):** Added `docdag hook claude
  <session-start|pre-tool-use|post-tool-use>` and `docdag hook agy <session-start|post-tool-use|
  post-invocation>` reading stdin JSON directly in Go, shrinking `scripts/*.sh` to thin POSIX shims
  with no `jq` dependency, discovering the nearest `docdag.yaml` up to the enclosing git repository
  root for nested corpora, and adding per-session/per-target deduplication to Claude `PreToolUse`
  hints (except strict denials).
- **Truncation marker and `truncated` flag on `context --section` (ADR 0019):** Explicit
  `--section` truncation appends `[truncated to fit --budget N; pass --budget 0 for full section]`,
  sets `"truncated": true` on JSON `brief.Entry`, and adds a `--budget 0` hint to text and
  Markdown budget footers.
- **Lean 4 reference model and formal CI workflow (ADR 0020):** Added dependency-free Lean 4
  soundness proofs (`formal/`), committed deterministic test vectors
  (`internal/lint/testdata/formal/vectors.json`) replayed by `go test`, and `.github/workflows/formal.yml`
  (`lean-formal`) running on `formal/**`, `internal/lint/**`, `internal/graph/check.go`, and
  `model/model.go` changes.
- **Per-rule lint suppressions and new static lint checks (ADR 0004 / ADR 0001):** Added
  `rules[].lint.allow` (`subsumed`, `shadowed`), `field_case_mismatch` (`warn`, Layer 1) for
  case-only `one_of` matches in conditions, `unsatisfiable_condition` checks for invalid
  `sections.when.status` and disjoint two-step `path_constraints` kinds, and `Config.Validate`
  enforcement of the depth-2 modal ceiling and `target:` projection restrictions (`depth > 1` or
  `hasVia`).
- **Attribute-change diffs, period-aware structural checks, and statusless append-only kinds:**
  `docdag diff` now reports `edges.changed` (`~ <type> <from> -> <to>: ...` in text/github,
  `edges.changed` in JSON) for attribute edits on shared typed edges; `CheckCycles`,
  `CheckCardinality`, `CheckExceptsStrict`, `CheckDerived`, and `leaf_of:` (checking periods on
  either endpoint) now honour `period:` force; and `validate --immutable-since` treats committed
  records of statusless `append_only: true` kinds (`conform`, `measure` in `preset: spec`) as
  closed.

### Changed

- **Behaviour change — `docdag resolve` walks through non-binding intermediaries that lead to a
  binding successor (ADR 0009):** `resolve` now evaluates the configured `binding:` projection and
  traverses through non-binding intermediaries (e.g. `superseded`) that lead to a binding
  successor, while never stepping past a binding record through a non-binding successor and still
  stopping before non-binding successors that do not lead to a binding one.
- **Behaviour change — `validate --at <rev>` (and all `--at` commands) evaluates `<rev>`'s own
  snapshot (ADR 0012):** Without `--config`, `--at <rev>` resolves `<rev>:docdag.yaml` (falling back
  to working-tree config with a stderr note if absent), reads document bodies and `sections:` /
  `unmanaged_file` from `<rev>`'s checked-out tree instead of the working tree, and defaults
  `--as-of` on `validate --at <rev>` and `lint --corpus --at <rev>` to `<rev>`'s committer date
  rather than `HEAD`'s. (`docdag diff` continues to evaluate both sides under the target config.)
- **Behaviour change — `docdag new` no longer rewrites predecessors for a non-binding opening
  status (ADR 0015 / ADR 0009):** `docdag new --supersedes` / `--edge supersedes=...` leaves
  predecessors untouched (`rewrites: []` under `--dry-run`) when the new document opens non-binding
  (e.g. `proposed`), rewriting predecessors to `status: superseded` only when opening in a binding
  status. Invalid creation inputs (`--edge`, `--edge-attr`, `--retract`, missing single-kind
  `--id`) now exit `2` instead of `3`.
- **Behaviour change — `docdag context --section` is never dropped and tokens are width-aware (ADR
  0019):** Explicit `--section` drops neighbour excerpts first and truncates `<ref>` at a line (or
  rune) boundary rather than dropping it when over `--budget`; token estimation counts narrow runes
  as `1` width unit and wide/CJK runes as `2` units (`ceil(units / 4)`), reducing `budget.used` on
  CJK corpora.
- **Frontmatter status authority and hook shim fallback (ADR 0016 / ADR 0018):** Documented that
  frontmatter `status:` is the single authoritative status and prose `## Status` sections are never
  edited by DocDag; hook shims in `scripts/*.sh` now print an upgrade notice and exit `0` when an
  older `docdag` lacks `hook`.

### Fixed

- **Soundness fixes in `docdag lint` Layer 1 (ADR 0020):** Checked non-`eq` attribute
  contradictions (`contains` vs `eq`/`subset_of`/`not`, `subset_of` vs `subset_of`, `not:
  {subset_of: ...}`, and `via` `contains`/`subset_of`/`kind`) regardless of DNF sort order and
  gated `subset_of` / `contains` contradictions on scalar or guaranteed-non-empty keys (`min_items
  >= 1`) so empty lists `[]` never trigger false UNSAT errors; skipped `unfirable_rule`,
  `unsatisfiable_projection`, and truncated-branch `unsatisfiable_condition` when DNF expansion
  truncates (`maxConjuncts` / `maxDepth`); and used case-folding (`strings.EqualFold`) in literal
  contradiction matching to align with runtime evaluation.
- **Context formatting, hook basename matching, `unused_status`, and Markdown reference links
  (ADR 0011 / ADR 0018):** `render.ContextText` no longer emits trailing spaces on blank lines in
  indented sections; Claude `PostToolUse` now matches bare relative `"docdag.yaml"` edits by
  basename; `unused_status` now recognizes `sections.when.status` as a reader; and reference-layer
  Markdown links to patterned kinds normalize via their filename stem.

## [0.8.0] - 2026-11-26

v0.8.0 makes coding agents — both Claude Code and Antigravity (`agy`) — actually reach for DocDag
instead of falling back to `Read`, `Glob`, and `Grep` over ADR and specification directories.
Empirical testing against this repository and the `spec` vault surfaced four gaps: an on-demand
skill alone did not always trigger while `SessionStart` gave no command routing; Antigravity had no
native plugin manifest, rules, or hook contract; `docdag context` returned empty excerpts on
non-English headings (`## 決定`), H3-split sections (`### D1.`), and H1-only `spec` clauses, and
rejected file paths under `PatternNormalizer`; and CLI `--help` output and errors lacked examples
and next-step hints. ADR 0010 records the design. There are no breaking changes and no new
dependencies.

### Added

- `docdag prime` prints a compact, corpus-adaptive brief for coding agents (~10–14 lines in text,
  or versioned JSON with `schema_version: 1` under `--format json`) summarizing validation health,
  managed directories or kinds, declared edges/fields/required sections, and tailored commands with
  a real sample reference. It exits `0` whenever the corpus loads (even when validation reports
  errors, printing `docdag validate: FAILED: …` at the top) and fails closed with exit `3` on
  invalid configuration or an empty corpus.
  - `--if-present` exits `0` silently when no corpus is discovered (`ErrNoDocuments`) while keeping
    broken `docdag.yaml` and empty configured directories fail-closed (exit `3`).
  - `--hint <path>` resolves configuration only (without parsing documents) and emits a 1–2 line
    command tip when `<path>` or a glob touches a managed directory, ignoring repository root `.`
    and conventional exempt files (`README.md`, `index.md`, `template.md`, `_`/`.` prefixes).
- Claude Code `PreToolUse` advisory hook (`scripts/docdag-pre-read.sh`, matcher `Read|Glob|Grep`)
  injects non-blocking `hookSpecificOutput.additionalContext` (omitting `permissionDecision`) via
  `docdag prime --if-present --hint` when reading, globbing, or grepping managed paths.
- Native Antigravity (`agy`) plugin support alongside `.claude-plugin/`:
  `.antigravity-plugin/plugin.json`, root `hooks.json` (`SessionStart`, `PostToolUse`,
  `PostInvocation`), always-on `rules/AGENTS.md`, and `scripts/agy-session-start.sh`,
  `scripts/agy-post-tool.sh`, and `scripts/agy-post-invocation.sh` (validating edits and queuing a
  one-time per-conversation read hint drained via `PostInvocation` `injectSteps`).
- Managed file-path resolution in `normalize`: `docdag context`, `docdag resolve`, and
  `docdag query` now accept relative or absolute paths to managed documents in both single-kind and
  multi-kind (`preset: spec`) corpora.
- Executable `Example:` blocks and workflow guidance across `--help` for root and all subcommands,
  plus actionable hints on `unknown edge type` (listing allowed edge names) and `unknown document` /
  `unrecognized reference` errors.

### Changed

- `docdag context` excerpt extraction when `--section` is omitted now falls back cleanly after
  `Decision` (`Decision Outcome` preferred): localized decision/summary headings (`決定`, `結論`,
  `Summary`, `概要`), child subheadings (such as `### D1.` immediately under `## 決定`), the opening
  body paragraph for H1-only documents such as `spec` clauses, and finally the first substantive
  non-metadata section. Explicit `--section <heading>` remains strict with no fallback.
- `scripts/docdag-session-start.sh` now runs `docdag prime` when a corpus marker is present
  (falling back to the legacy `docdag validate` summary on older `docdag` binaries that lack
  `prime`, and preserving exit-3 notices on empty well-known ADR directories or broken config).
- `skills/docdag/SKILL.md` is restructured with an inverted-pyramid layout, stronger trigger
  `description`, top-level command routing table using `--fields id,title,status`, and coverage of
  `docdag prime`, file-path refs, and Antigravity support.

### Fixed

- `brief.Section` no longer returns an empty excerpt when a matched H2 section is immediately
  followed by a deeper child subheading (`### ...`), while continuing to treat a sibling heading
  (`## ...`) as an empty section.

## [0.7.0] - 2026-11-17

v0.7.0 comes out of an audit of a 1009-record ADR corpus in which every structural check passed
and the graph was still wrong: a bulk edit had added `supersedes` entries to an accepted record,
two of them to unrelated records still in force, which then dropped out of the binding set, and
under `--immutable-since` nothing could put them back. The release adds a way to correct a frozen
record with a record (`retracts:`), a way to see such a change before it merges
(`docdag diff <rev>`, with the binding-set delta), two opt-in edge options (`appendable` and
`require_mention`), list-typed declared fields, and a Claude Code hook that validates every
managed document rather than only ADR directories. It is a breaking release in three places: the
`adr` preset's `status_drift` now waits for an accepted successor, and its binding set
(`accepted_unsuperseded`) now agrees with `resolve` (preset revision 3), and `retracts` is a
reserved frontmatter key; see Changed. There are no new dependencies.

### Added

- Built-in `retracts:` frontmatter key lets a record withdraw an existing typed edge (`from`, `edge`, `to`) without editing frozen records. Retractions take effect once the declaring record has status `accepted` or `superseded`, remove both structured and derived edges from the built graph, exempt retracted pairs from `inverse_mismatch`, and appear on involved documents in `docdag context` (an unprefixed `retracted` group in text and `## Retracted` in Markdown with `<edge> <from> -> <to> (by <by>)` lines, and a `retracted` array of `{"edge", "from", "to", "by"}` objects in JSON).
- New structural rule `invalid_retraction` (error by default; configurable under `structural:`) checks every `retracts:` entry regardless of the declaring record's status, reporting non-list `retracts:` values, malformed entries, unknown edges, unresolved endpoints, and non-existent target edges.
- `docdag diff <rev>` compares the typed graph built at `<rev>` against the working tree (or `--at <rev>`) under the current configuration, reporting typed edges added and removed (including edges voided by effective `retracts:` entries), status transitions on shared documents, documents added and removed with their status, and the binding-set delta under `--as-of` (defaulting to today). It supports `--format text|json|github` and exits `0` whenever the comparison completes, or `3` with the same diagnostics as `query --at` when git or either corpus fails.
- Declared `edges:` entries now support `appendable: true` (default `false`; unset in built-in presets), letting frozen documents under `--immutable-since` add that frontmatter key or append new entries to it while still rejecting removals or attribute edits.
- Declared `edges:` entries now support `require_mention: warn | error` (disabled when omitted), reporting `unmentioned_edge` when an edge target declared in frontmatter is not referenced in the declaring document's body.
- Declared `fields:` entries now support `type: list` alongside the default `scalar`, `min_items: N` on list fields (`missing_field` when a written list holds fewer than `N` items), and `one_of:` per item on list fields (`unknown_field_value` per offending item). Writing a YAML mapping under a list field reports `missing_field`.
- `validate --if-managed` (requires `--touching`) resolves the configuration without parsing any document and exits 0 silently when no corpus is discovered or no `--touching` path sits in a resolved document directory, so a caller can hand it any edited Markdown file.

### Changed

- `ADRPresetVersion` goes from `1` (v0.6.0) to `3`. Revision 2 is the `status_drift` change and revision 3 the binding change below; both ship together in this release, so no released build reports revision 2.
- **Breaking change: `adr` preset `status_drift` waits for an agreed successor.** The `adr` preset rule `status_drift` now requires an `accepted` or `superseded` successor (`via_inbound` over `supersedes`), so a `proposed` or `withdrawn` successor no longer triggers `status_drift` on its predecessor, aligning `validate` with `resolve` (ADR 0009). `status_field:` overrides now retarget `via`, `via_inbound`, `any_of`, and `not` rule clauses as well. Because `rules:` in `docdag.yaml` replaces the preset's rule list rather than merging by rule name, corpora restoring the previous `status_drift` behaviour must declare both `adr` rules:

  ```yaml
  rules:
    - name: status_drift
      severity: error
      when: {inbound: supersedes, attr: {status: {not: superseded}}}
      message: "has inbound supersedes but status is not superseded"
    - name: superseded_orphan
      severity: warn
      when: {not_inbound: supersedes, attr: {status: {eq: superseded}}}
      message: "status is superseded but no document supersedes it"
  ```

- **Breaking change: `adr` preset binding (`accepted_unsuperseded`) agrees with `resolve`.** `query --binding`, `stats`, and `context` now keep an `accepted` record when its `supersedes` successors are only `proposed`, `withdrawn`, or not yet in force (`period:`), and drop any record outside its own `in_force` period, matching `docdag resolve` (ADR 0009). The `adr` preset's `accepted_unsuperseded` projection now requires `status: accepted` and `in_force: "true"` on the record, and `not.any_of` over two `via_inbound` `supersedes` clauses (`status: accepted` with `in_force: "true"`, or `status: superseded`), and configurations without `projections:` or `binding:` now fall back on this same definition. Because `projections:` in `docdag.yaml` replaces the preset's list rather than merging by projection name, corpora restoring the previous `accepted_unsuperseded` definition must declare it under `projections:`:

  ```yaml
  projections:
    - name: accepted_unsuperseded
      when:
        not_inbound: supersedes
        attr:
          status: { eq: accepted }
  ```

- **Breaking change: `retracts` is a reserved frontmatter key.** Configurations declaring an edge `key`, `inverse`, or `fields:` entry named `retracts` are rejected at load, and closed kinds accept `retracts` without triggering `unknown_field`. Any configuration declaring a custom `key`, `inverse`, or field named `retracts` must rename it.

### Fixed

- A `required: true` scalar field holding a YAML list or mapping now reports a shape-specific `missing_field` message (`frontmatter key "<name>" is declared as a scalar but holds a list; declare it with type: list`, or `holds a mapping`) on the key's own line rather than claiming the key is absent.
- The Claude Code `PostToolUse` hook (`scripts/docdag-validate.sh`) validated edits only under a top-level `dir:` or the well-known ADR directories, so an edit under `preset: spec` or a per-kind `dir:` was never checked. It now runs `docdag validate --touching <file> --if-managed` and leaves the question of what is a managed document to `docdag`. A `docdag` that predates the flag makes the hook report that enforcement is OFF instead of validating.
- `validate --touching` no longer prints the `as of <day>` line when the corpus fails and every finding is hidden, so a clean edit in a failing `period:` corpus leaves stdout empty and the hook stays silent about somebody else's failure.

### Migrating

1. **Review `status_drift` expectations on `adr` corpora:** Under preset revision 3, a `proposed` or `withdrawn` successor no longer raises `status_drift` on its predecessor. To restore the previous behaviour, declare both `status_drift` and `superseded_orphan` under `rules:` in `docdag.yaml` as shown under `Changed`.
2. **Review the binding set on `adr` corpora:** `query --binding`, `stats`, and `context` now keep a predecessor whose successors are not yet accepted and in force, and drop records outside their own `period:`. Compare `docdag query --binding` before and after upgrading (or run `docdag diff <rev>`); to restore the previous set, declare the old `accepted_unsuperseded` under `projections:` as shown under `Changed`.
3. **Rename any custom `retracts` configuration key:** Because `retracts` is now a reserved built-in frontmatter key, rename any `edges:` `key` or `inverse`, or any `fields:` entry, named `retracts` in `docdag.yaml` and update existing frontmatter to match.
4. **Upgrade `docdag` together with the Claude Code plugin:** The plugin's `PostToolUse` hook now calls `validate --if-managed`; with an older `docdag` on `PATH` it reports that enforcement is OFF.

## [0.6.0] - 2026-11-15

v0.6.0 makes the fields a corpus declares readable from the command line. A harness asking which
binding records name a given service could not get the answer from DocDag. A list-valued field
printed as `-` under `--fields`, and `--format json` left declared fields and projections out unless
`--fields` named them. Both now report what the document writes. `query --where` narrows a listing
with the attribute vocabulary rules already use, so the question takes one command and no
frontmatter parser on the caller's side. The Claude Code plugin also gains a `SessionStart` hook
that puts the `validate` result into the session. The shape of the JSON `fields` object is the one
change a consumer may have to act on; see Changed. There are no new dependencies.

### Added

- `query --where <key>=<op>:<value>` filters a walk or the binding set by a frontmatter attribute or a projection. The operators are the `when: attr:` vocabulary: `eq`, `not`, `contains`, `not_contains`, and `subset_of` with a comma-separated list. They are evaluated by the matcher rules use. Matching is case-insensitive, a scalar reads as a one-element list, a negative operator holds where the key is absent, and `--as-of` applies. The flag repeats and its clauses are ANDed. The allowed keys are the status field, the declared fields, the projections and `in_force`. Any other key, or an expression not of the form `key=op:value`, exits 2.
- A Claude Code `SessionStart` hook (`scripts/docdag-session-start.sh`) prints at most two lines when a session starts. It prints `docdag validate: OK: …`, or `docdag validate: FAILED: N errors` and a pointer to the full report, or the exit code and the first line of stderr when validate could not run. It is silent in a project with no `docdag.yaml` and none of the well-known documents directories, and says enforcement is OFF when `docdag` is not on `PATH`.

### Changed

- Under `--format json`, `query` and `resolve` put every declared field under `fields` and every projection under `projections` on every record, whatever `--fields` names. `--fields` still rejects an unknown name, but it now selects text columns only. A `fields` value is a string for a scalar, an array of strings for a list, and `null` for a key the document does not write or writes as a mapping. Before, a field `--fields` did not name was missing, and a named one read `"-"` where the document wrote nothing or wrote a list. A consumer that compared a `fields` value with `"-"` should test for `null` instead.

### Fixed

- `--fields` on `query` and `resolve` printed a list-valued declared field as `-` instead of its items, which docs/agents.md promised. The items are now joined with `,` (`alt-backend,alt-notifier`), and an empty list prints `-`.
- `docdag context` text and Markdown output now reads `1 entry without an excerpt` instead of `1 entries without an excerpt` when the budget drops a single excerpt.

## [0.5.0] - 2026-09-27

v0.5.0 is a breaking release that makes exit 0 mean the check ran and passed. Until now, several
paths ended in exit 0 without checking anything. This repository's own CI passed `validate` with
`OK: 0 docs` because `dir:` named `docs/ADR` while the records sat in `docs/adr`. A misspelled
`docdag.yaml` key was dropped in silence, a Markdown file outside the filename pattern was skipped,
and the Claude Code hook exited 0 when docdag could not read its configuration. Each of those now
fails or reports. The release also lets a corpus require body sections with an opt-in `sections:`
block, and it stops `resolve` from answering a `proposed` successor as the current record. A corpus
whose configuration is spelled correctly, whose `dir:` matches the disk, and whose successors are
accepted sees no change beyond `unmanaged_file` warnings for stray files. ADRs 0007–0009 record the
reasoning.

### Added

- `sections:` configuration block (top-level and per-kind) declaring required body headings (`required:` list with `|` alternatives), heading `level:` (1..6), heading ordering (`ordered: true`), and status conditions (`when: {status: [...]}`).
- `missing_section` — error, structural. A document body is missing a required section heading (or all of its `|` alternatives).
- `section_order` — error, structural. A document body has required sections appearing out of declared order when `ordered: true` is configured.
- `unmanaged_file` — warn, structural. Reports Markdown files in the documents directory that do not match the document filename pattern and are not exempt. Uses the standard repository-relative path convention (e.g. `docs/adr/stray.md:1:`).
- Conventional `template.md` (case-insensitive) default exemption alongside `README.md`, `index.md`, and `_`/`.` prefixes, even when `template:` is not set in config.
- `cmd/rulecoverage_test.go`: automated completeness testing ensuring every built-in and preset rule fires on at least one fixture.
- Pending successor reporting in `docdag resolve`: non-binding successors are reported on stderr (`note: X supersedes Y but is proposed; not yet binding`) in text mode and as a `pending` array in JSON output.

### Changed

- **Breaking change: Empty corpus exit code.** All reading commands (`validate`, `lint`, `resolve`, `query`, `stats`, `export`, `context`) now fail closed with exit 3 and `model.ErrEmptyCorpus` if 0 managed documents match in the configured documents directory.
- **Breaking change: Strict configuration decoding.** `docdag.yaml` rejects unknown fields with file lines and numbers using `DisallowUnknownField`. `Config.Validate` rejects unrecognized structural rule names in `structural:`.
- **Breaking change: Exact directory casing.** Explicit `dir:` and kind `dir:` paths must exist on disk with exact case, even on case-insensitive filesystems.
- **Breaking change: Resolve stops at non-binding successors.** `docdag resolve` no longer traverses past proposed or non-binding successors as if they were already adopted.
- `scripts/docdag-validate.sh` hook fails closed: unexpected exit codes from `docdag` exit 2 with the tool's stderr instead of exiting 0. Missing `jq` or `docdag` outputs a non-blocking warning notice on stderr stating enforcement is OFF and exits 0.

### Migrating

1. **Fix configuration typos:** Run `docdag lint` or `docdag validate`. Unknown fields in `docdag.yaml` are now rejected with line numbers. Check for misspelled keys (e.g. `directon` → `direction`) and unrecognized rule names in `structural:`.
2. **Verify directory paths and casing:** Ensure `dir:` or kind `dir:` matches the exact casing on disk (e.g. `docs/adr` vs `docs/ADR`).
3. **Handle stray Markdown files:** Check for `unmanaged_file` warnings. Move non-decision Markdown files out of the documents directory, or rename them to conventional exempt names (`README.md`, `template.md`, `index.md`, or prefix with `_` or `.`).
4. **Update `resolve` expectations:** When querying replaced decisions, note that `docdag resolve` will stop at `proposed` successors rather than traversing through them. Accept the proposed successor or inspect stderr/`pending` output.
5. **(Optional) Configure `sections:`:** If your repository uses standard ADR templates like MADR or Nygard, declare `sections:` in `docdag.yaml` to enforce required headings and ordering.

## [0.4.1] - 2026-09-06

v0.4.1 is a correctness release. A frontmatter reference is now read as the text it was written as
rather than as a YAML number: `supersedes: [0011]` decoded as octal 9 and built an edge to document
0009, silently, with `validate` reporting OK. Every reference-bearing key gets the fix, because it
is one change at the decoder. The release also adds `padding_mismatch`, which tells a vault that a
reference is a document it holds spelled at the wrong width instead of resolving it to nothing or —
worse — to something. A corpus that quoted its references sees no change. There are no
configuration or CLI output changes.

### Fixed

- **A frontmatter reference is read as the text it was written as, never as a YAML number.** YAML
  reads an unquoted integer with a leading zero as octal, so `supersedes: [0011]` decoded as 9 and
  the edge landed on document 0009 — a wrong edge, in silence, with `validate` reporting OK. The
  table it produced: `[0011]` → 0009, `[0010]` → 0008, `[0013]` → 0011, `[0009]` → 0009 (invalid
  octal, so YAML fell back to the literal and it happened to be right), `[11]` → 0011 (right by
  accident). `0x1f` and `0o17` mis-resolved the same way. Only quoting gave the true edge.
  `UnmarshalFrontmatter` now recovers the literal token of every scalar YAML would type as a number,
  so every reference-bearing key — `supersedes:`, `depends-on:`, any `inverse:` key, any edge a
  configuration declares, the `ref:` of an attributed entry, and a kind's `id:` — resolves the same
  way quoted and unquoted. An explicit `!!int` keeps the number it asks for.

### Added

- `padding_mismatch` — error, structural. A reference that names no document as written, while
  exactly one document answers to a different zero padding of it: `supersedes reference "UZ-V-11"
  does not name a document; did you mean "UZ-V-011"?`, with the fix `write supersedes: UZ-V-011`.
  No edge is built. It answers for the kinds whose `id:` pattern is the canonical spelling; where
  identity is the digit run — the ADR rules, and any kind declaring no `id:` — `339`, `ADR-339` and
  `000339` name one document as they always have, so the check cannot fire there. `structural:`
  accepts the new name, bringing it to thirty.
- `config.Unwrap`, the wikilink unwrapping every identity path already did, as a function a caller
  can reach.
- `testdata/fixtures/unquoted-refs`, an ADR corpus written the way a vault writes one: every
  reference an unquoted, zero-padded token. It is clean, and used to report a `status_drift`, a
  `dangling_ref` and a `superseded_orphan` about documents nobody had written.

### Changed

- **Behaviour change.** A corpus whose references were mis-linked by the octal reading now builds
  the edges its documents name, so findings that were consequences of the wrong graph disappear and
  findings the right graph implies may appear. A reference whose only fault is its zero padding is
  now the `padding_mismatch` error rather than an `invalid_ref`, a `dangling_ref` or, worse, an edge
  to the document nobody named.
- Every frontmatter value written in digits now reaches rules and edge attributes as the text it was
  written as, so `1.10` stays `1.10` rather than becoming `1.1`. Attribute `type:` checking already
  read the string form and is unaffected.

## [0.4.0] - 2026-09-05

v0.4.0 makes the configuration a Go API as well as a YAML file. A vault owner can import
`config` and `model`, assemble a `Config` from a preset, `Validate` it, and marshal a deterministic
`docdag.yaml`. `lint.Check` runs the three lint layers in process. Multi-kind corpora can opt kinds
into `--immutable-since` with `append_only: true`; the `spec` preset marks `conform` and `measure`.
CLI output shapes are unchanged. ADR 0006 records the stable surface.

### Added

- Public Go packages `config` and `model` (moved out of `internal/`), so a vault owner can assemble a
  `Config` in process, call `Validate`, and marshal it to `docdag.yaml`. ADR 0006 records what is
  stable.
- `lint.Check(cfg, vaultDir, fixturesDir)` — a thin in-process entry for the three lint layers.
- `KindSpec.append_only` / YAML `append_only: true`. `validate --immutable-since` reads a multi-kind
  corpus under those kinds only; the `spec` preset marks `conform` and `measure`.
- YAML round-trip tests for both presets, deterministic `yaml.Marshal`, and `EdgeCondition.MarshalYAML`
  that keeps the scalar form when thresholds are the defaults.

### Changed

- Go toolchain directive is `go 1.27`.
- A multi-kind corpus without any `append_only` kind still exits 3 under `--immutable-since`, with a
  message that names `append_only` rather than refusing every multi-kind corpus.

CLI output shapes (`docdag version …`, `query --binding` JSON, validate/lint exit codes) are
unchanged.

## [0.3.0] - 2026-09-01

v0.3.0 takes the graph past one directory of decision records. A corpus may hold several kinds of
document, each with an identity, a status vocabulary and a frontmatter of its own; an edge may carry
attributes and state what it requires of the document it points at; a projection may derive what
*binding* means instead of leaving the definition in the engine; and a document may declare the days
it is in force, so what is current becomes an answer about a day rather than a standing fact. The
second preset, `spec`, is what those keys were added for: a normative standard as a graph, where a
`MUST` no conformance test enforces is a finding rather than a rule. It is also the first release
with architecture decision records of its own — the five under [docs/ADR/](docs/ADR/) record what
each phase decided, and why none of them reached for an expression language. It is a **breaking
release**: the JSON reports move to `schema_version: 2` and gain headers, and a configuration that
adopts the new keys fails on documents that used to pass. The migration section at the end lists
every one.

### The `spec` preset, and a corpus of several kinds

`kinds:` says that several sorts of document share one corpus, each in a directory of its own and
each with its own idea of an identifier — a pattern matched against the whole identifier, so
`UZ-V-001` and `conform/uz-v-001` name documents as surely as a digit run does, and a kind that
declares none keeps the digit run every corpus had before. The directory decides which kind a
document is, because the directory is what chose the identity rules the document was read under, and
`kind` is readable from every condition as an attribute. A kind may carry its own `status_values`,
so clauses can be `trial` while deviations keep the preset's words, and `closed: true` makes its
frontmatter a closed set, where a key nobody declared is a finding rather than another tool's field.
`from:` and `to:` hold an edge's endpoints to a set of kinds. The four findings this turns on —
`id_mismatch`, `kind_mismatch`, `unknown_field`, `edge_kind_mismatch` — exist only where a corpus
declares kinds, and a configuration that declares none is read exactly as it was.

An edge may declare `attrs:`, and an entry under such a key is then either a plain reference or a
mapping naming one — `{ref: "0001", reason: conflict}` — with `required`, a `type` of `string`,
`number` or `date`, and a closed `one_of`, checked as `edge_attr_unknown`, `edge_attr_missing` and
`edge_attr_invalid`. An attribute is a fact about the relation rather than about either end of it,
which is why a lifetime is not one: a record that departs from two clauses has one lifetime and not
two. `export --format json` carries the attributes on the link; an edge that declares none — every
edge of the `adr` preset — takes plain references and nothing else.

`fields:` declares the frontmatter keys the documents write: the closed `one_of` a value comes from,
`required:` for a key a document has to write, and `deprecated:` with `since`, `migrate_to` and
`sunset` for one being retired, which is `deprecated_field` — a warning until the sunset day and an
error after it. A declared key is a known key, so a `closed: true` kind accepts it: a migration in
progress is not a mistake. `preset_version:` is the revision of the configuration a corpus is
written against, an integer DocDag never interprets and only writes into the JSON headers, so a
repository can pin what its documents were checked under; whether a revision is compatible is
answered by running `validate` under both and diffing the findings, rather than by a feature.
`docdag stats --fields` counts the corpus by field, with the day each field's documents last changed
taken from `git log`, because a removal is decided on numbers and a declared field nobody writes is
what a finished migration looks like.

`preset: spec` assembles all of it into the second built-in configuration: eight kinds — clause,
topic, conform, deviation, measure, premise, principle and post-mortem — edges declared on the
machine-generated side, so the side that changes rarely stays out of the diff, and force derived
from the graph rather than written down in any document. `docdag new --kind <name>` writes a
document of one kind, under that kind's directory and identity rules, offering the fields and edges
it may declare as commented stubs: a placeholder written as a value would be the first finding of a
document nobody made a mistake in.

### Projections, and a vocabulary that stayed closed

`projections:` derives a named boolean attribute from the same `when` vocabulary a rule writes, and
`binding:` names the projection that defines the documents in force — what `query --binding` lists,
what `stats` counts and what `context` keeps. Binding used to be a definition held in the engine;
the `adr` preset now writes it down as `accepted_unsuperseded` and answers identically, and a corpus
that means something else by "in force" says so rather than forking the engine. Projections read
each other and are evaluated in dependency order, so the list may be written in any order and a
reference cycle among them is a configuration error. A projection is a column of `query --fields`
and `resolve --fields` as well, since a derived attribute a rule can read is one a pipeline can.

The condition vocabulary grew and stayed closed. `inbound` and `outbound` read a degree threshold —
`{edge: deviates-from, min: 5}` — as well as an edge name, and `via` and `via_inbound` reach exactly
one hop to test a neighbour's attributes, with no `via` inside a `via`, so a condition stays a
question about a document and its immediate neighbourhood. An edge spec's `target:` writes the same
vocabulary against the document the edge points at, with `leaf_of: <edge>` asking for the lineage's
current leaf — `not_inbound:` where no period is declared, and the day's reading where one is — and
earning a fix that names that leaf; a violation is `stale_target`, the check staying local while
only the suggestion is transitive.
`path_constraints:` states what a target condition cannot — an invariant over two composed edges,
`equals: none` or `subset_of:` a second path — and reports `path_mismatch` naming the documents one
path reaches and the other does not, without guessing which of the two is the wrong one. Both paths
are one or two steps long: a longer one is a regular path expression whose implication problem is
undecidable, and transitive reach is what `resolve` already answers. There is still no expression
language — no arithmetic, no string operations, no variables — and the modal depth stays fixed at
two, an edge and then a local condition, which is the bar every future word is reviewed against.

### Modality, and a prohibition that can be seen to collide with a permission

A clause states its strength in `modality:`, one of BCP 14's five keywords — `MUST`, `MUST_NOT`,
`SHOULD`, `SHOULD_NOT`, `MAY` — a closed set of five rather than a strength and a polarity, because
BCP 14 has no `MAY NOT` and a pair of fields would have an invalid combination to check for. `MAY`
is a node like any other, which is what lets a later prohibition be seen to collide with a
permission rather than silently overwrite it: an explicit permission does not follow from the
absence of a prohibition, so it has to be written down to exist. The subject a clause speaks to is a
`topic` document reached by `about:`, with `min_outbound: 1` on that edge, because two clauses can
only be seen to disagree where they are known to be about one thing — and a misspelled subject is
then a `dangling_ref` rather than a second subject nobody notices.

`modality_conflict` reports two binding clauses about one topic whose modalities cannot both hold:
one forbids and the other does not. The collision is *strong* where both are strict rules, which is
`MUST` against `MUST_NOT`. A weak one the corpus has already answered — an `excepts:` edge between
the two clauses, carrying the `scope:` prose that says when the exception applies — is suppressed:
computed, then left out of the report, out of the summary counts and therefore out of the exit code,
and shown by `validate --show-suppressed` with the edge that answers it named on the same line.
DocDag never reads that prose; it records it, and `context` shows it. A strong conflict is never
suppressed, and `excepts_strict` rejects an exception recorded against a strict rule, since a
defeater stops a defeasible conclusion being drawn and a strict one has nothing for it to stop.
`interop:` records the requirement a permission leans on, because RFC 2119 makes interoperation with
and without an option a MUST-level obligation, and a `MAY` that names none is a warning.

The commands say which is which. `query --binding` prints the modality beside each identifier, since
a set that spans the modalities cannot be read without it; `stats` gains a row per declared modality
— at zero where nobody states it, a standard with no `MUST_NOT` being a fact about the standard —
the clauses per topic, which is what topic granularity is watched with, and the number of conflicts
a recorded exception answers; and `context` gains a `related` group naming why each document is in
it rather than which direction reached it.

### `docdag lint`, and a sensor that can prove it can ring

A check that never fires says nothing on its own about whether the corpus is healthy or the check is
dead — the question a harness's own coverage asks, and the one formal verification calls vacuity.
`docdag lint` reads `docdag.yaml` rather than the documents and answers it in three layers. Layer
one expands every condition into disjunctive normal form over the finite vocabularies the
configuration declares and reports what contradicts itself, the rules no document could fire, the
rules that fire on everything, the rules that say what another rule already says, two remedies that
would write different values into one key, and the declarations nothing reads — a set operation over
finite domains, with no solver and no search, which is the direct return of a vocabulary with no
expression language in it. Layer two, `--corpus`, evaluates every rule and projection against the
vault and reports what never fires and what always does, counted against the documents a rule could
apply to rather than against the whole vault, with `--since <rev>` naming what started and stopped
firing. Layer three, `--fixtures`, runs each rule against a `ruleid/` corpus it must fire in and an
`ok/` corpus it must not — Semgrep's names — and `docdag new --fixture <rule>` generates both from
the rule's own condition, writing a `TODO` for whatever it could not derive rather than guessing.

Together the layers answer what a silent rule leaves open: a fixture proves a rule *can* fire, the
corpus shows it is not firing now, and a `never_fired` rule whose fixture passes falls to `info`.
`info` is a severity of lint's own — it never raises an exit code and `--strict` does not raise it
either, because a fact about the corpus is not a fault. The exit codes are `0`, `1` for an error,
`2` for warnings alone and `3` for a configuration that does not validate. `validate` never runs any
of it: a configuration's health and a corpus's state have different lifecycles, and a lint warning
on every pull request is a warning nobody reads. A finding is located on the line of `docdag.yaml`
the rule was written on, or at the virtual path `<preset:adr>` or `<preset:spec>` where there is no
file to open, and both shipped presets lint clean, which a test holds them to.

`.pre-commit-hooks.yaml` ships a `docdag-lint` hook beside `docdag-validate`, so an edit to
`docdag.yaml` is answered about by the command that answers about configurations, and the plugin's
`PostToolUse` hook lints the file that was edited by name rather than whatever discovery finds from
the project root.

### Periods, and an answer that names its day

`period:` names the two frontmatter keys a kind's documents write the days they are in force
between, read as a closed-open interval of ISO calendar days: in force on the day it begins and not
on the day it ends. The two values are key names rather than days, because the days are facts about
each document. From the period and the day a run is about, the engine computes `in_force` and
exposes it as an attribute that reads exactly like a projection — the one attribute it computes
rather than reads, which is what keeps the date comparison inside the engine and the vocabulary free
of date literals. An end nobody wrote is derived from the earliest day an accepted successor begins
on and never written back into the frontmatter; a successor that is withdrawn stops deriving one, so
the predecessor's period opens up again with nothing rewritten but the successor's own status. Once
a document has left force its statements lose their weight — its edges stop counting for the degree
thresholds, the one-hop clauses, the recorded exceptions and the `target:` conditions — with the
`supersedes` lineage exempt from the index, being what the ends are derived from, and
`path_constraints` exempt, a statement about the shape of the corpus not being a claim about what
holds today. `period_invalid`, `period_conflict` and
`expired_deviation` are the three findings a period turns on.

`--as-of YYYY-MM-DD` names the day any read-only command answers for, `$DOCDAG_AS_OF` names it for a
whole pipeline, and `--at <rev>` reads every managed document from a revision instead of from the
working tree. The two are the valid time and the transaction time of a temporal database and are
independent, so writing both asks what the vault at that revision said was in force on that day.
`validate` and `lint --corpus` default to the day HEAD was committed on, so one commit gates the
same way however long afterwards the job runs; the listings default to the day they run, a listing
being a question about now. An expiry noticed as it happens is therefore a scheduled run that says
`--as-of $(date -I)` out loud. Every JSON report carries `as_of`, and `at` where a revision was
named, which is what makes an answer reproducible. The `spec` preset moves to revision 2 on the
strength of it: `expires` belongs to the deviation rather than to the edge, `stale_premise` reads
the day instead of a status, and `status_drift`, `pending_successor` and `premature_superseded` read
whether a successor is in force rather than whether it exists — which is how "the successor is
proposed, and the predecessor binds until it takes over" is finally sayable.

### Fixed

- A degree bound on an edge that names its endpoint kinds is read over those kinds alone: the
  outbound bounds over `from:`, the inbound ones over `to:`. Without the scoping, `min_outbound: 1`
  on an edge from one kind reported every document of every other kind, the edge's own targets
  included — a lower bound is the one bound a document with no such key at all can violate. A
  document of another kind that does hold such an edge is an `edge_kind_mismatch`, which says the
  actual mistake. An edge that names no kinds, and every corpus without `kinds:`, is bounded over
  the whole corpus exactly as before.
- A declared kind whose directory does not exist is a kind holding no documents rather than an
  exit 3. `preset: spec` names eight directories, and a vault adopting it with one line has not
  written into all of them yet; every other failure to read a directory still stops the run.

### Migrating from 0.2.0

- **JSON**: `validate` and `context` move to `"schema_version": 2` and are headed by
  `preset_version` — the `adr` preset is revision 1, so the field appears on every report — `as_of`,
  the day the run answered for, and `at` where `--at` named a revision. `lint --format json` is a
  report of its own kind, carrying `"kind": "lint"` and a `schema_version` of its own, so a consumer
  can never read it as a validation report. The listings (`query`, `resolve`) are arrays of records
  and carry no header; `stats --format json` carries `as_of` and `at`.
- **Text report**: unchanged for a corpus that declares no `period:`. Where one is declared the
  closing line carries `, as of <day>` and a failing run ends with `as of <day>` alone, because a
  report a person reads has to say which day it is about. A finding about a file that yields no
  identifier at all — possible only under `kinds:` — has none to name, so its line reads
  `<path>:<line>: ERROR <rule>: <detail>`.
- **Now fails where it used to pass**, each of them opted into by writing a key: with `kinds:`, a
  file in a kind's directory whose identity the kind's pattern rejects (`id_mismatch`), a `kind:`
  the directory disagrees with (`kind_mismatch`), a key nobody declared on a `closed: true` kind
  (`unknown_field`) and an edge endpoint of the wrong kind (`edge_kind_mismatch`); with `fields:`, a
  value outside a `one_of` (`unknown_field_value`), an absent `required:` key (`missing_field`) and
  a retired key (`deprecated_field`, an error after its `sunset`); with `attrs:` on an edge, an
  unknown attribute and a value the declaration rejects, and — where an attribute is
  `required: true` — every plain reference already in the corpus (`edge_attr_missing`), which is the
  migration: rewrite the entries, then require the attribute; with `target:` or `path_constraints:`,
  `stale_target` and `path_mismatch`; with a `period:`, `period_invalid`, `period_conflict` and
  `expired_deviation`.
- **Map elements**: an entry under an edge key that is a mapping is read as an attributed reference
  only where that edge declares `attrs:`. Under any other edge it names no document and stays what
  it has always been, a `dangling_ref`.
- **List replacement** now covers `projections:`, `path_constraints:` and the `kinds:` and `fields:`
  maps as well as `edges:`, `rules:` and `derived_edges:`: writing one describes every entry the
  corpus has, and writing it empty (`kinds: {}`) clears the preset's without putting anything in its
  place. `preset_version:`, `binding:` and `period:` are single values, so writing one replaces the
  preset's and leaving it out keeps it. Writing `edges:` additionally drops the inherited
  projections that read an edge type the new list does not declare, and the `binding:` that named
  one of them, since a projection over a vocabulary the corpus replaced away cannot be evaluated.
- **`new`** requires `--kind` on a corpus that declares `kinds:` — which kind to create, under which
  identity rules and from which template, has no default answer — and `--id` with it for a kind that
  declares an `id:` pattern, a pattern being a spelling rather than a sequence. `--supersedes` and
  `--depends-on` refuse an edge that declares a required attribute (exit 3): the entry would be
  incomplete and a creation has no value to put there.
- **`validate --immutable-since`** refuses a corpus that declares `kinds:`: it reads one directory
  under one identity rule.
- **`query --binding`** prints a `modality` column beside the identifier where the configuration
  declares that field, and `stats` gains its modality, topic and suppressed-conflict blocks only
  where the configuration declares what they read — so an `adr` corpus's report is what it was.
  Naming `--fields` replaces the default column set as it always did.
- **Configuration**: every new key is optional and off; an unchanged `docdag.yaml` reports what it
  reported, apart from the headers above. Pin the action or
  `go install github.com/Kaikei-e/DocDag/cmd/docdag@v0.3.0`.

12 commits, 250 files, +27,185 / −529. Test suite 315 → 539 test functions. No new dependencies.

## [0.2.0] - 2026-08-27

v0.2.0 turns `docdag validate` from a pass/fail line into a check whose findings a reviewer, a CI
annotation and an agent can each act on, and extends the constraint layer far enough that a decision
log's own conventions — reciprocal edges, append-only history, a bounded vocabulary — are enforced
rather than described. It is a **breaking release**: the text and JSON output formats change, and a
few things that used to pass now fail. The migration section at the end lists every one.

### Every finding now has a place

- Findings carry `path`, `line` and, where it applies, `column`, taken from the YAML frontmatter
  itself. The text line is `path:line: SEVERITY rule id: detail`, so an editor or a problem matcher
  can jump to it. Findings that involve several files (`cycle`, `id_collision`, `inverse_mismatch`)
  list the others under `related`.
- `--format github` prints one workflow command per finding —
  `::error file=…,line=…,title=status_drift::…` — so a pull request shows the problem inline. GitHub
  caps inline annotations at ten per step; pair it with the text report in the step summary.
- `--format rdjson` emits reviewdog's Diagnostic Format for review comments that escape that cap.
- Findings that have a mechanical remedy say so: `fix: did you mean 0042?`,
  `fix: set status: superseded in docs/adr/0001-….md`. The text report prints it indented under the
  finding; JSON carries it as `fix`.
- The JSON report is versioned (`"schema_version": 1`).

### A larger constraint vocabulary, still without an expression language

- **`inverse:`** on an edge declares the frontmatter key the *target* must carry back
  (`amends` ↔ `amended_by`). Both directions are checked pairwise; a missing or extra entry is
  `inverse_mismatch`. The inverse key creates no edges of its own.
- **`references:`** opts the reference layer into validation. `dangling: warn|error` reports a body
  or frontmatter link that names no document; `pattern` says what an identifier-shaped target looks
  like, so `[[upstream]]`, `[[3days-recap]]` or a footnote `[[1]]` are never references;
  `scan: [body, frontmatter]` extends the walk to the wikilinks in frontmatter scalars and list
  items. Off by default: prose still cannot fail a build unless a configuration says so.
- **Cardinality** — `max_inbound`, `max_outbound`, `min_outbound` — bounds the degree of an edge
  type. The bounds are opt-in and default to unbounded; an edge type that declares `max_inbound: 1`
  reports a second document superseding the same one as a `cardinality` error.
- **`acyclic_union: true`** additionally checks for cycles across the union of the acyclic edge
  types, so `A amends B, B supersedes A` is caught.
- **List attributes**: rules can read `tags:`-style lists with `contains`, `not_contains` and
  `subset_of`; `eq`/`not` stay scalar.
- **`any_of:`** and **`not:`** nest inside `when:`, so a rule can express an alternative and a
  negation without an expression language. The vocabulary is still fixed and complete; the README
  restates it.
- **`structural:`** raises the severity of a built-in check (`missing_frontmatter: error`). Lowering
  one, or naming a check that does not exist, is a configuration error.
- **`empty_edge`**: an edge key written down and left empty (`supersedes:` with nothing under it,
  `[]`, or blank items) is an error instead of a silently absent edge.
- **`withdrawn`** joins the preset status vocabulary for a decision that was dropped rather than
  replaced. It binds nothing and raises no `superseded_orphan`.
- An explicitly empty list in `docdag.yaml` (`derived_edges: []`) now clears the preset's list, as
  the README always said it did.

### Append-only history

`docdag validate --immutable-since <rev>` treats a document that was `accepted`, `superseded` or
`withdrawn` at `<rev>` as a record. Against `git merge-base <rev> HEAD`, such a document may only
change its status value, gain entries under a configured `inverse:` key, or grow lines at the end of
its body; anything else — a rewritten paragraph, another frontmatter key, a deletion or rename — is
an `immutable_violation` naming what changed. It execs `git` from `PATH` and needs full history in
CI (`fetch-depth: 0`); a corpus outside a git repository, or a machine without `git`, exits 3. Off
unless the flag is given.

### For agents

- **`docdag context <ref>`** answers "what is decided around this?" in one call: the document, what
  it resolves to if superseded, and its typed-edge neighbourhood, each entry followed by the first
  paragraph of its `Decision` section, verbatim. `--budget` caps the prose in tokens and degrades
  whole entries rather than cutting mid-sentence; `--format md|json` for prompts and pipelines.
- **`--fields id,title,status,path`** on `resolve` and `query` prints those columns tab-separated.
  Under `--format json` these commands now return objects, not bare identifiers.
- **`validate --touching <path>…`** runs the whole corpus and reports only the findings about the
  given files and their typed-edge neighbours. The exit code and the summary still answer for the
  corpus, and the number of findings withheld goes to stderr.
- **The repository is a Claude Code plugin**: a skill teaching the vocabulary and a `PostToolUse`
  hook that runs `docdag validate --touching` on every Markdown file written under the documents
  directory. `/plugin marketplace add Kaikei-e/DocDag`, then `/plugin install docdag@docdag`.

### `new`, `export`, distribution

- **`filename:`** in `docdag.yaml` (`"{id}.md"` for bare-numeric corpora) chooses what `docdag new`
  names a document; the default `{id}-{slug}.md` is unchanged.
- **`new --dry-run`** prints the plan — identifier, path, the rewrites it would apply — as text or
  JSON and writes nothing. **`new --id <ref>`** creates under a chosen identifier and is idempotent:
  same title, exit 0 and no write; different title, exit 1.
- **`export --connected`** drops documents no typed edge touches, and **`--edge <type>`**
  (repeatable) keeps only the named types; together they draw the supersession chains alone.
- **Composite action**: `uses: Kaikei-e/DocDag@v0.2.0` downloads the release binary for the runner,
  verifies it against `checksums.txt` and runs `validate --format github`. Linux and macOS, amd64
  and arm64; Windows fails with a diagnostic rather than passing silently. No Go toolchain, no
  third-party actions.
- **pre-commit**: `.pre-commit-hooks.yaml` ships `docdag-validate` (`pass_filenames: false`, since a
  graph is validated whole). Hooks are advisory; CI is the gate.
- `make build` works again, and `make check` builds the binary.

### Fixed

- Wikilink targets are taken as references only when the whole target is identifier-shaped. A
  footnote `[[3]](url)` or a note titled `[[3days-recap]]` no longer becomes a phantom edge to
  document 0003, and links inside fenced code blocks and inline code spans are ignored.
- A wikilinked identifier inside a frontmatter edge key (`supersedes: ["[[0042]]"]`) is unwrapped; a
  value that is not an identifier at all (`see 0042`) is `invalid_ref`.
- The two `dangling_ref` wordings are one wording; `invalid_frontmatter` reports the file line rather
  than the block-relative one.
- History findings are answered relative to where the caller stands even when the repository root
  sits behind a symlink or a Windows short name.

### Migrating from 0.1.0

- **Text report**: finding lines gained a `path:line:` prefix. Anything that grepped for `^ERROR ` or
  `^WARN ` must match on ` ERROR ` / ` WARN ` or read `--format json`.
- **JSON**: `validate` output gained `schema_version`, `location`, `related`, `fix`; `resolve` and
  `query` return `[{id,title,status,path,reference?}]` instead of `["0001", …]`. Detail wordings for
  `dangling_ref`, `missing_frontmatter`, `id_collision` and `invalid_frontmatter` changed.
- **Now fails where it used to pass**: an empty edge key (`empty_edge`); a frontmatter reference that
  is not an identifier (`invalid_ref`); with `references.dangling` set, a body link to a missing
  document; with `inverse:` set, an unmirrored edge; with a cardinality bound set, an edge that
  exceeds it.
- **`derived_edges: []`** now really clears the preset's derived edges. A repository that relied on
  it being ignored will lose the `status: superseded by NNNN` derivation — declare `supersedes:` in
  frontmatter instead.
- **`withdrawn`** is a valid status; a corpus that used the word as an unknown value stops raising
  `unknown_status`.
- **`new`** paths in output are relative to the working directory.
- **Configuration**: every new key is optional and off; an unchanged `docdag.yaml` behaves as before
  apart from the items above. Pin the action or
  `go install github.com/Kaikei-e/DocDag/cmd/docdag@v0.2.0`.

87 commits, 119 files, +10,394 / −503. Test suite 155 → 315 test functions. No new dependencies.

## [0.1.0] - 2026-07-31

First release. See the [GitHub release](https://github.com/Kaikei-e/DocDag/releases/tag/v0.1.0).

[0.10.0]: https://github.com/Kaikei-e/DocDag/releases/tag/v0.10.0
[0.9.0]: https://github.com/Kaikei-e/DocDag/releases/tag/v0.9.0
[0.8.0]: https://github.com/Kaikei-e/DocDag/releases/tag/v0.8.0
[0.7.0]: https://github.com/Kaikei-e/DocDag/releases/tag/v0.7.0
[0.6.0]: https://github.com/Kaikei-e/DocDag/releases/tag/v0.6.0
[0.5.0]: https://github.com/Kaikei-e/DocDag/releases/tag/v0.5.0
[0.4.1]: https://github.com/Kaikei-e/DocDag/releases/tag/v0.4.1
[0.4.0]: https://github.com/Kaikei-e/DocDag/releases/tag/v0.4.0
[0.3.0]: https://github.com/Kaikei-e/DocDag/releases/tag/v0.3.0
[0.2.0]: https://github.com/Kaikei-e/DocDag/releases/tag/v0.2.0
[0.1.0]: https://github.com/Kaikei-e/DocDag/releases/tag/v0.1.0
