package cmd

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/goccy/go-yaml"

	"github.com/Kaikei-e/DocDag/config"
	"github.com/Kaikei-e/DocDag/internal/newdoc"
	"github.com/Kaikei-e/DocDag/internal/parse"
	"github.com/Kaikei-e/DocDag/internal/render"
)

func splitDocument(t *testing.T, src []byte) (map[string]any, string) {
	t.Helper()
	const opener = "---\n"
	text := string(src)
	if !strings.HasPrefix(text, opener) {
		t.Fatalf("document does not open with a frontmatter delimiter: %q", text)
	}
	rest := text[len(opener):]
	end := strings.Index(rest, "\n---\n")
	if end < 0 {
		t.Fatalf("document has no closing frontmatter delimiter: %q", text)
	}
	var frontmatter map[string]any
	if err := yaml.Unmarshal([]byte(rest[:end+1]), &frontmatter); err != nil {
		t.Fatalf("decode frontmatter %q: %v", rest[:end+1], err)
	}
	return frontmatter, rest[end+len("\n---\n"):]
}

// refDigits reduces a frontmatter reference list to bare digits, so the
// assertion holds whether the value was written quoted or bare.
func refDigits(t *testing.T, value any) []string {
	t.Helper()
	items, ok := value.([]any)
	if !ok {
		items = []any{value}
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		digits := strings.TrimLeft(fmt.Sprint(item), "0")
		if digits == "" {
			digits = "0"
		}
		out = append(out, digits)
	}
	return out
}

func TestNewCreatesTheNextDocument(t *testing.T) {
	dir := copyFixture(t, "ok-basic")
	title := "Adopt content addressed cache keys"

	got := run(t, "new", title, "--supersedes", "0004", "--depends-on", "0003", "--dir", dir)
	assertExit(t, got, 0)

	wantPath := docPath(dir, "0007-adopt-content-addressed-cache-keys.md")
	assertLines(t, "created path", lines(got.stdout), []string{wantPath})

	created, err := os.ReadFile(wantPath)
	if err != nil {
		t.Fatalf("read created document: %v", err)
	}
	frontmatter, body := splitDocument(t, created)

	if frontmatter["title"] != title {
		t.Errorf("title = %v, want %q", frontmatter["title"], title)
	}
	if frontmatter["status"] != "proposed" {
		t.Errorf("status = %v, want %q", frontmatter["status"], "proposed")
	}
	date := fmt.Sprint(frontmatter["date"])
	if _, err := time.Parse(newdoc.DateLayout, date); err != nil {
		t.Errorf("date = %q, want a %s date: %v", date, newdoc.DateLayout, err)
	}
	if refs := refDigits(t, frontmatter["supersedes"]); !slices.Equal(refs, []string{"4"}) {
		t.Errorf("supersedes = %v, want the reference to document 0004", frontmatter["supersedes"])
	}
	if refs := refDigits(t, frontmatter["depends-on"]); !slices.Equal(refs, []string{"3"}) {
		t.Errorf("depends-on = %v, want the reference to document 0003", frontmatter["depends-on"])
	}
	for _, heading := range []string{
		"# " + title,
		"## Context and Problem Statement",
		"## Decision Drivers",
		"## Considered Options",
		"## Decision Outcome",
	} {
		if !strings.Contains(body, heading) {
			t.Errorf("body is missing %q:\n%s", heading, body)
		}
	}
}

func TestNewRewritesOnlyTheStatusOfTheSupersededDocument(t *testing.T) {
	t.Run("proposed opening leaves predecessors untouched", func(t *testing.T) {
		dir := copyFixture(t, "ok-basic")
		predecessor := docPath(dir, "000004.md")
		before, err := os.ReadFile(predecessor)
		if err != nil {
			t.Fatalf("read %s: %v", predecessor, err)
		}

		got := run(t, "new", "Adopt content addressed cache keys", "--supersedes", "0004", "--dir", dir)
		assertExit(t, got, 0)

		after, err := os.ReadFile(predecessor)
		if err != nil {
			t.Fatalf("read %s: %v", predecessor, err)
		}
		if !bytes.Equal(after, before) {
			t.Errorf("predecessor was rewritten for a proposed successor:\ngot:\n%s\nwant:\n%s", after, before)
		}
	})

	t.Run("binding opening rewrites only the status of the superseded document", func(t *testing.T) {
		dir := copyFixture(t, "ok-basic")
		cfgDir := writeDocs(t, map[string]string{
			"docdag.yaml": "preset: adr\nstatus_values: [accepted, superseded]\n",
		})
		superseded := docPath(dir, "000004.md")
		untouched := filepath.Join(dir, "000003.md")

		before, err := os.ReadFile(superseded)
		if err != nil {
			t.Fatalf("read %s: %v", superseded, err)
		}
		beforeUntouched, err := os.ReadFile(untouched)
		if err != nil {
			t.Fatalf("read %s: %v", untouched, err)
		}

		got := run(t, "new", "Adopt content addressed cache keys", "--supersedes", "0004",
			"--config", filepath.Join(cfgDir, "docdag.yaml"), "--dir", dir)
		assertExit(t, got, 0)

		after, err := os.ReadFile(superseded)
		if err != nil {
			t.Fatalf("read %s: %v", superseded, err)
		}
		want := bytes.Replace(before, []byte("status: accepted\n"), []byte("status: superseded\n"), 1)
		if !bytes.Equal(after, want) {
			t.Errorf("superseded document changed beyond its status value:\ngot:\n%s\nwant:\n%s", after, want)
		}

		afterUntouched, err := os.ReadFile(untouched)
		if err != nil {
			t.Fatalf("read %s: %v", untouched, err)
		}
		if !bytes.Equal(beforeUntouched, afterUntouched) {
			t.Errorf("a document that is not superseded was rewritten:\ngot:\n%s\nwant:\n%s", afterUntouched, beforeUntouched)
		}
	})
}

func TestNewWithoutEdgesOmitsTheEdgeKeys(t *testing.T) {
	dir := copyFixture(t, "fan-in")

	got := run(t, "new", "Rotate signing keys weekly", "--dir", dir)
	assertExit(t, got, 0)

	wantPath := docPath(dir, "0004-rotate-signing-keys-weekly.md")
	assertLines(t, "created path", lines(got.stdout), []string{wantPath})

	created, err := os.ReadFile(wantPath)
	if err != nil {
		t.Fatalf("read created document: %v", err)
	}
	frontmatter, _ := splitDocument(t, created)
	for _, key := range []string{"supersedes", "depends-on"} {
		if _, ok := frontmatter[key]; ok {
			t.Errorf("frontmatter carries %q with no edge requested: %+v", key, frontmatter)
		}
	}
}

func TestNewLeavesTheCorpusValid(t *testing.T) {
	dir := copyFixture(t, "ok-basic")

	created := run(t, "new", "Adopt content addressed cache keys", "--supersedes", "0004", "--depends-on", "0003", "--dir", dir)
	assertExit(t, created, 0)

	validated := run(t, "validate", "--dir", dir)
	assertExit(t, validated, 0)
	assertPrefixes(t, "findings", findingLines(validated.stdout), nil)
	want := "OK: 7 docs, 6 typed edges, no cycles"
	if ls := lines(validated.stdout); len(ls) == 0 || ls[len(ls)-1] != want {
		t.Errorf("summary line = %q, want %q", validated.stdout, want)
	}
}

func TestNewJSONReportsTheCreatedPath(t *testing.T) {
	dir := copyFixture(t, "fan-in")

	got := run(t, "new", "Rotate signing keys weekly", "--format", "json", "--dir", dir)

	assertExit(t, got, 0)
	payload := decodeJSON[render.Created](t, got.stdout)
	want := docPath(dir, "0004-rotate-signing-keys-weekly.md")
	if payload.SchemaVersion != render.CreatedSchemaVersion || payload.Path != want {
		t.Errorf("payload = %+v, want schema_version=%d path=%q", payload, render.CreatedSchemaVersion, want)
	}
}

