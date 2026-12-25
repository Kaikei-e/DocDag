---
name: docdag
description: "Read, query, search, create, link (depends-on/supersedes), supersede, delegate around, or validate ADRs, architecture decision records, decision logs, or normative spec clauses (docs/adr/, docs/ADR/, docs/decisions/, spec/, docdag.yaml). Use instead of Glob/Grep/Read or shell grep/sed/cat/head/ls/find on managed directories: what decisions are in force/binding, reading full sections (including tables), inspecting frontmatter conventions, checking dependencies before linking edges, briefing workers, branch diff of decisions, or why validation failed."
---

# docdag

Do NOT `Glob`, `Grep`, `Read`, or run shell `grep`/`sed`/`cat`/`head`/`ls`/`find` across managed ADR or spec directories (`docs/adr/`, `docs/ADR/`, `docs/decisions/`, `spec/`) to discover active decisions, inspect frontmatter conventions, read sections, or follow links — one `docdag` command replaces a fan-out of file reads and preserves supersession, retraction, and graph semantics.

`docdag` treats Markdown documents with YAML frontmatter as a typed directed graph across both the `adr` preset (single directory) and `preset: spec` (multi-kind normative corpora).

## Command routing

| Question or task | Command |
| --- | --- |
| Orient on corpus layout, fields, sections & health | `docdag prime` |
| Read a record + resolved successor + neighbors + Decision excerpt | `docdag context <ref>` (ID or managed file path) |
| Read a specific section in full (tables, lists, code blocks) | `docdag context <ref> --section <heading>` (never dropped; truncated with `--budget 0` marker if large) |
| List what is in force right now (with titles) | `docdag query --binding --fields id,title,status` |
| Filter binding records by a declared field | `docdag query --binding --where <key>=contains:<val> --fields id,title` |
| Inspect frontmatter keys & conventions across the corpus | `docdag stats --fields` / `docdag query --binding --fields id,title,<key>` |
| What will be in force on a day / at a tag | `docdag query --binding --as-of YYYY-MM-DD` / `--at v1.2.0` |
| What replaced this decision | `docdag resolve <ref> --fields id,title,status` |
| What rests on / depends on this decision (impact) | `docdag query <ref> --ancestors --fields id,title,status` |
| What does this decision rest on | `docdag query <ref> --descendants --fields id,title,status` |
| Create or supersede a record | `docdag new "<title>" [--edge <type>=<ref>] [--edge-attr <spec>] [--retract <from>,<edge>,<to>]` (or `--supersedes`/`--depends-on`, `--kind`, `--id`) |
| Check corpus / check only your edit | `docdag validate` / `docdag validate --touching <path>` |
| Why a conflict is suppressed | `docdag validate --show-suppressed` |
| Graph & binding delta on a branch | `docdag diff origin/main` |
| Lint `docdag.yaml` rules | `docdag lint` |
| Corpus shape & degree statistics | `docdag stats` |

## Playbooks

Follow these ordered checklists when working in a repository with a DocDag corpus. Do not skip earlier gates to jump straight to editing or delegation.

### Playbook 1: Before starting implementation or delegating to workers

1. **Orient**: Run `docdag prime` to see managed directories/kinds, declared fields, required sections, and current validation health.
2. **List binding constraints**: Run `docdag query --binding --fields id,title,status` (add `--where <key>=contains:<val>` when fields such as `affected_services` or `tags` are declared).
3. **Read relevant decisions**: Run `docdag context <ref>` for every binding record that touches the design area, and `docdag context <ref> --section <heading>` whenever budgets, error-code tables, or consequences live under another heading.
4. **Orchestrator / worker-brief gate**: Ground the design yourself **before** spawning subagents or worker tasks. Never defer reading ADRs to a final documentation pass. Include the verified constraints and exact prerequisite `docdag context <id>` commands at the top of each worker brief so workers read the standing decisions first.

### Playbook 2: Authoring, linking, or superseding a decision record

