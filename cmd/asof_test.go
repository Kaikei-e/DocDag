package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kaikei-e/DocDag/config"
	"github.com/Kaikei-e/DocDag/internal/brief"
	"github.com/Kaikei-e/DocDag/internal/render"
)

// The corpus the as-of tests are written against: an ADR corpus that declares a
// period, with the binding projection ADR-0005 D4 gives an adr user who adopts
// one. 0001 binds today and 0002 takes over on the day it is dated, which is
// the one thing a period changes about a listing.
const (
	testPeriodConfig = `preset: adr
period: {from: date}
projections:
  - name: has_inforce_successor
    when: {via_inbound: {edge: supersedes, attr: {in_force: {eq: "true"}, status: {eq: accepted}}}}
  - name: accepted_unsuperseded
    when:
      attr: {status: {eq: accepted}, in_force: {eq: "true"}}
      not: {attr: {has_inforce_successor: {eq: "true"}}}
binding: accepted_unsuperseded
rules: []
`
	testCurrentDocument = "---\ntitle: Serve images from the application\nstatus: accepted\ndate: 2026-01-01\n---\n\n" +
		"# Serve images from the application\n"
	testFutureDocument = "---\ntitle: Serve images from a CDN\nstatus: accepted\ndate: 2027-01-01\nsupersedes:\n  - \"0001\"\n---\n\n" +
		"# Serve images from a CDN\n"
)

// testPeriodCorpus is that corpus on disk, with the caller standing in it.
func testPeriodCorpus(t *testing.T) string {
	t.Helper()
	return writeDocs(t, map[string]string{
		"docdag.yaml": testPeriodConfig,
		"docs/adr/0001-serve-images-from-the-application.md": testCurrentDocument,
		"docs/adr/0002-serve-images-from-a-cdn.md":           testFutureDocument,
	})
}

func TestAsOfFlagAndEnvironment(t *testing.T) {
	dir := testPeriodCorpus(t)

	t.Run("the flag names the day", func(t *testing.T) {
		t.Chdir(dir)

		got := run(t, "query", "--binding", "--as-of", "2027-01-01")

		assertExit(t, got, 0)
		assertLines(t, "binding", lines(got.stdout), []string{"0002"})
	})

	t.Run("the environment names it where no flag does", func(t *testing.T) {
		t.Chdir(dir)
		t.Setenv(envAsOf, "2027-01-01")

		got := run(t, "query", "--binding")

		assertExit(t, got, 0)
		assertLines(t, "binding", lines(got.stdout), []string{"0002"})
	})

	t.Run("the flag wins over the environment", func(t *testing.T) {
		t.Chdir(dir)
		t.Setenv(envAsOf, "2027-01-01")

		got := run(t, "query", "--binding", "--as-of", "2026-06-01")

		assertExit(t, got, 0)
		assertLines(t, "binding", lines(got.stdout), []string{"0001"})
	})

	t.Run("a day that is not a date is a usage error", func(t *testing.T) {
		t.Chdir(dir)

		got := run(t, "query", "--binding", "--as-of", "next tuesday")

		assertExit(t, got, 2)
		if !strings.Contains(got.stderr, "YYYY-MM-DD") {
			t.Errorf("stderr = %q, want it to name the spelling a day takes", got.stderr)
		}
	})

	t.Run("an environment day that is not a date says which one it read", func(t *testing.T) {
		t.Chdir(dir)
		t.Setenv(envAsOf, "soon")

		got := run(t, "query", "--binding")

		assertExit(t, got, 2)
		if !strings.Contains(got.stderr, envAsOf) {
			t.Errorf("stderr = %q, want it to name the environment variable it read", got.stderr)
		}
	})
}

// TestQueryTheBindingSetAtAFutureDay is ADR-0005's own example: the day the
// successor takes over is a question a caller can ask before it arrives.
func TestQueryTheBindingSetAtAFutureDay(t *testing.T) {
	dir := testPeriodCorpus(t)
	t.Chdir(dir)

	t.Run("today the successor has not begun", func(t *testing.T) {
		got := run(t, "query", "--binding", "--as-of", "2026-06-01")

		assertExit(t, got, 0)
		assertLines(t, "binding", lines(got.stdout), []string{"0001"})
	})

	t.Run("on the day it begins, membership flips", func(t *testing.T) {
		got := run(t, "query", "--binding", "--as-of", "2027-01-01")

		assertExit(t, got, 0)
		assertLines(t, "binding", lines(got.stdout), []string{"0002"})
	})

	t.Run("resolve answers the same day the listing does", func(t *testing.T) {
		// The asymmetry ADR-0005 set out to remove: `resolve` walked to the
		// successor while `--binding` still held the predecessor.
		before := run(t, "resolve", "0001", "--as-of", "2026-06-01")
		after := run(t, "resolve", "0001", "--as-of", "2027-01-01")

		assertLines(t, "resolved before", lines(before.stdout), []string{"0001"})
		assertLines(t, "resolved after", lines(after.stdout), []string{"0002"})
	})
}