func TestNewRejectsAnUnknownFormat(t *testing.T) {
	dir := copyFixture(t, "fan-in")

	got := run(t, "new", "Rotate signing keys weekly", "--format", "yaml", "--dir", dir)

	assertExit(t, got, 2)
	if _, err := os.Stat(filepath.Join(dir, "0004-rotate-signing-keys-weekly.md")); !os.IsNotExist(err) {
		t.Error("new created a document despite a usage error")
	}
}

func TestNewWithAnExplicitIdentifier(t *testing.T) {
	dir := copyFixture(t, "ok-basic")

	got := run(t, "new", "Adopt content addressed cache keys", "--id", "42", "--dir", dir)

	assertExit(t, got, 0)
	wantPath := docPath(dir, "0042-adopt-content-addressed-cache-keys.md")
	assertLines(t, "created path", lines(got.stdout), []string{wantPath})
	if _, err := os.Stat(wantPath); err != nil {
		t.Errorf("stat created document: %v", err)
	}
}

func TestNewWithAnExistingIdentifierAndTitleIsIdempotent(t *testing.T) {
	dir := copyFixture(t, "ok-basic")
	existing := docPath(dir, "000004.md")
	before, err := os.ReadFile(existing)
	if err != nil {
		t.Fatalf("read %s: %v", existing, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}

	got := run(t, "new", "Schedule feed polling from the ingestion queue", "--id", "0004", "--dir", dir)

	assertExit(t, got, 0)
	assertLines(t, "existing path", lines(got.stdout), []string{existing})
	after, err := os.ReadFile(existing)
	if err != nil {
		t.Fatalf("read %s: %v", existing, err)
	}
	if !bytes.Equal(before, after) {
		t.Errorf("the existing document was rewritten:\ngot:\n%s\nwant:\n%s", after, before)
	}
	now, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}
	if len(now) != len(entries) {
		t.Errorf("the corpus holds %d documents, want the %d it started with", len(now), len(entries))
	}
}

func TestNewWithAnExistingIdentifierAndADifferentTitleFails(t *testing.T) {
	dir := copyFixture(t, "ok-basic")

	got := run(t, "new", "Adopt content addressed cache keys", "--id", "0004", "--dir", dir)

	assertExit(t, got, 1)
	if !strings.Contains(got.stderr, "Schedule feed polling from the ingestion queue") {
		t.Errorf("stderr = %q, want it to name the title already under the identifier", got.stderr)
	}
}

func TestNewRefusesACorpusWithAnIdentifierCollision(t *testing.T) {
	dir := copyFixture(t, "id-collision")

	got := run(t, "new", "Adopt content addressed cache keys", "--dir", dir)

	assertExit(t, got, 1)
	if !strings.Contains(got.stderr, "0004") {
		t.Errorf("stderr = %q, want it to name the colliding identifier", got.stderr)
	}
	if _, err := os.Stat(filepath.Join(dir, "0005-adopt-content-addressed-cache-keys.md")); !os.IsNotExist(err) {
		t.Error("new wrote a document into a corpus with an identifier collision")
	}
}

func TestNewDryRunOfAnExistingDocumentPlansNoWrite(t *testing.T) {
	dir := copyFixture(t, "ok-basic")
	existing := docPath(dir, "000004.md")

	got := run(t, "new", "Schedule feed polling from the ingestion queue", "--id", "0004", "--dry-run", "--dir", dir)

	assertExit(t, got, 0)
	assertLines(t, "plan", lines(got.stdout), []string{"exists 0004 " + existing})
}

func TestNewDryRunPrintsThePlanAndWritesNothing(t *testing.T) {
	t.Run("proposed opening plans no rewrite", func(t *testing.T) {
		dir := copyFixture(t, "ok-basic")
		superseded := docPath(dir, "000004.md")
		before, err := os.ReadFile(superseded)
		if err != nil {
			t.Fatalf("read %s: %v", superseded, err)
		}

		got := run(t, "new", "Adopt content addressed cache keys", "--supersedes", "0004", "--dry-run", "--dir", dir)

		assertExit(t, got, 0)
		created := docPath(dir, "0007-adopt-content-addressed-cache-keys.md")
		assertLines(t, "plan", lines(got.stdout), []string{"create 0007 " + created})
		if _, err := os.Stat(created); !os.IsNotExist(err) {
			t.Error("--dry-run created the document it only planned")
		}
		after, err := os.ReadFile(superseded)
		if err != nil {
			t.Fatalf("read %s: %v", superseded, err)
		}
		if !bytes.Equal(before, after) {
			t.Errorf("--dry-run rewrote a document:\ngot:\n%s\nwant:\n%s", after, before)
		}
	})

	t.Run("binding opening plans the predecessor rewrite without writing", func(t *testing.T) {
		dir := copyFixture(t, "ok-basic")
		cfgDir := writeDocs(t, map[string]string{
			"docdag.yaml": "preset: adr\nstatus_values: [accepted, superseded]\n",
		})
		superseded := docPath(dir, "000004.md")
		before, err := os.ReadFile(superseded)
		if err != nil {
			t.Fatalf("read %s: %v", superseded, err)
		}

		got := run(t, "new", "Adopt content addressed cache keys", "--supersedes", "0004", "--dry-run",
			"--config", filepath.Join(cfgDir, "docdag.yaml"), "--dir", dir)

		assertExit(t, got, 0)
		created := docPath(dir, "0007-adopt-content-addressed-cache-keys.md")
		assertLines(t, "plan", lines(got.stdout), []string{
			"create 0007 " + created,
			"rewrite " + superseded + " status: superseded",
		})
		if _, err := os.Stat(created); !os.IsNotExist(err) {
			t.Error("--dry-run created the document it only planned")
		}
		after, err := os.ReadFile(superseded)
		if err != nil {
			t.Fatalf("read %s: %v", superseded, err)
		}
		if !bytes.Equal(before, after) {
			t.Errorf("--dry-run rewrote a document:\ngot:\n%s\nwant:\n%s", after, before)
		}
	})
}

func TestNewDryRunJSONPlan(t *testing.T) {
	t.Run("proposed opening emits empty rewrites", func(t *testing.T) {
		dir := copyFixture(t, "ok-basic")

		got := run(t, "new", "Adopt content addressed cache keys", "--supersedes", "0004", "--dry-run", "--format", "json", "--dir", dir)

		assertExit(t, got, 0)
		plan := decodeJSON[render.Plan](t, got.stdout)
		want := render.Plan{
			SchemaVersion: render.PlanSchemaVersion,
			ID:            "0007",
			Path:          docPath(dir, "0007-adopt-content-addressed-cache-keys.md"),
			Rewrites:      []render.PlanRewrite{},
		}
		if !reflect.DeepEqual(plan, want) {
			t.Errorf("plan = %+v, want %+v", plan, want)
		}
	})

	t.Run("binding opening includes planned rewrite", func(t *testing.T) {
		dir := copyFixture(t, "ok-basic")
		cfgDir := writeDocs(t, map[string]string{
			"docdag.yaml": "preset: adr\nstatus_values: [accepted, superseded]\n",
		})

		got := run(t, "new", "Adopt content addressed cache keys", "--supersedes", "0004", "--dry-run", "--format", "json",
			"--config", filepath.Join(cfgDir, "docdag.yaml"), "--dir", dir)

		assertExit(t, got, 0)
		plan := decodeJSON[render.Plan](t, got.stdout)
		want := render.Plan{
			SchemaVersion: render.PlanSchemaVersion,
			ID:            "0007",
			Path:          docPath(dir, "0007-adopt-content-addressed-cache-keys.md"),
			Rewrites: []render.PlanRewrite{
				{Path: docPath(dir, "000004.md"), Status: "superseded"},
			},
		}
		if !reflect.DeepEqual(plan, want) {
			t.Errorf("plan = %+v, want %+v", plan, want)
		}
	})
}

