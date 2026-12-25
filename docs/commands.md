# Commands

Every command reads the document corpus, builds the typed graph and answers from it. See
[checks.md](checks.md) for what `validate` reports, [configuration.md](configuration.md) for the
`docdag.yaml` that shapes the graph, and the [README](../README.md) for the model the commands
share.

## Global flags

`--dir <path>`, `--config <path>` and `--format text|json` are answered by every command.
`validate` and `lint` also answer in `github` and `rdjson`, `diff` in `github`, `context` in `md`,
and `export` replaces the format flag with its own `mermaid|dot|json`.

Every read-only command takes the two time flags. `--as-of YYYY-MM-DD` (or `$DOCDAG_AS_OF`, which
the flag beats) names the day the answer is about, and `--at <rev>` reads the corpus snapshot at a
revision instead of from the working tree: when `--config` is not passed, `--at <rev>` resolves
`<rev>:docdag.yaml` (falling back to the working-tree configuration with a note on stderr if `<rev>`
has no `docdag.yaml`, and failing closed with exit 3 if `<rev>:docdag.yaml` is invalid), evaluates
document bodies, `sections:`, and `unmanaged_file` against `<rev>`'s checked-out tree rather than
the working tree, and defaults `--as-of` on `validate --at <rev>` and `lint --corpus --at <rev>`
to `<rev>`'s committer date rather than `HEAD`'s. The two flags are independent, so writing both
asks what the vault at that revision said was in force on that day. `export` takes `--at` alone — a
drawing of the graph does not depend on the day — and `new` takes neither, because it writes. The
defaults are the day HEAD was committed on (or `<rev>`'s committer date under `--at <rev>`) for
`validate` and `lint --corpus`, and the day the command runs for `query`, `resolve`, `context`,
`stats` and `diff`; [configuration.md](configuration.md#the-day-a-command-answers-for) says why the
two differ.

Without `--dir`, DocDag looks in `docs/adr`, `doc/adr`, `docs/decisions`, `docs/ADR`, `adr` — the
first that exists and holds a file named `NNNN.md` or `NNNN-kebab-title.md`, 3 to 6 digits.

## The commands

| Command | What it prints | Notable failures |
| --- | --- | --- |
| `docdag validate [--touching <path>]... [--if-managed] [--show-suppressed] [--immutable-since <rev>] [--as-of <day>] [--at <rev>] [--format text\|json\|github\|rdjson]` | one line per finding, each followed by an indented `fix:` where there is a remedy, then `OK: N docs, M typed edges, no cycles` when nothing errored — with `, as of <day>` where a kind declares a `period:` | exit 1 if any finding is an error, exit 3 if `--immutable-since` or `--at` is given outside a git repository or without `git` |
| `docdag lint [--corpus] [--fixtures <dir>] [--all] [--since <rev>] [--strict] [--as-of <day>] [--at <rev>] [--format text\|json\|github\|rdjson]` | one line per lint finding, then the counts, or `OK: no lint findings` | exit 1 on any error (or on any warning with `--strict`), exit 2 on warnings alone, exit 3 if the configuration does not validate |
| `docdag resolve <ref> [--as-of <day>] [--at <rev>] [--fields <list>] [--envelope]` | the current binding successor(s) of a reference, one per line, or the document itself when nothing supersedes it — walks through non-binding intermediaries that lead to a binding successor while stopping before non-binding successors that do not, reporting them on stderr (or under `pending` in JSON) | exit 1 on an unknown reference or a supersedes cycle, exit 2 if `--envelope` is passed without `--format json` |
| `docdag query <ref> [--ancestors\|--descendants] [--edge <type>] [--include-refs] [--where <key>=<op>:<value>]... [--as-of <day>] [--at <rev>] [--fields <list>] [--envelope]` | the reachable set over typed edges, descendants by default; reference-layer hits are suffixed ` (reference)` | exit 1 unknown reference, exit 2 unknown edge type, invalid `--where`, `--envelope` without `--format json`, or conflicting flags |
| `docdag query [--binding] [--where <key>=<op>:<value>]... [--as-of <day>] [--at <rev>] [--fields <list>] [--envelope]` | every document binding on the day asked about, with its `modality` beside it where the configuration declares one | exit 2 if invalid `--where`, `--envelope` without `--format json`, or combined with `--ancestors`, `--descendants`, `--edge` or `--include-refs` |
| `docdag context <ref> [--depth N] [--edge <type>]... [--section <heading>] [--budget N] [--all] [--as-of <day>] [--at <rev>]` | the document (by ID or managed file path), what it resolves to, its neighbourhood (defaulting to a Decision excerpt with automatic fallback; with explicit `--section`, the full section including tables, lists, and code blocks for `<ref>` — truncated with a `--budget 0` marker rather than dropped if over budget — and first paragraph for neighbours) and any active `retracts:` entries touching it | exit 1 unknown reference, exit 2 unknown edge type |
| `docdag prime [--if-present] [--hint <path> \| --hint-command <shell-cmd>] [--as-of <day>] [--at <rev>] [--format text\|json]` | a compact, corpus-adaptive brief for coding agents (health, dirs/kinds, declared edges/fields/sections, tailored commands including `--section`, and linking guidance), or with `--hint` / `--hint-command` a 1–2 line tip when a path, glob, or shell read/search command touches a managed directory | exit 0 even when validation reports errors (reported in output); exit 2 if `--hint` and `--hint-command` are both passed; exit 3 on invalid config or empty corpus (`--if-present` silences `ErrNoDocuments` only) |
| `docdag export [--format mermaid\|dot\|json] [--include-refs] [--connected] [--edge <type>]... [--at <rev>] [--out PATH]` | the typed graph; mermaid on stdout by default, `-` also means stdout | exit 2 on an unknown edge type, exit 3 if the output file cannot be written |
| `docdag stats [--fields] [--as-of <day>] [--at <rev>]` | the day the counts are about where some kind declares a `period:`, then document count, binding count, orphan rate, edge count per type, supersedes chain-depth distribution, top-10 reference in-degree, and — where the configuration declares them — the modality distribution, the clauses per topic and the suppressed-conflict count; with `--fields`, the frontmatter fields instead | exit 3 without `--fields` if the configuration declares no `supersedes` edge |
| `docdag diff <rev> [--as-of <day>] [--at <rev>] [--format text\|json\|github]` | typed edges added, removed, and attribute-changed, status transitions, documents added and removed, and the binding-set delta between `<rev>` and the working tree (or `--at <rev>`) | exit 3 on an unknown revision, outside a git repository, or when either side holds no managed documents |
| `docdag new <title> [--kind <name>] [--id <ref>] [--edge <type>=<ref>]... [--edge-attr <spec>]... [--retract <from>,<edge>,<to>]... [--supersedes <ref>]... [--depends-on <ref>]... [--dry-run]` | the path of the created document, or the plan under `--dry-run` (rewrites predecessors only when opening in a binding status) | exit 1 on an unknown reference, a claimed identifier or a `--kind` the corpus cannot answer, exit 2 on invalid edge/attr/retract flags or missing single-kind `--id`, or a title that makes a file name no command would read, exit 3 on a write error or a `template:` that drops what was requested |
| `docdag new --fixture <rule> [--fixtures <dir>]` | the files of the rule's generated `ruleid/` and `ok/` fixture, one path per line | exit 1 if no such rule is configured or it can never fire, exit 3 on a write error |
| `docdag hook <claude\|agy> <event>` | in-process editor/agent hook handler reading JSON from stdin and enforcing the host's stdout, stderr, and exit-code contract | exit 2 on Claude `PostToolUse` findings or unexpected errors |

`docdag prime`, `docdag context`, and `--fields` are covered in [agents.md](agents.md), along with
`validate --touching`.

## Exit codes

`0` success (warnings allowed), `1` domain failure, `2` usage error, `3` I/O, config error, empty corpus
(matched zero managed documents, `model.ErrEmptyCorpus`, on all reading commands), or directory on-disk
case mismatch. `lint` reads `2` differently — warnings alone, which is not a usage error there — because
a configuration that lints with warnings is neither a failure nor nothing; `--strict` turns them into `1`.

## validate

`validate` builds the graph, runs the structural checks and the configured rules over the whole of
it, and exits 1 if any finding is an error. With `--if-managed` (which requires `--touching`),
`validate` resolves the configuration first and exits 0 silently without parsing any documents when
no corpus is discovered or none of the `--touching` paths sits inside a resolved document
directory. The four format sections below are the shapes that report takes, and the fifth is the
findings it deliberately leaves out; [checks.md](checks.md) is what each finding means.

Every finding names a file and, wherever a frontmatter key carries the fault, the line of that key:

```
<path>:<line>: <SEVERITY> <rule> <id>: <detail>
```

`:<line>` is dropped when the position is unknown. Findings sort by severity, path, line, rule,
identifier and detail, so a report reads in file order and diffs cleanly.

### text

The default. A finding with a mechanical remedy carries one, indented under the finding (every
example below is `docdag validate --dir testdata/fixtures/<corpus>` from a checkout):

```
testdata/fixtures/dangling/0002-ship-logs-to-a-central-collector.md:4: ERROR dangling_ref 0002: supersedes reference "0009" does not name a document
  fix: did you mean 0001?
```

### json

`--format json` writes one object, versioned so a consumer can tell a shape change from a content
change. `preset_version` is the revision of the configuration the corpus was checked under, left out
where it names none; `as_of` is the day the run answered for and is always there; `location` is the
primary position and `related` names the other files a finding involves — the peers of a collision,
the rest of a cycle:

```json
{
  "schema_version": 2,
  "preset_version": 3,
  "as_of": "2026-09-02",
  "findings": [
    {
      "severity": "error",
      "rule": "status_drift",
      "id": "0001",
      "detail": "has inbound supersedes but status is not superseded",
      "location": {
        "path": "testdata/fixtures/status-drift/0001-serve-images-from-the-application-server.md",
        "line": 3
      },
      "fix": "set status: superseded in testdata/fixtures/status-drift/0001-serve-images-from-the-application-server.md"
    }
  ],
  "summary": {
    "documents": 2,
    "edges": 1,
    "errors": 1,
    "warnings": 0,
    "cycles": 0
  }
}
```

### github

`--format github` writes one GitHub Actions workflow command per finding, followed by the same
summary line as `text` when nothing errored:

```
::error file=testdata/fixtures/status-drift/0001-serve-images-from-the-application-server.md,line=3,title=status_drift::0001: has inbound supersedes but status is not superseded
```

A workflow step renders at most ten annotations, so a corpus with more findings than that needs a
second `--format text` run written into `$GITHUB_STEP_SUMMARY` to show the rest — see
[ci.md](ci.md).

### rdjson

`--format rdjson` writes the [reviewdog](https://github.com/reviewdog/reviewdog) diagnostic format
as a single `DiagnosticResult`, for `reviewdog -f=rdjson`. It carries neither a summary line nor a
remedy: the format has no field for one.

### Suppressed findings

A finding the corpus has already answered is **suppressed**: computed, then left out of the report,
out of the summary counts and therefore out of the exit code. Today there is one — a weak
`modality_conflict` between two clauses with an `excepts` edge recorded between them; see
[checks.md](checks.md#modality_conflict--error-structural).

`--show-suppressed` reports them anyway, each naming the exception that answers it on the same line
(`--touching` narrows the shipped vault's nine findings to the one clause this is about):

```console
$ cd testdata/fixtures/spec-vault
$ docdag validate --show-suppressed --touching spec/clauses/UZ-V-006.md
spec/clauses/UZ-V-006.md:4: ERROR modality_conflict UZ-V-006: is MAY and UZ-V-008 is SHOULD_NOT about topic/inferential-grader, suppressed by excepts UZ-V-006 -> UZ-V-008 (scope: only where the run also records a calibration measure)
as of 2026-09-02
(8 findings hidden)
```

Under `--format json` such a finding carries `"suppressed": true`, and appears only with the flag —
the default report is exactly what it is without one. The summary is the same either way, so asking
to see the suppressed findings cannot fail a build, and neither can recording an exception hide a
failure: the counts never included it. `docdag context <ref>` shows the same one-line reading for
the clauses it is about, whatever the flag says.

## lint

`docdag lint` reads `docdag.yaml` and reports on the configuration rather than on the documents: the
rules that cannot fire, the ones that fire everywhere, the ones that say what another rule already
says. It answers in three layers, and `validate` never runs any of them — the health of a
configuration and the state of a corpus have different lifecycles, and a lint warning on every pull
request is a warning nobody reads.

```console
$ docdag lint                      # layer 1: the configuration alone
$ docdag lint --corpus             # + the rules the current vault never fires
$ docdag lint --fixtures lint/     # + each rule's own ruleid/ and ok/ fixtures
$ docdag lint --all                # all three, reading fixtures from lint/
```

| Flag | Meaning |
| --- | --- |
| `--corpus` | also evaluate every rule and projection against the vault |
| `--fixtures <dir>` | also run the per-rule fixtures under `<dir>` |
| `--all` | every layer, with `--fixtures` defaulting to `lint/` |
| `--since <rev>` | with the corpus layer, also evaluate the corpus `<rev>` holds and report what started or stopped firing |
| `--strict` | exit 1 on warnings as well as errors |

Layer 1 reads no documents at all, so it costs milliseconds: it is what the pre-commit and
`PostToolUse` hooks run when `docdag.yaml` itself is edited. `--corpus` and `--since` read the vault
and the repository, and belong in CI — see [ci.md](ci.md#linting-the-configuration).

Exit codes are `0` for a clean report, `1` for any error, `2` for warnings alone, and `3` for a
configuration that does not validate. `info` findings — a fact about the corpus rather than a fault
— never raise the code, and `--strict` does not raise them either. [checks.md](checks.md#lint-findings)
lists every finding, its severity and its trigger.

A finding names the configuration file and the line the rule was written on, and a rule the preset
ships is located at the virtual path `<preset:adr>` or `<preset:spec>`, there being no file to open:

```
docdag.yaml:41: WARN never_fired deviation_pressure: fired on 0 of 128 clause documents
  fix: keep it only if a fixture under lint/ shows it can fire (docdag lint --fixtures)
<preset:spec>: INFO unused_edge_in_corpus measures: is declared and the corpus holds no edge of it
```

`--format json` writes a report of its own top-level kind, so a consumer can never read it as a
validation report:

```json
{
  "kind": "lint",
  "schema_version": 1,
  "preset_version": 2,
  "as_of": "2026-09-02",
  "findings": [
    {
      "severity": "warn",
      "rule": "never_fired",
      "id": "deviation_pressure",
      "detail": "fired on 0 of 128 clause documents",
      "location": {"path": "docdag.yaml", "line": 41},
      "fix": "keep it only if a fixture under lint/ shows it can fire (docdag lint --fixtures)"
    }
  ],
  "summary": {"errors": 0, "warnings": 1, "infos": 0}
}
```

`--format github` writes one workflow command per finding, an `info` finding as a `notice`, and
`--format rdjson` the reviewdog diagnostic format, exactly as `validate` does.

The third layer reads fixtures a rule is written with rather than generated by hand:
[`new --fixture`](#new---fixture) writes the `ruleid/` and `ok/` pair from the rule's own condition.

## context

`docdag context <ref>` assembles a reading brief for one document within a token budget: the
document itself, where it resolves to over `supersedes`, its normative or typed-edge neighbourhood,
and an excerpt from each document. `<ref>` accepts a document ID, filename, or managed file path.

| Flag | Meaning |
| --- | --- |
| `--all` | include documents that are not binding |
| `--as-of string` | the day to answer for, as YYYY-MM-DD (default: today; `$DOCDAG_AS_OF` is read too) |
| `--at string` | read every managed document from this revision instead of the working tree |
| `--budget int` | token budget for the excerpts; 0 is unbounded (default 2000) |
| `--depth int` | how many typed edges to walk in each direction (default 1) |
| `--edge stringArray` | restrict the walk to an edge type (repeatable) |
| `--section string` | heading to quote strictly (full section for `<ref>`, first paragraph for neighbours; default: Decision with fallback) |

Token budgets use width-aware rune counting: narrow runes (ASCII and halfwidth forms) count `1`
width unit and East Asian wide/CJK runes count `2` units, with `tokens = ceil(units / 4)`.

- **Without `--section`**: excerpts quote `Decision` (preferring `Decision Outcome`), falling back
  to localized decision/summary headings, child subheadings, the lead paragraph, or the first
  non-metadata section. Excerpts that exceed `--budget` are dropped whole and counted in the
  footer (`budget: <limit> tokens, <used> used, <N> without an excerpt; pass --budget 0 for full output`).
- **With `--section <heading>`**: `<ref>` receives the full section (paragraphs, tables, lists,
  subheadings, and code blocks up to the next same-or-higher heading) while neighbours keep their
  first paragraph. `<ref>`'s excerpt is **never dropped**: neighbour excerpts are dropped first to
  preserve budget, and if `<ref>` still exceeds the remaining budget it is truncated at a line
  boundary (or UTF-8 rune boundary on a single long line) with the trailing marker
  `[truncated to fit --budget <N>; pass --budget 0 for full section]`. In `--format json`
  (`schema_version: 2`), a truncated entry sets `"truncated": true`, and text/Markdown footers
  appear whenever excerpts are dropped or truncated with a `--budget 0` hint.

## query and resolve

`docdag query` walks typed edges from `<ref>` (`--descendants` by default, or `--ancestors`, optionally
filtered with `--edge <type>` and overlaid with `--include-refs`). Without a reference it lists every
document binding on the day asked about: `docdag query` and `docdag query --binding` are the same
command, whatever `--fields`, `--where`, `--format`, `--envelope`, `--as-of` or `--at` say beside it.
The four walk flags need a reference to walk from, and exit 2 without one.

`docdag resolve <ref>` follows `supersedes` edges forward from `<ref>` to the currently binding leaf
documents (as defined by the configured `binding:` projection) that stand in for it. It walks
through non-binding intermediaries (such as `superseded`) when they lead to a binding successor,
never steps past a currently binding document through a non-binding successor, and stops before
non-binding successors that do not lead to a binding one — reporting them on stderr (or under
`pending` in JSON).

Flags for `query`:

| Flag | Meaning |
| --- | --- |
| `--ancestors` | walk typed edges backwards |
| `--as-of string` | the day to answer for, as YYYY-MM-DD (default: today; `$DOCDAG_AS_OF` is read too) |
| `--at string` | read every managed document from this revision instead of the working tree |
| `--binding` | list every binding document (default without a reference) |
| `--descendants` | walk typed edges forwards (default) |
| `--edge string` | restrict the walk to one edge type |
| `--envelope` | wrap JSON results in a versioned envelope object (requires `--format json`) |
| `--fields string` | comma-separated text columns: id, title, status, path, plus the configured projections and declared fields (json carries them all) (default "id") |
| `--include-refs` | overlay reference-layer neighbours |
| `--where stringArray` | filter results by `<key>=<op>:<value>` (repeatable) |

Flags for `resolve`:

| Flag | Meaning |
| --- | --- |
| `--as-of string` | the day to answer for, as YYYY-MM-DD (default: today; `$DOCDAG_AS_OF` is read too) |
| `--at string` | read every managed document from this revision instead of the working tree |
| `--envelope` | wrap JSON results in a versioned envelope object (requires `--format json`) |
| `--fields string` | comma-separated text columns: id, title, status, path, plus the configured projections and declared fields (json carries them all) (default "id") |

### Filtering with `--where`

`--where <key>=<op>:<value>` filters the computed result set (in both walk mode, including
`--include-refs` hits, and `--binding` mode) while preserving order. The flag is repeatable, several
clauses are ANDed, and the same key may appear more than once. Parsing splits on the first `=` and
the first `:`, so values may contain `:` or `=` (and commas are not split).

- **Operators**: `eq`, `not`, `contains`, `not_contains`, `subset_of` (comma-separated list) — the
  exact `when: attr:` rule vocabulary, with case-insensitive matching, scalars treated as
  one-element lists, negative operators holding when a key is absent, projections and `in_force`
  shadowing frontmatter keys, and `--as-of` respected.
- **Allowed keys**: the configured `status_field` (`status` by default), declared `fields:`,
  configured `projections:`, and `in_force`. An unknown key or malformed expression exits 2.

### JSON shape (`query` and `resolve`)

Under `--format json`, `query` (walks and `--binding`) and `resolve` emit a bare JSON array of
record objects by default. Pass `--envelope` (with `--format json`; rejected with exit 2 for other
formats) to wrap the array in a versioned envelope object:

```json
{
  "schema_version": 1,
  "preset_version": 3,
  "as_of": "2026-09-02",
  "results": []
}
```

`preset_version`, `as_of`, and `at` are included when present. Whatever `--fields` asks for
(`--fields` is still validated), every record carries every configured projection under
`projections` (`"true"`/`"false"`) and every declared field under `fields` (omitted when the
configuration declares none):

- Scalar values are JSON strings.
- List values are JSON arrays of strings.
- Unwritten keys and mappings are `null` (never `"-"`).
- Reference-layer walk hits carry `"reference": true`, and `resolve` carries `"pending"` when
  non-binding successors stop resolution.

```json
[
  {
    "id": "0001",
    "title": "Auth boundary",
    "status": "accepted",
    "path": "docs/adr/0001-auth-boundary.md",
    "projections": {
      "accepted_unsuperseded": "true"
    },
    "fields": {
      "affected_services": ["auth", "billing"],
      "owner": null
    }
  }
]
```

## export

`docdag export --edge <type>` keeps only the named edge types, repeat it to keep several, and
`--connected` drops every document no remaining typed edge touches — the two compose, so
`--connected --edge supersedes` draws the supersession chains alone.

## stats

`docdag stats` reports the corpus by degree — how many documents there are, how many bind, what
fraction is orphaned, one row per edge type, the distribution of supersedes chain depths and the ten
documents most referred to:

```console
$ docdag stats
documents           4
binding             2
orphans             0 (0.0%)
supersedes edges    1
depends-on edges    2
chain depth 0       3
chain depth 1       1
references to 0001  1
```

Chain depth is measured over `supersedes`, so a configuration declaring no edge of that name has no
lineage to describe and exits 3; `--fields`, below, answers for such a corpus anyway.

Where the configuration declares the normative vocabulary — the `spec` preset does — the degree
report gains three blocks: one row per declared `modality` with the documents stating it, one row
per subject with the clauses hanging off it (busiest first, ties alphabetically), and the number of
conflicts a recorded exception answers:

```
modality MUST                           4
modality MUST_NOT                       1
clauses about topic/evidence            2
suppressed conflicts                    1
```

Every declared modality is a row, at zero where nobody states it: a standard with no `MUST_NOT` is a
fact about the standard, where a missing row reads as a corpus that was not asked. So is a subject
nobody speaks to. They are what topic granularity is watched with — a subject carrying dozens of
clauses says too little to compare them under — and they are absent entirely from a corpus that
declares neither, so `--format json` for an `adr` corpus is what it was.

A corpus where some kind declares a [`period:`](configuration.md#periods-and-as-of) gains one more
row, first of all of them, because every count below it is a count *on a day*:

```
as of                                   2026-09-02
documents                               26
binding                                 8
```

A corpus that declares no period has no day worth printing, so the row is absent there and the
report is exactly what it was. `--format json` carries `as_of` either way.

`docdag stats --fields` answers about frontmatter rather than degrees: one row per field, with the
documents that write it, the day one of those documents last changed, and whether `fields:` retired
it. It is what a removal is decided on, so a declared field nobody writes is still a row, at zero:

```
field   documents  last change  deprecated
status  6          2026-03-04   -
owner   2          2026-01-02   yes
team    0          -            yes
```

The day comes from `git log`, in one invocation for the whole corpus. Outside a repository, or where
git cannot answer, the column is `-` rather than an error: `stats` is a report, not a check. On a
corpus that declares `kinds:`, `kind` is the directory's answer and is read on every document, so
its row counts the whole corpus rather than the documents that write the key. The field report needs
no edge type, so it answers for a corpus the degree statistics cannot describe. `--format json`
writes `{"schema_version": 1, ..., "fields": [...]}` (with `preset_version` and `at` when present),
`deprecated` always present and `last_change` left out where there is none.

## diff

`docdag diff <rev>` compares the typed graph built at base revision `<rev>` against the working
tree (or against the revision named by `--at <rev>`), reading both sides under the target
configuration (`docdag.yaml`, `--dir`, `--config`):

```console
$ docdag diff origin/main
+ supersedes 0940 -> 0877
- depends-on 0012 -> 0003
~ supersedes 0005 -> 0001: reason: recurrence -> conflict
~ status     0877: accepted -> superseded
+ document   0990 [accepted]
- document   0005 [accepted]
binding: 944 -> 890 (-54)
```

It reports typed edges added and removed (so an edge voided by an active `retracts:` entry appears
as removed; reference-layer links are not compared), attribute changes on typed edges present on
both sides (`~ <type> <from> -> <to>: ...` with `+k=v`, `-k=v`, or `k: old -> new` sorted by key),
status transitions on shared documents, documents added and removed with their status, and the size
of the binding set (`query --binding`) on each side with its signed delta. When nothing differs, it
prints only the binding line (for example `binding: 12 -> 12 (0)`). `--as-of <day>` (defaulting to
today) applies to both sides when computing the binding set.

Changes are sorted deterministically: added, removed, then attribute-changed typed edges by type,
source, and target; status changes by document ID; added then removed documents by document ID; and
the binding line last. `diff` is a report rather than a gate, so it exits `0` whenever the comparison
completes; an unknown revision, a directory outside git, or an empty corpus on either side exits `3`
using the same diagnostics as `query --at`.

`--format github` emits one `::notice file=<path>,line=<line>,title=docdag diff::<text line>` per
change (anchored to the declaring or changed document, omitting `line=` when absent), followed by
the plain `binding:` summary line. `--format json` writes a versioned object (`[]` for empty
`added`/`removed` lists; `edges.changed` is omitted when no edge attributes changed):

```json
{
  "schema_version": 1,
  "preset_version": 3,
  "as_of": "2026-09-02",
  "edges": {
    "added": [
      {"type": "supersedes", "from": "0940", "to": "0877"}
    ],
    "removed": [
      {"type": "depends-on", "from": "0012", "to": "0003"}
    ],
    "changed": [
      {
        "type": "supersedes",
        "from": "0005",
        "to": "0001",
        "before": {"reason": "recurrence"},
        "after": {"reason": "conflict"}
      }
    ]
  },
  "status": [
    {"id": "0877", "path": "docs/ADR/0877-mid.md", "from": "accepted", "to": "superseded"}
  ],
  "documents": {
    "added": [
      {"id": "0990", "path": "docs/ADR/0990-extra.md", "status": "accepted"}
    ],
    "removed": [
      {"id": "0005", "path": "docs/ADR/0005-gone.md", "status": "accepted"}
    ]
  },
  "binding": {"before": 944, "after": 890, "delta": -54}
}
```

## new

`docdag new` takes the next free identifier (or `--id`), writes `<id>-<kebab-title>.md` (or
`<id>.md` when a custom `id:` pattern is set) from the template with the opening status (`proposed`
by default, or the first word of `status_values`) and today's date, and populates any requested
edges or retractions. Superseded predecessors are rewritten to `status: superseded` (and receive
`supersede_note:` at the end of their body if configured) **only** when the new document opens in a
binding status (e.g. `accepted`): when it opens non-binding (such as `proposed`, the default in `adr`
and `spec`), predecessors are left untouched (`rewrites: []` under `--dry-run`) until the successor
is promoted. Bodies and line endings stay byte-identical on rewrites, and every rewrite is computed
before any file is touched. The name comes from the `filename:` template, so a corpus of bare
`NNNNNN.md` files configures `filename: "{id}.md"` and keeps that shape. A `template:` of the corpus's
own carries each value through a field;
[configuration.md](configuration.md#template-fields) lists them.

| Flag | Meaning |
| --- | --- |
| `--depends-on stringArray` | shorthand for `--edge depends-on=<ref>` (repeatable) |
| `--dry-run` | print what would be written and write nothing |
| `--edge stringArray` | declared edge to add as `<type>=<ref>` (repeatable) |
| `--edge-attr stringArray` | edge attribute as `<type>.<key>=<value>` or `<type>@<ref>.<key>=<value>` (repeatable) |
| `--fixture string` | create the ruleid/ and ok/ fixture of a rule instead of a document |
| `--fixtures string` | directory `--fixture` writes the fixture into (default "lint") |
| `--id string` | identifier to create the document under, instead of the next free one |
| `--kind string` | kind of document to create, on a corpus that declares kinds |
| `--retract stringArray` | retracts: entry as `<from>,<edge>,<to>` (repeatable) |
| `--supersedes stringArray` | shorthand for `--edge supersedes=<ref>` (repeatable) |

- **`--edge`, `--edge-attr`, `--retract`**: `--edge <type>=<ref>` writes any edge declared in
  `edges:` (`--supersedes` and `--depends-on` are shorthands). `--edge-attr <type>.<key>=<value>`
  applies an attribute to every reference under `<type>`, while `--edge-attr <type>@<ref>.<key>=<value>`
  targets one specific reference (winning over type-wide defaults); all attributes are checked
  against `attrs:` (`required`, `type`, `one_of`) before writing. `--retract <from>,<edge>,<to>`
  adds a `retracts:` entry. Invalid flags, undeclared edges or attributes, missing required
  attributes, rejected values, and non-ID-shaped endpoints fail with exit `2`.
- **Section skeleton**: when no custom `template:` is set and `sections.required` is declared
  (top-level or per-kind), `docdag new` appends empty headings for each required section (using the
  first `|` alternative at `sections.level`, defaulting to `##`) in declared order.

`--dry-run` runs every computation, writes nothing and prints the plan, as `create <id> <path>`
followed by one `rewrite <path> status: superseded` line each, or as JSON under `--format json`. It
exits exactly as the real run would, so it is a safe way to see what a creation would cost. The
plan names its files the way a finding does, relative to the working directory, and its JSON always
carries `exists` — `true` when the corpus already holds the document and nothing would be written,
where the text form says `exists` instead of `create`.

`--id <ref>` creates the document under a chosen identifier instead of the next free one, and is
**required** whenever a single-kind corpus declares top-level `id:` (exit `2` if omitted) or a kind
declares `kinds.<k>.id` (exit `1` if omitted). If that identifier already names a document with the
same title, `new` prints its path and writes nothing, so re-running an agent's command is harmless;
a different title under that identifier is an error. `new` also refuses to run at all while the
corpus carries an `id_collision`.

### What new checks before it writes

A template is free text, so `new` reads the rendered document back with the parser every other
command uses, and compares it with what was asked for. `--dry-run` runs the same check, prints the
same messages and exits with the same code. The messages go to stderr; stdout keeps to the path or
the plan.

| What the document does not carry | Outcome |
| --- | --- |
| a requested edge, edge attribute or retraction, or the identifier | exit 3, nothing is written and no predecessor is rewritten |
| the opening status, when the request supersedes something | the same: whether a predecessor is rewritten was decided on that status |
| the opening status, when it does not | `warning:`, the document is written |
| a title the template never writes, or the date | `warning:`, the document is written |
| a title the template writes and YAML reads as something else, or frontmatter that does not parse | exit 3, nothing is written |
| a file name that no command would read as a document | exit 2 when another title would do, exit 3 when no title would satisfy `filename:`; nothing is written |

Each message names the template and the field to write. A corpus whose template holds no fields at
all can still create documents that request no edge, with a warning for what is left to type in:

```console
$ docdag new "Pool connections"
warning: template docs/adr/template.md drops from the frontmatter: title "Pool connections" (write {{ .TitleBlock }})
warning: template docs/adr/template.md drops from the frontmatter: date 2026-09-02 (write date: {{ .Date }})
docs/adr/0003-pool-connections.md
$ docdag new "Pool connections" --depends-on 0002 --dry-run
Error: create document: template docs/adr/template.md drops from the frontmatter: depends-on 0002 (write {{ .EdgeBlock }}); title "Pool connections" (write {{ .TitleBlock }}); date 2026-09-02 (write date: {{ .Date }}); nothing was written: docdag: invalid configuration
```

### new --kind

A corpus that declares [`kinds:`](configuration.md#kinds) needs `--kind <name>`: which kind to
create, under which identity rules and from which template, has no default answer. The document is
written into that kind's directory, and its frontmatter is what the kind's own declarations call
for — the identifier where the kind declares an `id:` pattern, the kind, the title, the first word
of the kind's `status_values`, today's date:

```console
$ docdag new "Runs are recorded with their seed" --kind clause --id UZ-V-007
spec/clauses/UZ-V-007.md
```

```yaml
---
id: UZ-V-007
kind: clause
title: Runs are recorded with their seed
status: proposed
date: 2026-09-02
# modality: <MUST|MUST_NOT|SHOULD|SHOULD_NOT|MAY>
# supersedes:
#   - {ref: <clause|premise>, reason: <recurrence|premise-collapse|conflict|vocabulary>}
# premise:
#   - <premise>
# rationale:
#   - <principle>
# counterexample:
#   - <pm>
# about:
#   - <topic>
# excepts:
#   - {ref: <clause>, scope: <string>}
# interop:
#   - <clause>
---
```

A field the kind requires, or whose value comes from a closed `one_of`, is offered first as a
commented stub naming the vocabulary. The edges the kind may declare — the ones whose `from:` names
it, and the ones constrained to no kind at all — follow as stubs naming what each reaches and the
attributes it requires. A stub is a comment rather than a key because a key present and naming
nothing is the `empty_edge` finding, and a placeholder written as a value would be an
`unknown_field_value`: the point is to show what the configuration offers, not to hand back a
document whose first validation is a mistake nobody made. A kind that answers to no status
vocabulary gets no `status:` key rather than an invented value.

What a created document is still missing is what only its author knows: under the `spec` preset a
new clause has to state its `modality:` and name the subject it is `about:`, so its first `validate`
reports a `missing_field` and a `cardinality` against the two stubs above and nothing else — every
other document in the corpus reads exactly as it did.

`--id` is **required** for a kind (or single-kind corpus) that declares an `id:` pattern: a pattern
is a spelling, not a sequence, so there is no next identifier to take, and one the pattern rejects is
an error. A kind that declares no pattern keeps the digit-run identity, and `new --kind` counts up
from the highest identifier *that kind* holds. Naming a kind the configuration does not declare, and
passing `--kind` to a corpus that declares no kinds at all, are both errors (exit 1). `--dry-run`,
`--format json` and the identifier rules above work exactly as they do without `--kind`.

An edge that declares `required: true` attributes needs `--edge-attr` alongside `--edge` (or
`--supersedes`/`--depends-on`); missing required attributes exit `2` with the exact `--edge-attr`
flag to add.

### new --fixture

The other thing `new` writes is a corpus rather than a document: the pair
[`lint --fixtures`](#lint) reads as its third layer.

`docdag new --fixture <rule>` writes the skeleton of a rule's fixture under `lint/<rule>/`, derived
from the rule's own condition: the documents that satisfy one alternative of it in `ruleid/`, and
the same documents with one literal of that alternative broken in `ok/`. Identifiers, kinds and
directories come from the configuration, so a generated document is one the corpus would accept —
on a corpus that declares `kinds:`, each document lands in its kind's own directory under the
fixture.

```console
$ docdag new --fixture orphan_must
lint/orphan_must/ruleid/spec/clauses/UZ-A-000.md
lint/orphan_must/ok/spec/clauses/UZ-A-000.md
lint/orphan_must/ok/spec/conform/b.md
```

It generates what it can derive and says what it cannot. A condition resting on a degree threshold,
a `subset_of`, a projection or an edge `target:` is satisfiable in more ways than a generator should
choose between; the layout is written anyway and the documents carry a `<!-- TODO: … -->` naming
what is left. Every generated fixture is read back before it is written, so a skeleton with no TODO
in it is one `docdag lint --fixtures` already accepts. A file that exists is never overwritten, so
running it again fills in what a first run could not and leaves hand-written fixtures alone.

`--fixtures <dir>` writes somewhere other than `lint/`. `--format json` answers with
`{"schema_version": 1, "paths": [...]}`.

## hook

`docdag hook` handles Claude Code and Antigravity hook events in-process by reading the hook
payload JSON from stdin and enforcing each host's stdout, stderr, and exit-code contract (invoked
through the thin POSIX shims under `scripts/`, with no `jq` dependency). It has no command-specific
flags beyond `-h, --help` and global flags.

| Subcommand | Meaning |
| --- | --- |
| `docdag hook claude session-start` | Handle Claude Code `SessionStart` hook (`docdag prime` when a corpus is present) |
| `docdag hook claude pre-tool-use` | Handle Claude Code `PreToolUse` hook (`Read\|Glob\|Grep\|Bash`; per-session/target deduplication; honors `DOCDAG_HOOK_STRICT=1` on `Bash`) |
| `docdag hook claude post-tool-use` | Handle Claude Code `PostToolUse` hook (`Edit\|Write`; nested `docdag.yaml` discovery; exits 2 on findings or errors) |
| `docdag hook agy session-start` | Handle Antigravity `SessionStart` hook (emits `injectSteps` JSON) |
| `docdag hook agy post-tool-use` | Handle Antigravity `PostToolUse` hook (validates edits, queues deduplicated read/command hints, always prints `{}`) |
| `docdag hook agy post-invocation` | Handle Antigravity `PostInvocation` hook (drains queued hints into `injectSteps` JSON) |

## JSON headers

Every JSON-emitting object output carries `schema_version` (and `preset_version` where the
configuration names one). `validate --format json` and `context --format json` are at
`schema_version: 2`; `lint` (which also carries `"kind": "lint"`), `diff`, `prime`, `prime --hint` /
`--hint-command`, `stats`, `stats --fields`, `export --format json`, `new`, `new --dry-run`,
`new --fixture`, and `query`/`resolve` with `--format json --envelope` (`{"schema_version": 1, ...,
"results": [...]}`) are all at `schema_version: 1`. Bare `query --format json` and `resolve --format
json` (without `--envelope`) remain bare arrays of records for backwards compatibility. The text,
`md`, `github` and `rdjson` formats are unversioned: a header is a JSON affair.

Those reports also carry `as_of` (on commands that evaluate a day) and `at` (where `--at` named a
revision). `export --format json` and `stats --fields --format json` carry `preset_version` and
`at`; `stats`, `validate`, `context`, `lint`, `diff`, `prime`, and `query`/`resolve --envelope`
carry `preset_version`, `as_of`, and `at`. They are what makes a report reproducible: the same
documents, read at the same revision, asked about the same day, answer the same way.

```console
$ docdag validate --format json --at v1.2.0 --as-of 2026-06-01 | head -5
{
  "schema_version": 2,
  "preset_version": 3,
  "as_of": "2026-06-01",
  "at": "v1.2.0",
```

The text reports carry the day only where some kind declares a `period:` — on the `OK:` line, or on
a closing `as of <day>` line where the corpus failed; `stats` writes it as a row of its own, `as of
<day>`, above the counts it qualifies. A corpus that answers the same on every day has no day worth
printing, so an `adr` corpus's text output is exactly what it was.