func TestValidateAsOfDefaultsToTheCommitterDate(t *testing.T) {
	t.Run("inside a repository the day belongs to the commit", func(t *testing.T) {
		dir := gitRepoAt(t, "2026-05-04", map[string]string{
			"docdag.yaml": testPeriodConfig,
			"docs/adr/0001-serve-images-from-the-application.md": testCurrentDocument,
		})
		t.Chdir(dir)

		got := run(t, "validate", "--format", "json")

		assertExit(t, got, 0)
		report := decodeJSON[render.Report](t, got.stdout)
		if report.AsOf != "2026-05-04" {
			t.Errorf("as_of = %q, want the day the commit carries: a gate answers for the commit, not for the clock", report.AsOf)
		}
	})

	t.Run("outside a repository it is the day the run happens on", func(t *testing.T) {
		dir := writeDocs(t, map[string]string{
			"docdag.yaml": testPeriodConfig,
			"docs/adr/0001-serve-images-from-the-application.md": testCurrentDocument,
		})
		t.Chdir(dir)

		got := run(t, "validate", "--format", "json")

		assertExit(t, got, 0)
		if decodeJSON[render.Report](t, got.stdout).AsOf == "" {
			t.Error("as_of is empty, want the day the run happens on where there is no commit to read")
		}
	})

	t.Run("a corpus without periods says nothing about the day in its text report", func(t *testing.T) {
		// The text report is what a person reads, and a corpus that answers the
		// same on every day has no day worth printing.
		dir := writeDocs(t, map[string]string{
			"docs/adr/0001-serve-images-from-the-application.md": testAcceptedDocument,
		})
		t.Chdir(dir)

		got := run(t, "validate")

		assertExit(t, got, 0)
		if strings.Contains(got.stdout, "as of") {
			t.Errorf("stdout = %q, want no as-of line without a period", got.stdout)
		}
	})
}

func TestAtReadsTheDocumentsOfARevision(t *testing.T) {
	dir := gitRepoAt(t, "2026-05-04", map[string]string{
		"docdag.yaml": testPeriodConfig,
		"docs/adr/0001-serve-images-from-the-application.md": testCurrentDocument,
	})
	// The second revision adds the successor, so the two revisions disagree
	// about what the vault holds and the two days disagree about what binds.
	successor := filepath.Join(dir, "docs", "adr", "0002-serve-images-from-a-cdn.md")
	if err := os.WriteFile(successor, []byte(testFutureDocument), 0o600); err != nil {
		t.Fatalf("write the second revision: %v", err)
	}
	git(t, dir, "add", "-A")
	gitCommit(t, dir, "2026-06-05", "the second revision")
	t.Chdir(dir)

	t.Run("the working tree holds both documents", func(t *testing.T) {
		got := run(t, "query", "--binding", "--as-of", "2027-01-01")

		assertExit(t, got, 0)
		assertLines(t, "binding", lines(got.stdout), []string{"0002"})
	})

	t.Run("the first revision held one", func(t *testing.T) {
		// Transaction time on its own: at that revision the vault said nothing
		// about a successor, so 0001 binds however far ahead the day is.
		got := run(t, "query", "--binding", "--at", "HEAD~1", "--as-of", "2027-01-01")

		assertExit(t, got, 0)
		assertLines(t, "binding", lines(got.stdout), []string{"0001"})
	})

	t.Run("the two axes are independent", func(t *testing.T) {
		// The bitemporal question: what the vault at this revision said was in
		// force on that day. The revision holds both documents, and on the
		// earlier day the successor has not begun.
		got := run(t, "query", "--binding", "--at", "HEAD", "--as-of", "2026-06-01")

		assertExit(t, got, 0)
		assertLines(t, "binding", lines(got.stdout), []string{"0001"})
	})

	t.Run("the report names the revision it read", func(t *testing.T) {
		got := run(t, "validate", "--format", "json", "--at", "HEAD~1")

		report := decodeJSON[render.Report](t, got.stdout)
		if report.At != "HEAD~1" {
			t.Errorf("at = %q, want the revision the documents were read from", report.At)
		}
		if report.Summary.Documents != 1 {
			t.Errorf("documents = %d, want the one the first revision held", report.Summary.Documents)
		}
		// The paths name the revision's own files rather than a temporary
		// directory nobody can open.
		if strings.Contains(got.stdout, os.TempDir()) {
			t.Errorf("report = %s, want the revision's paths rather than the tree it was written into", got.stdout)
		}
	})

	t.Run("a revision git cannot resolve is a setup error", func(t *testing.T) {
		got := run(t, "validate", "--at", "no-such-revision")

		assertExit(t, got, 3)
		if got.stderr == "" {
			t.Error("stderr is empty, want a diagnostic naming the revision")
		}
	})
}