1. **Check active records & frontmatter schema**: Run `docdag query --binding --fields id,title,status` and `docdag stats --fields`. Do not run `head`/`sed` on sample files to guess frontmatter keys.
2. **Read-before-linking gate (mandatory)**: Before writing any ID into `depends-on`, `supersedes`, or any other typed edge — and for every existing record you will touch — run `docdag context <id>` (plus `--section <heading>` when needed) and read its actual Decision and constraints. **A title in `query --binding` is a proxy, never proof of what a decision requires or forbids.**
3. **Scaffold & write without renumbering**: Run `docdag new "<title>" [--supersedes <ref>] [--depends-on <ref>]` (on multi-kind corpora, pass `--kind <kind>` and `--id <id>` when required), fill the body's required sections, and state the concrete relationship to every linked ID in Context/Decision so body and edges agree. The title, the date and every requested edge are `new`'s to write: a requested edge missing from the new file is an **error, never a blank to fill in by hand**. When `new` exits `3` it wrote nothing and names the field the corpus's `template:` lacks (such as `{{ .EdgeBlock }}`): add it there and run the command again. A commented stub (`# supersedes:`) only offers an edge you did not request.
4. **Verify (prove it works)**: Run `docdag validate --touching <path>` and fix every finding. Before committing or opening a PR, run `docdag diff origin/main` to confirm the exact edge, status, and binding-count delta.

Never edit a document's identifier or renumber files: identity comes from the file's digit run or kind pattern, so renaming silently rewrites the graph.

> Project-local ADR writer skills should embed Step 2 ("run `docdag context <id>` for every `depends-on` / `supersedes` target and read its Decision before declaring the edge") directly into their drafting checklist.

## Red Flags (stop and switch to `docdag`)

| Rationalization | What goes wrong | Run instead |
| --- | --- | --- |
| "I already know the file and search term, so `grep` / `cat` is faster" | Raw file reads miss `resolves to` (superseded!), active `retracts`, and typed-edge neighbors; you risk citing an obsolete record | `docdag context <ref>` or `docdag context <ref> --section <heading>` (returns the full section including tables and lists; `--budget 0` if large) |
| "I only need frontmatter conventions, so I'll `sed` / `head` 3 files" | Samples an arbitrary subset and misses declared or deprecated schema keys | `docdag stats --fields` and `docdag query --binding --fields id,title,status,<key>` |
| "The title in `query --binding` is enough to pick `depends-on`" | Titles omit scope, exceptions, and existing design boundaries, leading to false contradictions in Context/Decision | `docdag context <id>` for every candidate target; verify its Decision before adding the edge |
| "I'll read ADRs later when writing the ADR (just put `docdag` commands in worker briefs)" | Implementation and worker slices drift from standing decisions before anyone reads them | Run Playbook 1 before implementing or delegating |

## Context & query usage

`docdag context <ref>` accepts either an ID (`0001`, `ADR-1`, `UZ-V-001`) or a managed file path (`docs/adr/0001-use-postgres.md`, `spec/clauses/UZ-V-001.md`). It prints the record, any resolved successor, normative neighbors, suppressed conflicts, retractions, and typed-edge neighbors. Without `--section`, it extracts a Decision excerpt (falling back across `Decision Outcome`, localized headings, and lead paragraphs for spec clauses). With explicit `--section <heading>`, `<ref>`'s section is **never dropped** — neighbor excerpts are dropped first, and if `<ref>` still exceeds `--budget` (default `2000`, counted as 1 width unit per narrow/ASCII rune and 2 per wide/CJK rune, 4 units per token; pass `--budget 0` for unbounded), it is truncated at a line boundary with a `--budget 0` marker (and `"truncated": true` in JSON), while keeping neighbors to their first paragraph. Other useful flags: `--depth 2`, `--edge <type>`, `--all` (include non-binding nodes), `--budget 600`, `--format md|json`.

`docdag query` without a reference lists the binding set, exactly as `docdag query --binding` does; `--ancestors`, `--descendants`, `--edge` and `--include-refs` need a reference. It accepts `--fields <cols>` for tab-separated columns (`-` for unwritten keys, comma-joined lists), `--format json` for all projections and declared fields (`--envelope` wraps results in a versioned object), and repeatable `--where <key>=<op>:<value>` filters (ANDed; ops `eq`, `not`, `contains`, `not_contains`, `subset_of`).