func TestNewNamesFilesTheWayTheCallerWouldTypeThem(t *testing.T) {
	corpus := map[string]string{
		"docdag.yaml":                 "preset: adr\nstatus_values: [accepted, superseded]\n",
		"docs/adr/0001-a-decision.md": "---\ntitle: A decision\nstatus: accepted\ndate: 2025-01-01\n---\n\n# A decision\n",
	}

	t.Run("the plan is relative to the working directory", func(t *testing.T) {
		t.Chdir(writeDocs(t, corpus))

		got := run(t, "new", "Another decision", "--supersedes", "0001", "--dry-run", "--format", "json")

		assertExit(t, got, 0)
		plan := decodeJSON[render.Plan](t, got.stdout)
		want := render.Plan{
			SchemaVersion: render.PlanSchemaVersion,
			ID:            "0002",
			Path:          "docs/adr/0002-another-decision.md",
			Rewrites:      []render.PlanRewrite{{Path: "docs/adr/0001-a-decision.md", Status: "superseded"}},
		}
		if !reflect.DeepEqual(plan, want) {
			t.Errorf("plan = %+v, want %+v", plan, want)
		}
	})

	t.Run("the created path is relative to the working directory", func(t *testing.T) {
		t.Chdir(writeDocs(t, corpus))

		got := run(t, "new", "Another decision")

		assertExit(t, got, 0)
		assertLines(t, "created path", lines(got.stdout), []string{"docs/adr/0002-another-decision.md"})
	})
}

func TestNewDryRunJSONSaysWhetherTheDocumentIsAlreadyThere(t *testing.T) {
	dir := copyFixture(t, "ok-basic")

	t.Run("an identifier the corpus already holds", func(t *testing.T) {
		got := run(t, "new", "Schedule feed polling from the ingestion queue", "--id", "0004", "--dry-run", "--format", "json", "--dir", dir)

		assertExit(t, got, 0)
		payload := decodeJSON[map[string]any](t, got.stdout)
		if payload["exists"] != true {
			t.Errorf("payload = %v, want \"exists\": true", payload)
		}
	})

	t.Run("a document that would be written", func(t *testing.T) {
		got := run(t, "new", "Adopt content addressed cache keys", "--dry-run", "--format", "json", "--dir", dir)

		assertExit(t, got, 0)
		payload := decodeJSON[map[string]any](t, got.stdout)
		exists, present := payload["exists"]
		if !present || exists != false {
			t.Errorf("payload = %v, want \"exists\": false, which is always there", payload)
		}
	})
}

func TestNewDryRunKeepsTheExitCodesOfARealRun(t *testing.T) {
	dir := copyFixture(t, "ok-basic")

	got := run(t, "new", "Adopt content addressed cache keys", "--supersedes", "0009", "--dry-run", "--dir", dir)

	assertExit(t, got, 1)
}

func TestNewHonoursTheConfiguredFilenameTemplate(t *testing.T) {
	dir := copyFixture(t, "ok-basic")
	cfg := writeDocs(t, map[string]string{"docdag.yaml": "id_width: 6\nfilename: \"{id}.md\"\n"})

	got := run(t, "new", "Adopt content addressed cache keys", "--config", filepath.Join(cfg, "docdag.yaml"), "--dir", dir)

	assertExit(t, got, 0)
	wantPath := docPath(dir, "000007.md")
	assertLines(t, "created path", lines(got.stdout), []string{wantPath})
	if _, err := os.Stat(wantPath); err != nil {
		t.Errorf("stat created document: %v", err)
	}
}

func TestNewRejectsAFilenameTemplateWithoutAnIdentifier(t *testing.T) {
	dir := copyFixture(t, "ok-basic")
	cfg := writeDocs(t, map[string]string{"docdag.yaml": "filename: \"{slug}.md\"\n"})

	got := run(t, "new", "Adopt content addressed cache keys", "--config", filepath.Join(cfg, "docdag.yaml"), "--dir", dir)

	assertExit(t, got, 3)
	if !strings.Contains(got.stderr, "{id}") {
		t.Errorf("stderr = %q, want it to name the missing placeholder", got.stderr)
	}
}

func TestNewResolvesToTheCreatedDocument(t *testing.T) {
	dir := copyFixture(t, "ok-basic")

	created := run(t, "new", "Adopt content addressed cache keys", "--supersedes", "0004", "--dir", dir)
	assertExit(t, created, 0)

	resolved := run(t, "resolve", "0001", "--dir", dir)
	assertExit(t, resolved, 0)
	// Because 0007 opened as proposed, 0004 remained accepted and active while 0007 is reported as pending.
	assertLines(t, "resolve", lines(resolved.stdout), []string{"0004"})
	if !strings.Contains(resolved.stderr, "not yet binding") {
		t.Errorf("stderr = %q, want pending successor note", resolved.stderr)
	}
}

func TestNewRefusesAMultiKindCorpus(t *testing.T) {
	// Which kind to create, under which identity rules and from which template,
	// is a question the corpus has no default answer to.
	got := run(t, "new", "Evidence is addressable", "--config", filepath.Join(fixture(t, "kinds"), "docdag.yaml"))

	assertExit(t, got, 1)
	if !strings.Contains(got.stderr, "new requires --kind on a multi-kind corpus") {
		t.Errorf("stderr = %q, want it to ask for --kind", got.stderr)
	}
}

func TestNewRefusesAKindOnACorpusWithoutKinds(t *testing.T) {
	got := run(t, "new", "Adopt content addressed cache keys", "--kind", "clause", "--dir", fixture(t, "ok-basic"))

	assertExit(t, got, 1)
	if !strings.Contains(got.stderr, "describes nothing") {
		t.Errorf("stderr = %q, want it to say the corpus declares no kinds", got.stderr)
	}
}

func TestNewRefusesAKindNobodyDeclared(t *testing.T) {
	got := run(t, "new", "Runs are recorded with their seed", "--kind", "policy", "--config", specVaultConfig(t))

	assertExit(t, got, 1)
	if !strings.Contains(got.stderr, "unknown kind") || !strings.Contains(got.stderr, "clause") {
		t.Errorf("stderr = %q, want it to name the unknown kind and the declared ones", got.stderr)
	}
}

func TestNewRequiresAnIdentifierForAPatternKind(t *testing.T) {
	// A declared pattern is a spelling, not a sequence: there is no next
	// UZ-V-007 to take, so the caller has to say which one it is.
	got := run(t, "new", "Runs are recorded with their seed", "--kind", "clause", "--config", specVaultConfig(t))

	assertExit(t, got, 1)
	if !strings.Contains(got.stderr, "--id") {
		t.Errorf("stderr = %q, want it to ask for the identifier", got.stderr)
	}
}

func TestNewCreatesADocumentOfAKind(t *testing.T) {
	vault := copyFixtureTree(t, "spec-vault")
	cfg := filepath.Join(vault, "docdag.yaml")
	title := "Runs are recorded with their seed"

	got := run(t, "new", title, "--kind", "clause", "--id", "UZ-V-007", "--config", cfg)

	assertExit(t, got, 0)
	// The identifier names the file: the kind's pattern accepts that stem, so
	// the name and the identity agree without a slug between them.
	wantPath := docPath(vault, "spec", "clauses", "UZ-V-007.md")
	assertLines(t, "created path", lines(got.stdout), []string{wantPath})

	created, err := os.ReadFile(wantPath)
	if err != nil {
		t.Fatalf("read created document: %v", err)
	}
	frontmatter, body := splitDocument(t, created)
	for key, want := range map[string]any{"id": "UZ-V-007", "kind": "clause", "title": title, "status": "proposed"} {
		if frontmatter[key] != want {
			t.Errorf("%s = %v, want %v", key, frontmatter[key], want)
		}
	}
	if date := fmt.Sprint(frontmatter["date"]); date == "" {
		t.Errorf("date = %q, want today", date)
	}
	// The edges a clause may declare are offered as comments: an edge key that
	// is present and names nothing is the empty_edge finding.
	for _, key := range []string{"supersedes", "premise", "rationale", "counterexample"} {
		if _, present := frontmatter[key]; present {
			t.Errorf("frontmatter carries %q, want it commented out: %+v", key, frontmatter)
		}
		if !strings.Contains(string(created), "# "+key+":") {
			t.Errorf("document offers no %q stub:\n%s", key, created)
		}
	}
	// A clause writes no edge a clause may not declare.
	for _, key := range []string{"enforces", "deviates-from", "measures"} {
		if strings.Contains(string(created), key+":") {
			t.Errorf("document offers %q, which a clause may not declare:\n%s", key, created)
		}
	}
	if !strings.Contains(body, "# "+title) {
		t.Errorf("body is missing the title heading:\n%s", body)
	}
}