// TestAtRefusesTheHistoryCheck draws the other line: --immutable-since compares
// the working tree against a base, and --at replaces the working tree.
func TestAtRefusesTheHistoryCheck(t *testing.T) {
	t.Chdir(gitRepo(t, map[string]string{
		"docs/adr/0001-serve-images-from-the-application.md": testAcceptedDocument,
	}))

	got := run(t, "validate", "--immutable-since", "HEAD", "--at", "HEAD")

	assertExit(t, got, 2)
	if !strings.Contains(got.stderr, flagImmutableSince) {
		t.Errorf("stderr = %q, want it to name the two flags that disagree", got.stderr)
	}
}

// TestAtReadsAMultiKindCorpus: --at reroots every kind's directory, not one, so
// a corpus that keeps its documents in a directory per kind is readable at a
// revision exactly as a single-kind one is.
func TestAtReadsAMultiKindCorpus(t *testing.T) {
	config := `preset: adr
kinds:
  clause:
    dir: spec/clauses
    id: '^UZ-[A-Z]-\d{3}$'
    period: {from: date}
  conform:
    dir: spec/conform
    id: '^conform/[a-z0-9-]+$'
edges:
  - {name: supersedes, key: supersedes, acyclic: true, direction: forward}
  - {name: enforces, key: enforces, direction: forward, from: [conform], to: [clause]}
rules: []
projections: []
`
	clause := "---\ntitle: Every claim carries evidence\nkind: clause\nstatus: accepted\ndate: 2026-01-01\n---\n\n# Every claim carries evidence\n"
	test := "---\ntitle: Check it\nkind: conform\nid: conform/uz-v-001\nenforces:\n  - UZ-V-001\ndate: 2026-01-02\n---\n\n# Check it\n"
	dir := gitRepoAt(t, "2026-05-04", map[string]string{
		"docdag.yaml":              config,
		"spec/clauses/UZ-V-001.md": clause,
		"spec/conform/uz-v-001.md": test,
	})
	// The second revision adds a clause the first does not hold, in the other
	// kind's directory.
	later := filepath.Join(dir, "spec", "clauses", "UZ-V-002.md")
	if err := os.WriteFile(later, []byte(strings.Replace(clause, "UZ-V-001", "UZ-V-002", 1)), 0o600); err != nil {
		t.Fatalf("write the second revision: %v", err)
	}
	git(t, dir, "add", "-A")
	gitCommit(t, dir, "2026-06-05", "the second revision")
	t.Chdir(dir)

	t.Run("the working tree holds three documents", func(t *testing.T) {
		got := run(t, "validate", "--format", "json")

		assertExit(t, got, 0)
		if n := decodeJSON[render.Report](t, got.stdout).Summary.Documents; n != 3 {
			t.Errorf("documents = %d, want the three the working tree holds", n)
		}
	})

	t.Run("the first revision held two, across both kinds", func(t *testing.T) {
		got := run(t, "validate", "--format", "json", "--at", "HEAD~1")

		assertExit(t, got, 0)
		report := decodeJSON[render.Report](t, got.stdout)
		if report.Summary.Documents != 2 {
			t.Errorf("documents = %d, want the two that revision held", report.Summary.Documents)
		}
		if report.Summary.Edges != 1 {
			t.Errorf("edges = %d, want the enforces edge, which needs both kinds rerooted", report.Summary.Edges)
		}
	})
}

func TestAtOutsideARepository(t *testing.T) {
	t.Chdir(writeDocs(t, map[string]string{
		"docs/adr/0001-serve-images-from-the-application.md": testAcceptedDocument,
	}))

	got := run(t, "validate", "--at", "HEAD")

	assertExit(t, got, 3)
	if !strings.Contains(got.stderr, "git repository") {
		t.Errorf("stderr = %q, want it to say there is no repository to read", got.stderr)
	}
}

// TestNewRefusesAt draws the line --at is on: it changes which documents are
// read, and `new` writes one.
func TestNewRefusesAt(t *testing.T) {
	t.Chdir(gitRepo(t, map[string]string{
		"docs/adr/0001-serve-images-from-the-application.md": testAcceptedDocument,
	}))

	got := run(t, "new", "Serve images from a CDN", "--at", "HEAD")

	assertExit(t, got, 2)
	if !strings.Contains(got.stderr, flagAt) {
		t.Errorf("stderr = %q, want it to name the flag that does not apply", got.stderr)
	}
}

