# DocDag — Decision & Specification Graph

When the workspace (or a nested subdirectory) contains `docdag.yaml` or a decision/spec directory (`docs/adr`, `docs/ADR`, `docs/decisions`, `spec/`) and `docdag` is on `PATH`:

## Grounding first (before implementation or delegation)

- Do NOT `Glob`, `Grep`, `Read`, or run shell `grep`/`sed`/`cat`/`head`/`ls`/`find` across managed ADR/spec directories to discover decisions, inspect frontmatter, or follow links — ask `docdag` first.
- Collect binding context **before** writing code or spawning worker subagents (do not defer reading ADRs to a post-hoc documentation pass):
  - `docdag prime` — inspect corpus layout, declared fields, required sections, and validation health.
  - `docdag query --binding --fields id,title,status` — list all active/binding records with titles (add `--where <key>=<op>:<val>` for declared fields; use `docdag stats --fields` for frontmatter conventions).
  - `docdag context <ref>` — read a document, its resolved successor, typed-edge neighbors, and Decision excerpt in one call (accepts ID or managed file path).
  - `docdag context <ref> --section <heading>` — quote a specific heading in full for `<ref>` (including tables, lists, subheadings, and code blocks; never dropped, truncated with a `--budget 0` marker if it exceeds `--budget`).
  - `docdag resolve <ref> --fields id,title,status` — find the current binding successor of a superseded record.
  - `docdag query <ref> --ancestors|--descendants --fields id,title,status` — impact and dependency analysis.
- When delegating work to subagents, include grounded decision constraints and exact `docdag context <id>` prerequisites in the worker brief.

## Creating, linking, and editing records

- **Read before linking (hard gate)**: Never choose `depends-on`, `supersedes`, or any typed edge from titles alone. Run `docdag context <id>` (and `--section <heading>` when needed) for **every** candidate target and read its Decision/constraints before declaring the edge.
- `docdag new "<title>" [--edge <type>=<ref>] [--edge-attr <spec>] [--retract <from>,<edge>,<to>]` (or `--supersedes`, `--depends-on`, `--kind <kind> --id <id>`) — create or supersede a record without renumbering. A requested edge missing from the new file is an error, not a blank to fill in by hand: on exit `3`, add the field it names to the corpus's `template:` and run it again.
- State the concrete relationship to each linked record in the body (Context / Decision), not only in frontmatter.
- After editing a managed Markdown file, run `docdag validate --touching <path>` (and `docdag diff origin/main` before finishing a branch).
- After editing `docdag.yaml`, run `docdag lint`.
- Never edit document IDs or renumber existing records.