// TestNewLeavesTheRestOfASpecCorpusExactlyAsItFoundIt holds creation to what it
// can promise once a kind declares what a document of it has to say: every
// other document reads exactly as it did, and the new one carries the blanks
// its own kind requires — the strength it claims and the subject it speaks to,
// which are the two things only its author knows. Both are offered as stubs in
// the created file, so the finding names a line the author is already looking
// at rather than sending them to the configuration.
func TestNewLeavesTheRestOfASpecCorpusExactlyAsItFoundIt(t *testing.T) {
	vault := copyFixtureTree(t, "spec-vault")
	cfg := filepath.Join(vault, "docdag.yaml")
	before := run(t, "validate", "--config", cfg)

	created := run(t, "new", "Runs are recorded with their seed", "--kind", "clause", "--id", "UZ-V-007", "--config", cfg)
	assertExit(t, created, 0)

	after := run(t, "validate", "--config", cfg)
	assertExit(t, after, 1)
	own, rest := []string{}, []string{}
	for _, line := range findingLines(after.stdout) {
		if strings.Contains(line, "UZ-V-007") {
			own = append(own, line)
			continue
		}
		rest = append(rest, line)
	}
	assertLines(t, "findings about the documents that were there", rest, findingLines(before.stdout))
	assertLines(t, "findings about the created document", own, []string{
		"UZ-V-007.md:5: ERROR cardinality UZ-V-007: 0 outbound about edges fall short of min_outbound 1",
		`UZ-V-007.md:5: ERROR missing_field UZ-V-007: frontmatter key "modality" is required, one of: MUST, MUST_NOT, SHOULD, SHOULD_NOT, MAY`,
	})
	document, err := os.ReadFile(docPath(vault, "spec", "clauses", "UZ-V-007.md"))
	if err != nil {
		t.Fatalf("read created document: %v", err)
	}
	for _, stub := range []string{"# modality: <MUST|MUST_NOT|SHOULD|SHOULD_NOT|MAY>", "# about:"} {
		if !strings.Contains(string(document), stub) {
			t.Errorf("document offers no %q stub:\n%s", stub, document)
		}
	}
}

func TestNewCreatesAKindWithoutAStatusVocabulary(t *testing.T) {
	vault := copyFixtureTree(t, "spec-vault")

	got := run(t, "new", "Check that runs record their seed",
		"--kind", "conform", "--id", "conform/uz-v-007", "--config", filepath.Join(vault, "docdag.yaml"))

	assertExit(t, got, 0)
	// The identifier carries a slash, so its last segment names the file and
	// the frontmatter carries the whole of it.
	wantPath := docPath(vault, "spec", "conform", "uz-v-007.md")
	assertLines(t, "created path", lines(got.stdout), []string{wantPath})

	created, err := os.ReadFile(wantPath)
	if err != nil {
		t.Fatalf("read created document: %v", err)
	}
	frontmatter, _ := splitDocument(t, created)
	if frontmatter["id"] != "conform/uz-v-007" {
		t.Errorf("id = %v, want the whole identifier", frontmatter["id"])
	}
	if _, present := frontmatter["status"]; present {
		t.Errorf("frontmatter carries a status, want none: the kind answers to no vocabulary: %+v", frontmatter)
	}
}

func TestNewDryRunPlansADocumentOfAKind(t *testing.T) {
	vault := copyFixtureTree(t, "spec-vault")

	got := run(t, "new", "Runs are recorded with their seed", "--kind", "clause", "--id", "UZ-V-007",
		"--dry-run", "--format", "json", "--config", filepath.Join(vault, "docdag.yaml"))

	assertExit(t, got, 0)
	plan := decodeJSON[render.Plan](t, got.stdout)
	want := render.Plan{
		SchemaVersion: render.PlanSchemaVersion,
		ID:            "UZ-V-007",
		Path:          docPath(vault, "spec", "clauses", "UZ-V-007.md"),
		Rewrites:      []render.PlanRewrite{},
	}
	if !reflect.DeepEqual(plan, want) {
		t.Errorf("plan = %+v, want %+v", plan, want)
	}
	if _, err := os.Stat(filepath.Join(vault, "spec", "clauses", "UZ-V-007.md")); !os.IsNotExist(err) {
		t.Error("--dry-run created the document it only planned")
	}
}

func TestNewSpecPresetWithEdgeAndEdgeAttr(t *testing.T) {
	t.Run("supersedes with required reason and about edge succeeds and validates cleanly on edges", func(t *testing.T) {
		vault := copyFixtureTree(t, "spec-vault")
		cfg := filepath.Join(vault, "docdag.yaml")
		predPath := filepath.Join(vault, "spec", "clauses", "UZ-V-001.md")
		beforePred, err := os.ReadFile(predPath)
		if err != nil {
			t.Fatalf("read predecessor: %v", err)
		}

		got := run(t, "new", "Evidence carries hashes",
			"--kind", "clause", "--id", "UZ-V-007",
			"--supersedes", "UZ-V-001",
			"--edge-attr", "supersedes.reason=conflict",
			"--edge", "about=topic/evidence",
			"--config", cfg)
		assertExit(t, got, 0)

		createdPath := filepath.Join(vault, "spec", "clauses", "UZ-V-007.md")
		src, err := os.ReadFile(createdPath)
		if err != nil {
			t.Fatalf("read created: %v", err)
		}
		if !strings.Contains(string(src), `supersedes:`+"\n"+`  - {ref: "UZ-V-001", reason: "conflict"}`) {
			t.Errorf("created document missing attributed supersedes:\n%s", src)
		}
		if !strings.Contains(string(src), "about:\n  - \"topic/evidence\"\n") {
			t.Errorf("created document missing about edge:\n%s", src)
		}
		afterPred, err := os.ReadFile(predPath)
		if err != nil {
			t.Fatalf("read predecessor: %v", err)
		}
		if !bytes.Equal(beforePred, afterPred) {
			t.Error("predecessor UZ-V-001 was rewritten despite proposed opening status")
		}

		validated := run(t, "validate", "--config", cfg)
		var own []string
		for _, line := range findingLines(validated.stdout) {
			if strings.Contains(line, "UZ-V-007") {
				own = append(own, line)
			}
		}
		assertLines(t, "findings about UZ-V-007", own, []string{
			`UZ-V-007.md:5: ERROR missing_field UZ-V-007: frontmatter key "modality" is required, one of: MUST, MUST_NOT, SHOULD, SHOULD_NOT, MAY`,
		})
	})

	t.Run("per-ref edge-attr overrides type-wide edge-attr", func(t *testing.T) {
		vault := copyFixtureTree(t, "spec-vault")
		cfg := filepath.Join(vault, "docdag.yaml")

		got := run(t, "new", "Consolidate rules",
			"--kind", "clause", "--id", "UZ-V-007",
			"--edge", "supersedes=UZ-V-001",
			"--edge", "supersedes=UZ-V-002",
			"--edge-attr", "supersedes@UZ-V-002.reason=vocabulary",
			"--edge-attr", "supersedes.reason=conflict",
			"--config", cfg)
		assertExit(t, got, 0)

		src, err := os.ReadFile(filepath.Join(vault, "spec", "clauses", "UZ-V-007.md"))
		if err != nil {
			t.Fatalf("read created: %v", err)
		}
		want := "supersedes:\n" +
			"  - {ref: \"UZ-V-001\", reason: \"conflict\"}\n" +
			"  - {ref: \"UZ-V-002\", reason: \"vocabulary\"}\n"
		if !strings.Contains(string(src), want) {
			t.Errorf("created document =\n%s\nwant:\n%s", src, want)
		}
	})

	t.Run("measure with numeric and string required attrs passes validate", func(t *testing.T) {
		vault := copyFixtureTree(t, "spec-vault")
		cfg := filepath.Join(vault, "docdag.yaml")
		before := run(t, "validate", "--config", cfg)

		got := run(t, "new", "September agreement check",
			"--kind", "measure", "--id", "interp/UZ-V-001@2026-09-01",
			"--edge", "measures=UZ-V-001",
			"--edge-attr", "measures.agreement=0.95",
			"--edge-attr", "measures.model=sonnet",
			"--config", cfg)
		assertExit(t, got, 0)

		after := run(t, "validate", "--config", cfg)
		assertLines(t, "validate findings unchanged", findingLines(after.stdout), findingLines(before.stdout))
	})

	t.Run("missing required attr exits 2 naming --edge-attr", func(t *testing.T) {
		vault := copyFixtureTree(t, "spec-vault")
		got := run(t, "new", "Evidence carries hashes",
			"--kind", "clause", "--id", "UZ-V-007",
			"--supersedes", "UZ-V-001",
			"--config", filepath.Join(vault, "docdag.yaml"))

		assertExit(t, got, 2)
		if !strings.Contains(got.stderr, "--edge-attr") || !strings.Contains(got.stderr, "reason") {
			t.Errorf("stderr = %q, want --edge-attr and reason", got.stderr)
		}
	})
}