func TestLintCorpusReadsTheDay(t *testing.T) {
	dir := testPeriodCorpus(t)
	t.Chdir(dir)

	t.Run("the corpus layer is evaluated at the day it was given", func(t *testing.T) {
		// The projection holds for whichever document is in force, so a lint
		// run about a future day reads a different corpus answer.
		got := run(t, "lint", "--corpus", "--format", "json", "--as-of", "2027-01-01")

		report := decodeJSON[render.LintReport](t, got.stdout)
		if report.AsOf != "2027-01-01" {
			t.Errorf("as_of = %q, want the day the run was given", report.AsOf)
		}
	})

	t.Run("the text report of a corpus run says which day", func(t *testing.T) {
		got := run(t, "lint", "--corpus", "--as-of", "2027-01-01")

		if !strings.Contains(got.stdout, "as of 2027-01-01") {
			t.Errorf("stdout = %q, want the closing line to carry the day", got.stdout)
		}
	})

	t.Run("a run that reads no corpus says nothing about a day", func(t *testing.T) {
		// Layer 1 answers about the configuration, which means the same thing
		// on every day.
		got := run(t, "lint", "--as-of", "2027-01-01")

		if strings.Contains(got.stdout, "as of") {
			t.Errorf("stdout = %q, want no day on a run that read no documents", got.stdout)
		}
	})
}

func TestStatsCarriesTheDay(t *testing.T) {
	dir := testPeriodCorpus(t)
	t.Chdir(dir)

	t.Run("json heads the counts with the day they are about", func(t *testing.T) {
		got := run(t, "stats", "--format", "json", "--as-of", "2027-01-01")

		assertExit(t, got, 0)
		report := decodeJSON[render.StatsReport](t, got.stdout)
		if report.AsOf != "2027-01-01" {
			t.Errorf("as_of = %q, want the day the counts are about", report.AsOf)
		}
		if report.Binding != 1 {
			t.Errorf("binding = %d, want the one document in force that day", report.Binding)
		}
	})

	t.Run("the text table carries a row for it", func(t *testing.T) {
		got := run(t, "stats", "--as-of", "2027-01-01")

		assertExit(t, got, 0)
		if !strings.Contains(got.stdout, "as of") {
			t.Errorf("stdout = %q, want an as-of row where the counts depend on the day", got.stdout)
		}
	})
}

func TestContextCarriesTheDay(t *testing.T) {
	dir := testPeriodCorpus(t)
	t.Chdir(dir)

	got := run(t, "context", "0001", "--format", "json", "--as-of", "2026-06-01")

	assertExit(t, got, 0)
	var brief struct {
		AsOf       string `json:"as_of"`
		At         string `json:"at"`
		ResolvesTo []struct {
			ID string `json:"id"`
		} `json:"resolves_to"`
	}
	if err := json.Unmarshal([]byte(got.stdout), &brief); err != nil {
		t.Fatalf("decode the brief %q: %v", got.stdout, err)
	}
	if brief.AsOf != "2026-06-01" {
		t.Errorf("as_of = %q, want the day the brief is about", brief.AsOf)
	}
	if brief.At != "" {
		t.Errorf("at = %q, want none: the brief was read from the working tree", brief.At)
	}
}