## Vocabulary

- **ref**: any identifier (`339`, `0339`, `ADR-339`) or managed file path (`docs/adr/0339-use-postgres.md`); digit-run IDs zero-pad to configured width, while patterned kinds (`UZ-V-001`) match verbatim.
- **binding**: `accepted` and in force with no `accepted` or `superseded` successor (`proposed` or `withdrawn` never un-binds an `accepted` record); `spec` projects `modality` alongside `id`.
- **kind**: under `kinds:` in `docdag.yaml`, directory determines document kind and ID rules (`spec/clauses/UZ-V-001.md` is a `clause`).
- **modality**: clause strength (`MUST`, `MUST_NOT`, `SHOULD`, `SHOULD_NOT`, `MAY`), printed by `query --binding` when declared.
- **as-of**: under `period:`, `--as-of YYYY-MM-DD` evaluates active dates on that day; `--at <rev>` reads from git revision `<rev>`.
- **resolve**: walks `supersedes` forward to standing successors (and reports non-binding pending successors).
- **typed edge**: relation in frontmatter (`supersedes:`, `depends-on:`) or derived (`status: superseded by 0003`) that carries DAG invariants.
- **reference layer**: plain body links (`[[0042]]`, `[0042](0042-x.md)`); unvalidated unless `references.dangling` is set, surfaced via `--include-refs`.
- **retracts**: frontmatter list of `{from, edge, to}` mappings on an `accepted` (or `superseded`) record that removes an earlier typed edge without mutating closed history.
- **finding**: `<path>:<line>: <SEVERITY> <rule> ...`, often with a `fix:` line; `--show-suppressed` prints conflicts defeated by an `excepts` edge.

## Reading a finding

```
docs/decisions/0001-serve-images.md:3: ERROR status_drift 0001: has inbound supersedes but status is not superseded
  fix: set status: superseded in docs/decisions/0001-serve-images.md
```

`validate` exits `1` on errors, `2` on usage mistakes, and `3` when config/directories cannot be read (including 0 matched docs or directory case mismatches). Validation fails closed: unknown config keys fail with line numbers, stray `.md` files report `unmanaged_file`, and opt-in `sections:` checks `missing_section` / `section_order`.

## Changing docdag.yaml

`validate` never lints rules; run `docdag lint` after editing `docdag.yaml` (layer 1 reads config only), `docdag lint --corpus` to test rules against the vault, or `docdag lint --fixtures lint/` (`--all` runs all three; `docdag new --fixture <rule>` scaffolds `ruleid/` and `ok/` fixtures). `lint` exits `1` on errors, `2` on warnings alone, `3` on invalid config.

## Setup

Install `docdag` (`go install github.com/Kaikei-e/DocDag/cmd/docdag@v0.10.0`) and allow it in `.claude/settings.json`:

```json
{
  "permissions": {
    "allow": ["Bash(docdag *)"]
  }
}
```

This plugin supports both Claude Code and Antigravity (`agy`). Both platforms invoke thin POSIX shims (`scripts/*.sh`) that delegate in-process to `docdag hook <claude|agy> <event>` with no `jq` dependency and discover the nearest `docdag.yaml` up to the git repository root (supporting nested monorepo corpora). In Claude Code it registers three hooks: `SessionStart`, `PreToolUse` on `Read|Glob|Grep|Bash` (non-blocking `additionalContext` deduplicated per session and target, or set `DOCDAG_HOOK_STRICT=1` to deny raw `Bash` reads without deduplication while keeping `Read` advisory), and `PostToolUse` on `Edit|Write` (validating managed `.md` files and linting `docdag.yaml` by basename, failing closed with exit `2` on findings). In Antigravity it registers `SessionStart`, `PostToolUse` on edits plus reads/`run_command` (deduplicated per target), and `PostInvocation` to inject queued messages.