func TestNewCustomEdgeAndRetract(t *testing.T) {
	dir := copyFixture(t, "ok-basic")
	cfgDir := writeDocs(t, map[string]string{
		"docdag.yaml": "preset: adr\nextend:\n  edges:\n    - name: amends\n      key: amends\n      direction: forward\n",
	})
	cfgPath := filepath.Join(cfgDir, "docdag.yaml")

	got := run(t, "new", "Amend polling and retract bad link",
		"--edge", "amends=0004",
		"--retract", "0004,depends-on,0003",
		"--config", cfgPath, "--dir", dir)
	assertExit(t, got, 0)

	createdPath := docPath(dir, "0007-amend-polling-and-retract-bad-link.md")
	src, err := os.ReadFile(createdPath)
	if err != nil {
		t.Fatalf("read created: %v", err)
	}
	wantBlock := "amends:\n  - \"0004\"\nretracts:\n  - {from: \"0004\", edge: depends-on, to: \"0003\"}\n"
	if !strings.Contains(string(src), wantBlock) {
		t.Errorf("created document =\n%s\nwant block:\n%s", src, wantBlock)
	}

	validated := run(t, "validate", "--config", cfgPath, "--dir", dir)
	assertExit(t, validated, 0)
	assertPrefixes(t, "findings", findingLines(validated.stdout), nil)
}

func TestNewEdgeFlagErrorsExitTwo(t *testing.T) {
	okBasic := fixture(t, "ok-basic")
	specCfg := specVaultConfig(t)
	tests := []struct {
		name     string
		args     []string
		wantFlag string
	}{
		{
			name:     "malformed --edge",
			args:     []string{"new", "Title", "--edge", "depends-on", "--dir", okBasic},
			wantFlag: "--edge",
		},
		{
			name:     "unknown edge on --edge",
			args:     []string{"new", "Title", "--edge", "bogus=0004", "--dir", okBasic},
			wantFlag: "--edge",
		},
		{
			name:     "malformed --edge-attr",
			args:     []string{"new", "Title", "--edge-attr", "supersedes=conflict", "--dir", okBasic},
			wantFlag: "--edge-attr",
		},
		{
			name:     "unknown attribute on --edge-attr",
			args:     []string{"new", "Title", "--depends-on", "0003", "--edge-attr", "depends-on.foo=bar", "--dir", okBasic},
			wantFlag: "--edge-attr",
		},
		{
			name:     "invalid attribute value on --edge-attr",
			args:     []string{"new", "Title", "--kind", "clause", "--id", "UZ-V-007", "--supersedes", "UZ-V-001", "--edge-attr", "supersedes.reason=bogus", "--config", specCfg},
			wantFlag: "--edge-attr",
		},
		{
			name:     "unmatched per-ref on --edge-attr",
			args:     []string{"new", "Title", "--kind", "clause", "--id", "UZ-V-007", "--supersedes", "UZ-V-001", "--edge-attr", "supersedes.reason=conflict", "--edge-attr", "supersedes@UZ-V-002.reason=vocabulary", "--config", specCfg},
			wantFlag: "--edge-attr",
		},
		{
			name:     "malformed --retract",
			args:     []string{"new", "Title", "--retract", "0004,depends-on", "--dir", okBasic},
			wantFlag: "--retract",
		},
		{
			name:     "unknown edge on --retract",
			args:     []string{"new", "Title", "--retract", "0004,bogus,0003", "--dir", okBasic},
			wantFlag: "--retract",
		},
		{
			name:     "non-id-shaped endpoint on --retract",
			args:     []string{"new", "Title", "--retract", "not-an-id,depends-on,0003", "--dir", okBasic},
			wantFlag: "--retract",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := run(t, tt.args...)
			assertExit(t, got, 2)
			if !strings.Contains(got.stderr, tt.wantFlag) {
				t.Errorf("stderr = %q, want it to mention %q", got.stderr, tt.wantFlag)
			}
		})
	}
}

func TestNewSupersedeNotePreservesLineEndings(t *testing.T) {
	t.Run("binding rewrite appends rendered note preserving CRLF", func(t *testing.T) {
		root := writeDocs(t, map[string]string{
			"docdag.yaml":                "preset: adr\ndir: docs/adr\nstatus_values: [accepted, superseded]\nsupersede_note: \"> Superseded by [[{id}]] on {date}.\"\n",
			"docs/adr/0001-first-adr.md": "---\r\ntitle: First ADR\r\nstatus: accepted\r\ndate: 2025-01-01\r\n---\r\n\r\n# First ADR\r\n\r\n## Status\r\n\r\nAccepted\r\n",
		})
		cfgPath := filepath.Join(root, "docdag.yaml")
		predPath := filepath.Join(root, "docs", "adr", "0001-first-adr.md")

		got := run(t, "new", "Second ADR", "--edge", "supersedes=0001", "--config", cfgPath)
		assertExit(t, got, 0)

		createdPath := filepath.Join(root, "docs", "adr", "0002-second-adr.md")
		createdSrc, err := os.ReadFile(createdPath)
		if err != nil {
			t.Fatalf("read created: %v", err)
		}
		fm, _ := splitDocument(t, createdSrc)
		date := fmt.Sprint(fm["date"])

		after, err := os.ReadFile(predPath)
		if err != nil {
			t.Fatalf("read predecessor: %v", err)
		}
		want := "---\r\ntitle: First ADR\r\nstatus: superseded\r\ndate: 2025-01-01\r\n---\r\n\r\n# First ADR\r\n\r\n## Status\r\n\r\nAccepted\r\n\r\n> Superseded by [[0002]] on " + date + ".\r\n"
		if string(after) != want {
			t.Errorf("predecessor =\n%q\nwant:\n%q", after, want)
		}
	})

	t.Run("empty supersede_note appends no note", func(t *testing.T) {
		root := writeDocs(t, map[string]string{
			"docdag.yaml":                "preset: adr\ndir: docs/adr\nstatus_values: [accepted, superseded]\n",
			"docs/adr/0001-first-adr.md": "---\ntitle: First ADR\nstatus: accepted\ndate: 2025-01-01\n---\n\n# First ADR\n",
		})
		got := run(t, "new", "Second ADR", "--supersedes", "0001", "--config", filepath.Join(root, "docdag.yaml"))
		assertExit(t, got, 0)

		after, err := os.ReadFile(filepath.Join(root, "docs", "adr", "0001-first-adr.md"))
		if err != nil {
			t.Fatalf("read predecessor: %v", err)
		}
		want := "---\ntitle: First ADR\nstatus: superseded\ndate: 2025-01-01\n---\n\n# First ADR\n"
		if string(after) != want {
			t.Errorf("predecessor =\n%q\nwant:\n%q", after, want)
		}
	})
}