func TestAtReadsRevisionBodiesAndHeadings(t *testing.T) {
	const sectionsCfg = "preset: adr\ndir: docs/adr\nsections:\n  required: [\"Context\", \"Decision\"]\n  ordered: true\n"
	const revGoodDoc = "---\ntitle: Revision one storage\nstatus: accepted\ndate: 2026-01-01\n---\n\n" +
		"# Revision one storage\n\n## Context\n\nRevision one context.\n\n## Decision\n\nUse local SQLite in rev one.\n"
	const wtBrokenDoc = "---\ntitle: Working tree storage\nstatus: accepted\ndate: 2026-01-01\n---\n\n" +
		"# Working tree storage\n\n## Context\n\nWorking tree stripped the decision heading.\n"

	t.Run("validate --at reads revision headings after working tree edits or deletes the file", func(t *testing.T) {
		dir := gitRepoAt(t, "2026-05-04", map[string]string{
			"docdag.yaml":              sectionsCfg,
			"docs/adr/0001-storage.md": revGoodDoc,
		})
		t.Chdir(dir)

		docPath := filepath.Join(dir, "docs", "adr", "0001-storage.md")
		if err := os.WriteFile(docPath, []byte(wtBrokenDoc), 0o600); err != nil {
			t.Fatalf("edit working tree: %v", err)
		}

		wt := run(t, "validate")
		assertExit(t, wt, 1)
		if !strings.Contains(wt.stdout, "missing_section") {
			t.Fatalf("working tree validate = %q, want missing_section", wt.stdout)
		}

		rev := run(t, "validate", "--at", "HEAD")
		assertExit(t, rev, 0)
		assertPrefixes(t, "findings", findingLines(rev.stdout), nil)

		// Delete the file from the working tree; --at must still validate the revision snapshot.
		if err := os.Remove(docPath); err != nil {
			t.Fatalf("remove working tree doc: %v", err)
		}
		revAfterDelete := run(t, "validate", "--at", "HEAD")
		assertExit(t, revAfterDelete, 0)
		assertPrefixes(t, "findings", findingLines(revAfterDelete.stdout), nil)

		// Verify the graph built by loadCorpusAt carries the revision's body directly.
		cfg, err := config.ResolveBytes([]byte(sectionsCfg), config.Options{Root: dir})
		if err != nil {
			t.Fatalf("ResolveBytes: %v", err)
		}
		c, err := loadCorpusAt(cfg, "HEAD")
		if err != nil {
			t.Fatalf("loadCorpusAt: %v", err)
		}
		defer c.close()
		n, ok := c.graph.Node("0001")
		if !ok {
			t.Fatal("node 0001 missing from revision graph")
		}
		if !strings.Contains(n.Body, "Use local SQLite in rev one.") || n.BodyLine <= 0 {
			t.Errorf("node body = %q (line %d), want revision one body", n.Body, n.BodyLine)
		}
	})

	t.Run("validate --at still reports missing sections fixed only in the working tree", func(t *testing.T) {
		dir := gitRepoAt(t, "2026-05-04", map[string]string{
			"docdag.yaml":              sectionsCfg,
			"docs/adr/0001-storage.md": wtBrokenDoc,
		})
		t.Chdir(dir)

		if err := os.WriteFile(filepath.Join(dir, "docs", "adr", "0001-storage.md"), []byte(revGoodDoc), 0o600); err != nil {
			t.Fatalf("fix working tree: %v", err)
		}

		assertExit(t, run(t, "validate"), 0)

		rev := run(t, "validate", "--at", "HEAD")
		assertExit(t, rev, 1)
		assertPrefixes(t, "findings", findingLines(rev.stdout), []string{
			"0001-storage.md:6: ERROR missing_section 0001:",
		})
	})

	t.Run("context --at reads the revision metadata and resolution after working tree changes", func(t *testing.T) {
		dir := gitRepoAt(t, "2026-05-04", map[string]string{
			"docdag.yaml":              "preset: adr\ndir: docs/adr\n",
			"docs/adr/0001-storage.md": revGoodDoc,
		})
		t.Chdir(dir)

		superseded := "---\ntitle: Working tree superseded title\nstatus: superseded\ndate: 2026-01-01\n---\n\n" +
			"# Working tree superseded title\n\n## Decision\n\nUse local SQLite in rev one.\n"
		successor := "---\ntitle: Use Postgres\nstatus: accepted\nsupersedes:\n  - \"0001\"\ndate: 2026-02-01\n---\n\n" +
			"# Use Postgres\n\n## Decision\n\nUse Postgres.\n"
		if err := os.WriteFile(filepath.Join(dir, "docs", "adr", "0001-storage.md"), []byte(superseded), 0o600); err != nil {
			t.Fatalf("rewrite 0001: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dir, "docs", "adr", "0002-postgres.md"), []byte(successor), 0o600); err != nil {
			t.Fatalf("write 0002: %v", err)
		}

		got := run(t, "context", "0001", "--at", "HEAD", "--format", "json")
		assertExit(t, got, 0)
		b := decodeJSON[brief.Brief](t, got.stdout)
		if b.At != "HEAD" {
			t.Errorf("at = %q, want HEAD", b.At)
		}
		if b.Ref.Title != "Revision one storage" || b.Ref.Status != "accepted" {
			t.Errorf("ref = %+v, want revision one title and accepted status", b.Ref)
		}
		if len(b.ResolvesTo) != 0 {
			t.Errorf("resolves_to = %+v, want empty at HEAD", b.ResolvesTo)
		}
	})
}

func TestAtConfigResolution(t *testing.T) {
	const bareDoc = "---\ntitle: First decision\nstatus: accepted\ndate: 2026-01-01\n---\n\n# First decision\n"
	const fullDoc = "---\ntitle: First decision\nstatus: accepted\ndate: 2026-01-01\n---\n\n# First decision\n\n## Context\n\nWhy.\n\n## Decision\n\nWhat.\n"
	const strictSectionsCfg = "preset: adr\ndir: docs/adr\nsections:\n  required: [\"Context\", \"Decision\"]\n"

	t.Run("uses revision config instead of stricter or renamed working-tree config", func(t *testing.T) {
		dir := gitRepoAt(t, "2026-05-04", map[string]string{
			"docdag.yaml":           "preset: adr\ndir: docs/v1\n",
			"docs/v1/0001-first.md": bareDoc,
		})
		// Commit 2 moves docs/v1 -> docs/adr and adds required sections.
		if err := os.RemoveAll(filepath.Join(dir, "docs", "v1")); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(dir, "docs", "adr"), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "docdag.yaml"), []byte(strictSectionsCfg), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "docs", "adr", "0001-first.md"), []byte(fullDoc), 0o600); err != nil {
			t.Fatal(err)
		}
		git(t, dir, "add", "-A")
		gitCommit(t, dir, "2026-06-05", "move dir and require sections")
		// Even a broken working-tree docdag.yaml must not block reading HEAD~1.
		if err := os.WriteFile(filepath.Join(dir, "docdag.yaml"), []byte("unknown_top_key: true\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Chdir(dir)

		got := run(t, "validate", "--at", "HEAD~1")
		assertExit(t, got, 0)
		if got.stderr != "" {
			t.Errorf("stderr = %q, want empty when revision has docdag.yaml", got.stderr)
		}
		assertPrefixes(t, "findings", findingLines(got.stdout), nil)
	})

	t.Run("resolves docdag.yaml relative to repository root when invoked in a subdirectory", func(t *testing.T) {
		dir := gitRepoAt(t, "2026-05-04", map[string]string{
			"services/api/docdag.yaml":          "preset: adr\ndir: docs/adr\n",
			"services/api/docs/adr/0001-api.md": bareDoc,
		})
		if err := os.WriteFile(filepath.Join(dir, "services", "api", "docdag.yaml"), []byte(strictSectionsCfg), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "services", "api", "docs", "adr", "0001-api.md"), []byte(fullDoc), 0o600); err != nil {
			t.Fatal(err)
		}
		git(t, dir, "add", "-A")
		gitCommit(t, dir, "2026-06-05", "add required sections in service")
		t.Chdir(filepath.Join(dir, "services", "api"))

		got := run(t, "validate", "--at", "HEAD~1")
		assertExit(t, got, 0)
		if got.stderr != "" {
			t.Errorf("stderr = %q, want empty when subdirectory docdag.yaml exists at revision", got.stderr)
		}
	})

	t.Run("falls back to working-tree config with one stderr note when docdag.yaml is absent at revision", func(t *testing.T) {
		dir := gitRepoAt(t, "2026-05-04", map[string]string{
			"docs/adr/0001-first.md": bareDoc,
		})
		if err := os.WriteFile(filepath.Join(dir, "docdag.yaml"), []byte(strictSectionsCfg), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "docs", "adr", "0001-first.md"), []byte(fullDoc), 0o600); err != nil {
			t.Fatal(err)
		}
		git(t, dir, "add", "-A")
		gitCommit(t, dir, "2026-06-05", "adopt docdag.yaml")
		t.Chdir(dir)

		got := run(t, "validate", "--at", "HEAD~1")
		assertExit(t, got, 1)
		if !strings.Contains(got.stdout, "missing_section") {
			t.Errorf("stdout = %q, want missing_section from working-tree fallback config", got.stdout)
		}
		errLines := lines(got.stderr)
		if len(errLines) != 1 || !strings.Contains(errLines[0], "docdag.yaml") || !strings.Contains(errLines[0], "HEAD~1") {
			t.Errorf("stderr = %q, want one-line fallback note naming docdag.yaml and HEAD~1", got.stderr)
		}

		// When the fallback check passes, exit code stays 0 while still emitting the one-line note.
		if err := os.WriteFile(filepath.Join(dir, "docdag.yaml"), []byte("preset: adr\ndir: docs/adr\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		ok := run(t, "validate", "--at", "HEAD~1")
		assertExit(t, ok, 0)
		okErrLines := lines(ok.stderr)
		if len(okErrLines) != 1 || !strings.Contains(okErrLines[0], "docdag.yaml") {
			t.Errorf("stderr = %q, want one-line fallback note on exit 0", ok.stderr)
		}
	})

	t.Run("explicit --config overrides revision config without fallback note", func(t *testing.T) {
		dir := gitRepoAt(t, "2026-05-04", map[string]string{
			"docdag.yaml":            "preset: adr\ndir: docs/adr\n",
			"docs/adr/0001-first.md": bareDoc,
		})
		strictPath := filepath.Join(dir, "strict.yaml")
		if err := os.WriteFile(strictPath, []byte(strictSectionsCfg), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Chdir(dir)

		got := run(t, "validate", "--at", "HEAD", "--config", strictPath)
		assertExit(t, got, 1)
		if !strings.Contains(got.stdout, "missing_section") {
			t.Errorf("stdout = %q, want missing_section enforced by explicit --config", got.stdout)
		}
		if got.stderr != "" {
			t.Errorf("stderr = %q, want empty when --config is explicit", got.stderr)
		}
	})

	t.Run("invalid revision config fails closed with exit 3", func(t *testing.T) {
		dir := gitRepoAt(t, "2026-05-04", map[string]string{
			"docdag.yaml":            "referencs:\n  dangling: error\n",
			"docs/adr/0001-first.md": bareDoc,
		})
		if err := os.WriteFile(filepath.Join(dir, "docdag.yaml"), []byte("preset: adr\ndir: docs/adr\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		git(t, dir, "add", "-A")
		gitCommit(t, dir, "2026-06-05", "fix typo in docdag.yaml")
		t.Chdir(dir)

		got := run(t, "validate", "--at", "HEAD~1")
		assertExit(t, got, 3)
		if !strings.Contains(got.stderr, "HEAD~1:docdag.yaml") {
			t.Errorf("stderr = %q, want diagnostic naming HEAD~1:docdag.yaml", got.stderr)
		}

		// Explicit --config still provides an escape hatch over a broken historical config.
		escaped := run(t, "validate", "--at", "HEAD~1", "--config", "docdag.yaml")
		assertExit(t, escaped, 0)
	})
}

func TestAtUnmanagedScanReadsRevisionTree(t *testing.T) {
	t.Run("unmanaged file only in the working tree is not reported under --at", func(t *testing.T) {
		dir := gitRepoAt(t, "2026-05-04", map[string]string{
			"docdag.yaml":            "preset: adr\ndir: docs/adr\n",
			"docs/adr/0001-clean.md": testAcceptedDocument,
		})
		t.Chdir(dir)
		if err := os.WriteFile(filepath.Join(dir, "docs", "adr", "working-only.md"), []byte("# Stray\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		wt := run(t, "validate")
		assertExit(t, wt, 0)
		assertPrefixes(t, "working tree findings", findingLines(wt.stdout), []string{
			"working-only.md:1: WARN unmanaged_file:",
		})

		rev := run(t, "validate", "--at", "HEAD")
		assertExit(t, rev, 0)
		assertPrefixes(t, "revision findings", findingLines(rev.stdout), nil)
	})

	t.Run("unmanaged file present only in the revision is reported under --at with revision-relative path", func(t *testing.T) {
		dir := gitRepoAt(t, "2026-05-04", map[string]string{
			"docdag.yaml":            "preset: adr\ndir: docs/adr\n",
			"docs/adr/0001-clean.md": testAcceptedDocument,
			"docs/adr/rev-stray.md":  "# Stray in rev\n",
		})
		t.Chdir(dir)
		if err := os.Remove(filepath.Join(dir, "docs", "adr", "rev-stray.md")); err != nil {
			t.Fatal(err)
		}

		wt := run(t, "validate")
		assertExit(t, wt, 0)
		assertPrefixes(t, "working tree findings", findingLines(wt.stdout), nil)

		rev := run(t, "validate", "--at", "HEAD")
		assertExit(t, rev, 0)
		assertPrefixes(t, "revision findings", findingLines(rev.stdout), []string{
			"rev-stray.md:1: WARN unmanaged_file:",
		})
		if !strings.Contains(rev.stdout, "docs/adr/rev-stray.md:1:") {
			t.Errorf("stdout = %q, want revision-relative path docs/adr/rev-stray.md", rev.stdout)
		}
		if strings.Contains(rev.stdout, os.TempDir()) {
			t.Errorf("stdout = %q, must not leak temp checkout directory", rev.stdout)
		}
	})
}

func TestAtDefaultAsOfUsesRevisionCommitterDate(t *testing.T) {
	const sunsetCfg = "preset: adr\ndir: docs/adr\nfields:\n  owner:\n    deprecated: true\n    sunset: 2026-05-15\n"
	const ownerDoc = "---\ntitle: Service owner\nstatus: accepted\nowner: platform\ndate: 2026-01-01\n---\n\n# Service owner\n"

	dir := gitRepoAt(t, "2026-05-04", map[string]string{
		"docdag.yaml":            sunsetCfg,
		"docs/adr/0001-owner.md": ownerDoc,
	})
	if err := os.WriteFile(filepath.Join(dir, "docs", "adr", "0002-extra.md"), []byte(testAcceptedDocument), 0o600); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", "-A")
	gitCommit(t, dir, "2026-06-05", "second commit after sunset")
	t.Chdir(dir)

	t.Run("HEAD defaults to HEAD committer date past sunset", func(t *testing.T) {
		got := run(t, "validate", "--format", "json")
		assertExit(t, got, 1)
		report := decodeJSON[render.Report](t, got.stdout)
		if report.AsOf != "2026-06-05" {
			t.Errorf("as_of = %q, want HEAD date 2026-06-05", report.AsOf)
		}
	})

	t.Run("--at defaults to revision committer date before sunset", func(t *testing.T) {
		got := run(t, "validate", "--format", "json", "--at", "HEAD~1")
		assertExit(t, got, 0)
		report := decodeJSON[render.Report](t, got.stdout)
		if report.AsOf != "2026-05-04" {
			t.Errorf("as_of = %q, want HEAD~1 date 2026-05-04", report.AsOf)
		}
		if report.Summary.Warnings != 1 || report.Summary.Errors != 0 {
			t.Errorf("summary = %+v, want 1 warn and 0 errors before sunset", report.Summary)
		}

		primeOut := run(t, "prime", "--format", "json", "--at", "HEAD~1")
		assertExit(t, primeOut, 0)
		if p := decodeJSON[render.PrimeReport](t, primeOut.stdout); p.AsOf != "2026-05-04" {
			t.Errorf("prime as_of = %q, want HEAD~1 date 2026-05-04", p.AsOf)
		}
	})

	t.Run("--as-of and DOCDAG_AS_OF still override revision committer date", func(t *testing.T) {
		byFlag := run(t, "validate", "--format", "json", "--at", "HEAD~1", "--as-of", "2026-07-01")
		assertExit(t, byFlag, 1)
		if got := decodeJSON[render.Report](t, byFlag.stdout).AsOf; got != "2026-07-01" {
			t.Errorf("flag as_of = %q, want 2026-07-01", got)
		}

		t.Setenv(envAsOf, "2026-07-02")
		byEnv := run(t, "validate", "--format", "json", "--at", "HEAD~1")
		assertExit(t, byEnv, 1)
		if got := decodeJSON[render.Report](t, byEnv.stdout).AsOf; got != "2026-07-02" {
			t.Errorf("env as_of = %q, want 2026-07-02", got)
		}
	})
}

func TestDiffUsesTargetConfigForBothSides(t *testing.T) {
	t.Run("base without docdag.yaml uses target config silently", func(t *testing.T) {
		dir := gitRepoAt(t, "2026-05-04", map[string]string{
			"docs/adr/0001-first.md": "---\ntitle: First\nstatus: accepted\ndate: 2026-01-01\n---\n\n# First\n",
		})
		if err := os.WriteFile(filepath.Join(dir, "docdag.yaml"), []byte("preset: adr\ndir: docs/adr\nid_width: 6\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "docs", "adr", "0002-second.md"),
			[]byte("---\ntitle: Second\nstatus: accepted\ndate: 2026-02-01\n---\n\n# Second\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Chdir(dir)

		got := run(t, "diff", "HEAD")
		assertExit(t, got, 0)
		if got.stderr != "" {
			t.Errorf("stderr = %q, want empty (diff must not resolve base rev config)", got.stderr)
		}
		assertLines(t, "diff", lines(got.stdout), []string{
			"+ document 000002 [accepted]",
			"binding: 1 -> 2 (+1)",
		})
	})

	t.Run("base with invalid docdag.yaml still compares under target config", func(t *testing.T) {
		dir := gitRepoAt(t, "2026-05-04", map[string]string{
			"docdag.yaml":            "referencs:\n  dangling: error\n",
			"docs/adr/0001-first.md": "---\ntitle: First\nstatus: accepted\ndate: 2026-01-01\n---\n\n# First\n",
		})
		if err := os.WriteFile(filepath.Join(dir, "docdag.yaml"), []byte("preset: adr\ndir: docs/adr\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Chdir(dir)

		got := run(t, "diff", "HEAD")
		assertExit(t, got, 0)
		if got.stderr != "" {
			t.Errorf("stderr = %q, want empty", got.stderr)
		}
		assertLines(t, "diff", lines(got.stdout), []string{"binding: 1 -> 1 (0)"})
	})
}

func TestAtEmptyCorpusCountsRevisionMarkdownFiles(t *testing.T) {
	dir := gitRepoAt(t, "2026-05-04", map[string]string{
		"docdag.yaml":        "preset: adr\ndir: docs/adr\n",
		"docs/adr/README.md": "# Architecture Decision Records\n",
	})
	for _, name := range []string{"0001-first.md", "0002-second.md", "0003-third.md"} {
		path := filepath.Join(dir, "docs", "adr", name)
		if err := os.WriteFile(path, []byte(testAcceptedDocument), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	git(t, dir, "add", "-A")
	gitCommit(t, dir, "2026-06-05", "add managed ADRs")
	t.Chdir(dir)

	got := run(t, "validate", "--at", "HEAD~1")
	assertExit(t, got, 3)
	if !strings.Contains(got.stderr, "matched 0 of 1 Markdown files") {
		t.Errorf("stderr = %q, want matched 0 of 1 Markdown files from HEAD~1 rather than working tree", got.stderr)
	}
	if !strings.Contains(got.stderr, filepath.Join("docs", "adr")) {
		t.Errorf("stderr = %q, want configured directory docs/adr named", got.stderr)
	}
	if strings.Contains(got.stderr, "docdag-at-") {
		t.Errorf("stderr = %q, must not leak temporary checkout directory", got.stderr)
	}
}