func TestNewSingleKindIDPattern(t *testing.T) {
	root := writeDocs(t, map[string]string{
		"docdag.yaml":    "preset: adr\ndir: docs/rfc\nid: '^RFC-\\d{3}$'\n",
		"docs/rfc/.keep": "",
	})
	cfgPath := filepath.Join(root, "docdag.yaml")

	t.Run("missing --id exits 2", func(t *testing.T) {
		got := run(t, "new", "Adopt HTTP/3", "--config", cfgPath)
		assertExit(t, got, 2)
		if !strings.Contains(got.stderr, "--id") {
			t.Errorf("stderr = %q, want --id", got.stderr)
		}
	})

	t.Run("invalid --id fails pattern validation", func(t *testing.T) {
		got := run(t, "new", "Adopt HTTP/3", "--id", "0001", "--config", cfgPath)
		assertExit(t, got, 1)
		if !strings.Contains(got.stderr, `^RFC-\d{3}$`) {
			t.Errorf("stderr = %q, want id pattern", got.stderr)
		}
	})

	t.Run("valid --id writes <id>.md", func(t *testing.T) {
		got := run(t, "new", "Adopt HTTP/3", "--id", "RFC-001", "--config", cfgPath)
		assertExit(t, got, 0)

		wantPath := docPath(root, "docs", "rfc", "RFC-001.md")
		assertLines(t, "created path", lines(got.stdout), []string{wantPath})

		src, err := os.ReadFile(wantPath)
		if err != nil {
			t.Fatalf("read created: %v", err)
		}
		fm, _ := splitDocument(t, src)
		if fm["id"] != "RFC-001" {
			t.Errorf("id = %v, want RFC-001", fm["id"])
		}
	})
}

func TestNewRequiredSectionsSkeleton(t *testing.T) {
	t.Run("single-kind skeleton satisfies validate sections check", func(t *testing.T) {
		root := writeDocs(t, map[string]string{
			"docdag.yaml":    "preset: adr\ndir: docs/adr\nsections:\n  required: [\"Context\", \"Decision|Decision Outcome\", \"Consequences\"]\n  level: 2\n  ordered: true\n",
			"docs/adr/.keep": "",
		})
		cfgPath := filepath.Join(root, "docdag.yaml")

		got := run(t, "new", "Use connection pooling", "--config", cfgPath)
		assertExit(t, got, 0)

		createdPath := filepath.Join(root, "docs", "adr", "0001-use-connection-pooling.md")
		src, err := os.ReadFile(createdPath)
		if err != nil {
			t.Fatalf("read created: %v", err)
		}
		_, body := splitDocument(t, src)
		wantBody := "\n# Use connection pooling\n\n## Context\n\n## Decision\n\n## Consequences\n"
		if body != wantBody {
			t.Errorf("body =\n%q\nwant:\n%q", body, wantBody)
		}

		validated := run(t, "validate", "--config", cfgPath)
		assertExit(t, validated, 0)
		assertPrefixes(t, "findings", findingLines(validated.stdout), nil)
	})

	t.Run("multi-kind skeleton uses configured heading level and first alternative", func(t *testing.T) {
		vault := copyFixtureTree(t, "spec-vault")
		cfgPath := filepath.Join(vault, "docdag.yaml")
		cfgBytes, err := os.ReadFile(cfgPath)
		if err != nil {
			t.Fatalf("read config: %v", err)
		}
		extra := "\nsections:\n  required: [\"Statement\", \"Rationale|Motivation\"]\n  level: 3\n  ordered: true\n"
		if err := os.WriteFile(cfgPath, append(cfgBytes, extra...), 0o600); err != nil {
			t.Fatalf("write config: %v", err)
		}

		got := run(t, "new", "Record seeds", "--kind", "clause", "--id", "UZ-V-007", "--config", cfgPath)
		assertExit(t, got, 0)

		src, err := os.ReadFile(filepath.Join(vault, "spec", "clauses", "UZ-V-007.md"))
		if err != nil {
			t.Fatalf("read created: %v", err)
		}
		_, body := splitDocument(t, src)
		wantBody := "\n# Record seeds\n\n### Statement\n\n### Rationale\n"
		if body != wantBody {
			t.Errorf("body =\n%q\nwant:\n%q", body, wantBody)
		}
	})
}

// staticTemplate is a document template that writes nothing it is given: the
// shape a corpus kept for hand-copied records has.
const staticTemplate = "---\ntitle: <the decision in one sentence>\nstatus: proposed\ndate: YYYY-MM-DD\n---\n\n# NNNN: <the decision>\n"

// templateCorpus lays out two accepted records and a document template, and
// makes the corpus the working directory.
func templateCorpus(t *testing.T, template, extraConfig string) {
	t.Helper()
	t.Chdir(writeDocs(t, map[string]string{
		"docdag.yaml":             "preset: adr\ndir: docs/adr\ntemplate: docs/adr/template.md\n" + extraConfig,
		"docs/adr/template.md":    template,
		"docs/adr/0001-first.md":  "---\ntitle: First\nstatus: accepted\ndate: 2025-01-01\n---\n\n# First\n",
		"docs/adr/0002-second.md": "---\ntitle: Second\nstatus: accepted\ndate: 2025-02-01\ndepends-on: [\"0001\"]\n---\n\n# Second\n",
	}))
}

// treeContents reads every file under root, so a test can say that a command
// which failed wrote nothing at all.
func treeContents(t *testing.T, root string) map[string]string {
	t.Helper()
	contents := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		src, err := os.ReadFile(path)
		contents[filepath.ToSlash(path)] = string(src)
		return err
	})
	if err != nil {
		t.Fatalf("read %s: %v", root, err)
	}
	return contents
}

// assertRefused runs a creation for real and under --dry-run, and holds both to
// one exit code, one message, an empty stdout and an untouched corpus.
func assertRefused(t *testing.T, code int, wants []string, args ...string) {
	t.Helper()
	before := treeContents(t, ".")
	for _, extra := range [][]string{nil, {"--dry-run"}, {"--format", "json"}, {"--dry-run", "--format", "json"}} {
		got := run(t, append(slices.Clone(args), extra...)...)
		assertExit(t, got, code)
		if got.stdout != "" {
			t.Errorf("%v: stdout = %q, want nothing", extra, got.stdout)
		}
		for _, want := range append([]string{"nothing was written"}, wants...) {
			if !strings.Contains(got.stderr, want) {
				t.Errorf("%v: stderr = %q, want it to contain %q", extra, got.stderr, want)
			}
		}
	}
	if after := treeContents(t, "."); !reflect.DeepEqual(after, before) {
		t.Errorf("a refused creation changed the corpus:\ngot:  %v\nwant: %v", after, before)
	}
}

func TestNewRefusesATemplateThatDropsTheRequest(t *testing.T) {
	const titled = "---\ntitle: {{ .Title }}\nstatus: proposed\ndate: YYYY-MM-DD\n---\n\n# {{ .Title }}\n"
	tests := []struct {
		name     string
		template string
		args     []string
		want     []string
	}{
		{
			name:     "a static template drops every edge",
			template: staticTemplate,
			args:     []string{"--depends-on", "0002", "--depends-on", "0001"},
			want:     []string{"docs/adr/template.md", "depends-on 0002", "depends-on 0001", "{{ .EdgeBlock }}", "title", "{{ .TitleBlock }}", "date: {{ .Date }}"},
		},
		{
			name:     "a template that writes only the title still drops the edge",
			template: titled,
			args:     []string{"--depends-on", "0002"},
			want:     []string{"docs/adr/template.md", "depends-on 0002", "{{ .EdgeBlock }}", "date: {{ .Date }}"},
		},
		{
			name:     "a retraction is as binding as an edge",
			template: staticTemplate,
			args:     []string{"--retract", "0002,depends-on,0001"},
			want:     []string{"docs/adr/template.md", "retracts 0002,depends-on,0001", "{{ .EdgeBlock }}"},
		},
		{
			name:     "an edge block below the frontmatter declares nothing",
			template: "---\ntitle: {{ .Title }}\nstatus: {{ .Status }}\ndate: {{ .Date }}\n---\n\n{{ .EdgeBlock }}\n",
			args:     []string{"--depends-on", "0002"},
			want:     []string{"depends-on 0002", "{{ .EdgeBlock }}"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			templateCorpus(t, tt.template, "")
			assertRefused(t, 3, tt.want, append([]string{"new", "Pool connections"}, tt.args...)...)
		})
	}
}

func TestNewRefusesATemplateThatDropsTheIdentifier(t *testing.T) {
	// The identifier carries a slash, so no file name can hold it and only the
	// frontmatter could have.
	t.Chdir(writeDocs(t, map[string]string{
		"docdag.yaml":          "preset: adr\ndir: docs/rfc\ntemplate: docs/rfc/template.md\nid: '^rfc/[a-z0-9]+$'\n",
		"docs/rfc/template.md": "---\ntitle: {{ .Title }}\nstatus: {{ .Status }}\ndate: {{ .Date }}\n---\n",
	}))

	assertRefused(t, 3, []string{"docs/rfc/template.md", "identifier rfc/http3", "id: {{ .ID }}"},
		"new", "Adopt HTTP/3", "--id", "rfc/http3")
}

func TestNewReadsTheStatusTheTemplateWrote(t *testing.T) {
	const template = "---\ntitle: {{ .Title }}\nstatus: proposed\ndate: {{ .Date }}\n{{ .EdgeBlock }}---\n"
	const acceptedFirst = "status_values: [accepted, proposed, superseded]\n"

	t.Run("a supersession rests on the opening status, so a different one is refused", func(t *testing.T) {
		templateCorpus(t, template, acceptedFirst)
		assertRefused(t, 3, []string{"docs/adr/template.md", `"proposed"`, `"accepted"`, "{{ .StatusBlock }}"},
			"new", "Pool connections", "--supersedes", "0002")
	})

	t.Run("a static template that also drops the edge says both", func(t *testing.T) {
		templateCorpus(t, staticTemplate, acceptedFirst)
		assertRefused(t, 3, []string{"supersedes 0002", "{{ .EdgeBlock }}", "{{ .StatusBlock }}"},
			"new", "Pool connections", "--supersedes", "0002")
	})

	t.Run("without a supersession it is a warning", func(t *testing.T) {
		templateCorpus(t, template, acceptedFirst)

		got := run(t, "new", "Pool connections", "--depends-on", "0002")

		assertExit(t, got, 0)
		assertLines(t, "created path", lines(got.stdout), []string{"docs/adr/0003-pool-connections.md"})
		warnings := lines(got.stderr)
		if len(warnings) != 1 || !strings.HasPrefix(warnings[0], "warning: ") || !strings.Contains(warnings[0], "{{ .StatusBlock }}") {
			t.Errorf("stderr = %q, want one warning naming the status directive", got.stderr)
		}
	})
}

func TestNewWarnsWhenOnlyTheTitleOrTheDateIsLost(t *testing.T) {
	assertWarnings := func(t *testing.T, stderr string) {
		t.Helper()
		warnings := lines(stderr)
		if len(warnings) != 2 {
			t.Fatalf("stderr = %q, want one warning for the title and one for the date", stderr)
		}
		for i, want := range [][]string{
			{"warning: ", "docs/adr/template.md", `title "Pool connections"`, "{{ .TitleBlock }}"},
			{"warning: ", "docs/adr/template.md", "date ", "date: {{ .Date }}"},
		} {
			for _, part := range want {
				if !strings.Contains(warnings[i], part) {
					t.Errorf("warning %d = %q, want it to contain %q", i, warnings[i], part)
				}
			}
		}
	}

	t.Run("the document is written all the same", func(t *testing.T) {
		templateCorpus(t, staticTemplate, "")
		planned := run(t, "new", "Pool connections", "--dry-run")
		assertExit(t, planned, 0)
		assertLines(t, "plan", lines(planned.stdout), []string{"create 0003 docs/adr/0003-pool-connections.md"})
		assertWarnings(t, planned.stderr)

		got := run(t, "new", "Pool connections")
		assertExit(t, got, 0)
		assertLines(t, "created path", lines(got.stdout), []string{"docs/adr/0003-pool-connections.md"})
		assertWarnings(t, got.stderr)
		src, err := os.ReadFile("docs/adr/0003-pool-connections.md")
		if err != nil {
			t.Fatalf("read created document: %v", err)
		}
		if string(src) != staticTemplate {
			t.Errorf("created document =\n%s\nwant the template as it stands", src)
		}
	})

	t.Run("json stays one object on stdout", func(t *testing.T) {
		templateCorpus(t, staticTemplate, "")
		planned := run(t, "new", "Pool connections", "--dry-run", "--format", "json")
		assertExit(t, planned, 0)
		if plan := decodeJSON[render.Plan](t, planned.stdout); plan.ID != "0003" {
			t.Errorf("plan = %+v, want 0003", plan)
		}
		assertWarnings(t, planned.stderr)

		got := run(t, "new", "Pool connections", "--format", "json")
		assertExit(t, got, 0)
		if created := decodeJSON[render.Created](t, got.stdout); created.Path != "docs/adr/0003-pool-connections.md" {
			t.Errorf("payload = %+v, want the created path", created)
		}
		assertWarnings(t, got.stderr)
	})
}

// TestNewFillsThisRepositorysOwnTemplate runs the configuration and the
// template DocDag keeps its own decisions with, so a template gone static fails
// here rather than in the next record somebody writes.
func TestNewFillsThisRepositorysOwnTemplate(t *testing.T) {
	const record = "---\ntitle: %s\nstatus: accepted\ndate: 2025-01-01\n---\n\n# %[1]s\n\n## コンテキスト\n\n## 決定\n\n## 検討した代替案\n\n## 影響とトレードオフ\n"
	files := map[string]string{
		"docs/ADR/0001-first.md":  fmt.Sprintf(record, "First"),
		"docs/ADR/0002-second.md": fmt.Sprintf(record, "Second"),
	}
	for _, name := range []string{"docdag.yaml", "docs/ADR/template.md"} {
		src, err := os.ReadFile(filepath.Join("..", filepath.FromSlash(name)))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		files[name] = string(src)
	}
	t.Chdir(writeDocs(t, files))
	const title = `Pool connections: the "shared" pool # not per request`

	got := run(t, "new", title, "--supersedes", "0002", "--depends-on", "0001")

	assertExit(t, got, 0)
	if got.stderr != "" {
		t.Errorf("stderr = %q, want nothing: the template carries every field", got.stderr)
	}
	const path = "docs/ADR/0003-pool-connections-the-shared-pool-not-per-request.md"
	assertLines(t, "created path", lines(got.stdout), []string{path})
	doc, err := parse.File(path, config.ADRPreset())
	if err != nil {
		t.Fatalf("parse created document: %v", err)
	}
	if doc.Err != nil || !doc.MatchesPattern || doc.ID != "0003" {
		t.Errorf("document = %+v, want a managed 0003", doc)
	}
	for key, want := range map[string]string{"title": title, "status": "proposed"} {
		if value, _ := parse.Attr(doc.Frontmatter, key); value != want {
			t.Errorf("%s = %q, want %q", key, value, want)
		}
	}
	if date, _ := parse.Attr(doc.Frontmatter, "date"); date == "" {
		t.Error("the document carries no date")
	} else if _, err := time.Parse(newdoc.DateLayout, date); err != nil {
		t.Errorf("date = %q, want a %s date: %v", date, newdoc.DateLayout, err)
	}
	for key, want := range map[string][]string{"supersedes": {"0002"}, "depends-on": {"0001"}} {
		if refs, invalid := parse.Refs(doc.Frontmatter, key); !slices.Equal(refs, want) || len(invalid) > 0 {
			t.Errorf("%s = %q (invalid %q), want %q", key, refs, invalid, want)
		}
	}
	for _, want := range []string{"# 0003: " + title + "\n", "<この決定が必要になった背景。"} {
		if !strings.Contains(doc.Body, want) {
			t.Errorf("body =\n%s\nwant it to contain %q", doc.Body, want)
		}
	}
	validated := run(t, "validate")
	assertExit(t, validated, 0)
	assertPrefixes(t, "findings", findingLines(validated.stdout), nil)
}

func TestNewFillsTheDocumentedTemplate(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "docs", "configuration.md"))
	if err != nil {
		t.Fatalf("read the configuration reference: %v", err)
	}
	_, after, found := strings.Cut(string(src), "```markdown\n---\n{{ .IdentityBlock }}")
	template, _, closed := strings.Cut(after, "```\n")
	if !found || !closed {
		t.Fatal("docs/configuration.md shows no complete template")
	}
	templateCorpus(t, "---\n{{ .IdentityBlock }}"+template, "")

	got := run(t, "new", "Pool: one per process", "--depends-on", "0002", "--retract", "0002,depends-on,0001")

	assertExit(t, got, 0)
	if got.stderr != "" {
		t.Errorf("stderr = %q, want nothing", got.stderr)
	}
	validated := run(t, "validate")
	assertExit(t, validated, 0)
	assertPrefixes(t, "findings", findingLines(validated.stdout), nil)
}

func TestNewWritesATitleYAMLReadsBack(t *testing.T) {
	corpora := []struct {
		name   string
		config string
		args   []string
	}{
		{name: "the built-in template", config: "preset: adr\ndir: docs/adr\nfilename: \"{id}.md\"\n"},
		{name: "the section skeleton", config: "preset: adr\ndir: docs/adr\nfilename: \"{id}.md\"\nsections:\n  required: [Context]\n"},
		{name: "a kind template", config: "preset: adr\nkinds:\n  note:\n    dir: docs/adr\n", args: []string{"--kind", "note"}},
	}
	tests := []struct {
		title string
		want  string
	}{
		{title: "Use connection pooling", want: "Use connection pooling"},
		{title: "接続プールを使う", want: "接続プールを使う"},
		{title: `Adopt the "strangler fig" pattern`, want: `Adopt the "strangler fig" pattern`},
		{title: "Probe: title with colon", want: `"Probe: title with colon"`},
		{title: "Drop the cache #2", want: `"Drop the cache #2"`},
		{title: "# is not a heading", want: `"# is not a heading"`},
		{title: "- starts with a dash", want: `"- starts with a dash"`},
		{title: "[draft] Pool connections", want: `"[draft] Pool connections"`},
		{title: `"Quoted" first word`, want: `"\"Quoted\" first word"`},
		{title: `日本語の "引用" と: コロン # 記号`, want: `"日本語の \"引用\" と: コロン # 記号"`},
		{title: "null", want: `"null"`},
	}
	for _, corpus := range corpora {
		t.Run(corpus.name, func(t *testing.T) {
			t.Chdir(writeDocs(t, map[string]string{"docdag.yaml": corpus.config, "docs/adr/.keep": ""}))
			for _, tt := range tests {
				t.Run(tt.title, func(t *testing.T) {
					// A title may open with a dash, which only `--` keeps from
					// being read as a flag.
					got := run(t, append(append([]string{"new"}, corpus.args...), "--", tt.title)...)
					assertExit(t, got, 0)
					if got.stderr != "" {
						t.Errorf("stderr = %q, want nothing", got.stderr)
					}
					src, err := os.ReadFile(strings.TrimSpace(got.stdout))
					if err != nil {
						t.Fatalf("read created document: %v", err)
					}
					if !strings.Contains(string(src), "\ntitle: "+tt.want+"\n") {
						t.Errorf("created document =\n%s\nwant title: %s", src, tt.want)
					}
					if !strings.Contains(string(src), "\n# "+tt.title+"\n") {
						t.Errorf("created document =\n%s\nwant the raw title as its heading", src)
					}
				})
			}
			validated := run(t, "validate")
			if got := findingLines(validated.stdout); slices.ContainsFunc(got, func(line string) bool { return strings.Contains(line, "invalid_frontmatter") }) {
				t.Errorf("findings = %q, want no invalid_frontmatter", got)
			}
		})
	}
}

func TestNewRefusesARawTitleYAMLMisreads(t *testing.T) {
	const raw = "---\ntitle: {{ .Title }}\nstatus: {{ .Status }}\ndate: {{ .Date }}\n{{ .EdgeBlock }}---\n\n# {{ .Title }}\n"
	tests := []struct {
		name  string
		title string
		want  string
	}{
		{name: "a colon breaks the block", title: "Probe: title with colon", want: "mapping value is not allowed in this context"},
		{name: "a comment cuts the title short", title: "Drop the cache #2", want: `reads "Drop the cache"`},
		{name: "a bracket turns it into a list", title: "[draft]", want: "[draft]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			templateCorpus(t, raw, "filename: \"{id}.md\"\n")
			assertRefused(t, 3, []string{"docs/adr/template.md", "{{ .TitleBlock }}", tt.want}, "new", tt.title)
		})
	}

	t.Run("a title YAML reads as written needs no quoting", func(t *testing.T) {
		templateCorpus(t, raw, "")
		got := run(t, "new", "Pool connections", "--depends-on", "0001")
		assertExit(t, got, 0)
		if got.stderr != "" {
			t.Errorf("stderr = %q, want nothing", got.stderr)
		}
	})

	for _, quoted := range []string{`title: {{ printf "%q" .Title }}` + "\n", "{{ .TitleBlock }}"} {
		t.Run("a template that quotes it is accepted: "+strings.TrimSpace(quoted), func(t *testing.T) {
			templateCorpus(t, strings.Replace(raw, "title: {{ .Title }}\n", quoted, 1), "filename: \"{id}.md\"\n")
			for _, title := range []string{"Probe: title with colon", `日本語の "引用" と: コロン # 記号`} {
				got := run(t, "new", title)
				assertExit(t, got, 0)
				if got.stderr != "" {
					t.Errorf("stderr = %q, want nothing", got.stderr)
				}
			}
			validated := run(t, "validate")
			assertExit(t, validated, 0)
			assertPrefixes(t, "findings", findingLines(validated.stdout), nil)
		})
	}

	t.Run("a template broken for every title is not blamed on this one", func(t *testing.T) {
		templateCorpus(t, "---\ntitle: {{ .Title }}\nstatus: [proposed\n---\n", "")
		assertRefused(t, 3, []string{"docs/adr/template.md", "line "}, "new", "Pool connections")
		if got := run(t, "new", "Pool connections"); strings.Contains(got.stderr, "TitleBlock") {
			t.Errorf("stderr = %q, want no advice about the title", got.stderr)
		}
	})
}

func TestNewRefusesAFileNameDiscoverySkips(t *testing.T) {
	corpus := func(t *testing.T, filename string) {
		t.Helper()
		t.Chdir(writeDocs(t, map[string]string{
			"docdag.yaml":            "preset: adr\ndir: docs/adr\n" + filename,
			"docs/adr/0001-first.md": "---\ntitle: First\nstatus: accepted\ndate: 2025-01-01\n---\n",
		}))
	}

	t.Run("a title outside ASCII is the caller's to change", func(t *testing.T) {
		corpus(t, "")
		assertRefused(t, 2, []string{"0002-接続プールを使う.md", `filename: "{id}.md"`}, "new", "接続プールを使う")
	})

	t.Run("a filename template no title can satisfy is the configuration's", func(t *testing.T) {
		corpus(t, "filename: \"{id}_{slug}.md\"\n")
		assertRefused(t, 3, []string{"0002_pool-connections.md", "{id}_{slug}.md"}, "new", "Pool connections")
	})

	t.Run("a bare identifier carries any title", func(t *testing.T) {
		corpus(t, "filename: \"{id}.md\"\n")
		got := run(t, "new", "接続プールを使う")
		assertExit(t, got, 0)
		assertLines(t, "created path", lines(got.stdout), []string{"docs/adr/0002.md"})
		validated := run(t, "validate")
		assertExit(t, validated, 0)
		assertPrefixes(t, "findings", findingLines(validated.stdout), nil)
	})
}

func TestNewWritesTheConfiguredStatusField(t *testing.T) {
	t.Chdir(writeDocs(t, map[string]string{
		"docdag.yaml":            "preset: adr\ndir: docs/adr\nstatus_field: state\nstatus_values: [accepted, superseded]\n",
		"docs/adr/0001-first.md": "---\ntitle: First\nstate: accepted\ndate: 2025-01-01\n---\n",
	}))

	got := run(t, "new", "Pool connections", "--supersedes", "0001")

	assertExit(t, got, 0)
	if got.stderr != "" {
		t.Errorf("stderr = %q, want nothing", got.stderr)
	}
	binding := run(t, "query", "--binding")
	assertExit(t, binding, 0)
	assertLines(t, "binding", lines(binding.stdout), []string{"0002"})
}

func TestNewHelpReflectsBindingRewritesAndGenericFlags(t *testing.T) {
	got := run(t, "new", "--help")
	assertExit(t, got, 0)
	for _, want := range []string{"--edge", "--edge-attr", "--retract", "binding", "status_drift"} {
		if !strings.Contains(got.stdout, want) {
			t.Errorf("help output missing %q:\n%s", want, got.stdout)
		}
	}
}
