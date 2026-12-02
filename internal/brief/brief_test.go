package brief

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Kaikei-e/DocDag/config"
	"github.com/Kaikei-e/DocDag/internal/graph"
	"github.com/Kaikei-e/DocDag/internal/parse"
	"github.com/Kaikei-e/DocDag/model"
)

func TestSectionTakesTheFirstParagraphUnderTheHeading(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		section string
		want    string
	}{
		{
			name:    "an exact heading",
			body:    "# Title\n\n## Decision\n\nWe chose the boring option.\n\nAnd then some more.\n",
			section: "Decision",
			want:    "We chose the boring option.",
		},
		{
			name:    "the MADR outcome heading beats a sibling sharing the prefix",
			body:    "## Decision Drivers\n\n- cost\n\n## Decision Outcome\n\nChosen option: the bucket.\n",
			section: "Decision",
			want:    "Chosen option: the bucket.",
		},
		{
			name:    "an H3 counts",
			body:    "### Decision\n\nA smaller heading still names the section.\n",
			section: "Decision",
			want:    "A smaller heading still names the section.",
		},
		{
			name:    "the match is case insensitive",
			body:    "## CONSEQUENCES\n\nThe bill grows.\n",
			section: "consequences",
			want:    "The bill grows.",
		},
		{
			name:    "a paragraph keeps its own line breaks",
			body:    "## Decision\n\nOne line.\nAnd its continuation.\n\nA second paragraph.\n",
			section: "Decision",
			want:    "One line.\nAnd its continuation.",
		},
		{
			name:    "a following heading ends the paragraph",
			body:    "## Decision\nStraight after the heading.\n## Consequences\n\nLater.\n",
			section: "Decision",
			want:    "Straight after the heading.",
		},
		{
			name:    "a heading inside a fenced block is not a heading",
			body:    "## Context\n\n```md\n## Decision\n\nNot this one.\n```\n\n## Decision\n\nThis one.\n",
			section: "Decision",
			want:    "This one.",
		},
		{
			name:    "an H1 is not a section",
			body:    "# Decision\n\nThe document title is not a section.\n",
			section: "Decision",
			want:    "",
		},
		{
			name:    "an absent section has no paragraph",
			body:    "## Context\n\nNothing was decided.\n",
			section: "Decision",
			want:    "",
		},
		{
			name:    "an empty section has no paragraph",
			body:    "## Decision\n\n## Consequences\n\nLater.\n",
			section: "Decision",
			want:    "",
		},
		{
			name:    "a child heading followed by a fenced code block returns the child heading text",
			body:    "## 決定\n\n### D1. 辺仕様に target を追加する\n\n```yaml\nedges:\n  - name: enforces\n```\n\n- prose after block\n",
			section: "決定",
			want:    "D1. 辺仕様に target を追加する",
		},
		{
			name:    "a child heading followed by prose returns heading and first paragraph",
			body:    "## 決定\n\n### D1. 辺仕様に target を追加する\n\n対象文書に対する条件を宣言する。\n次の行。\n\n二段落目。\n",
			section: "決定",
			want:    "D1. 辺仕様に target を追加する\n対象文書に対する条件を宣言する。\n次の行。",
		},
		{
			name:    "a child heading followed by another heading returns only the child heading",
			body:    "## 決定\n\n### D1. First ###\n\n### D2. Second\n\nBody.\n",
			section: "決定",
			want:    "D1. First",
		},
		{
			name:    "a child heading followed by tilde fence stops before fence and ignores headings inside fence",
			body:    "## 決定\n\n### D1. Tilde fence\n\n~~~md\n# fake\n~~~\n",
			section: "決定",
			want:    "D1. Tilde fence",
		},
		{
			name:    "an H3 section returns H4 child heading and prose",
			body:    "### Decision\n\n#### Option A\n\nUse Option A.\n",
			section: "Decision",
			want:    "Option A\nUse Option A.",
		},
		{
			name:    "an H3 section stops empty before a sibling H3 or parent H2",
			body:    "### Decision\n\n## Consequences\n\nLater.\n",
			section: "Decision",
			want:    "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Section(tt.body, tt.section); got != tt.want {
				t.Errorf("Section = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestDefaultExcerptFallbacks(t *testing.T) {
	tests := []struct {
		name string
		body string
		want string
	}{
		{
			name: "English MADR prefers Decision Outcome",
			body: "# Title\n\n## Decision Drivers\n\n- cost\n\n## Decision Outcome\n\nChosen option: S3.\n",
			want: "Chosen option: S3.",
		},
		{
			name: "Japanese decision section with child heading and code block",
			body: "# 0002\n\n## ステータス\n\nAccepted\n\n## コンテキスト\n\n背景。\n\n## 決定\n\n### D1. 辺仕様に target を追加する\n\n```yaml\nedges: []\n```\n",
			want: "D1. 辺仕様に target を追加する",
		},
		{
			name: "Japanese summary fallback headings",
			body: "# 0001\n\n## 結論\n\n結論の段落。\n",
			want: "結論の段落。",
		},
		{
			name: "English Summary heading fallback",
			body: "# Note\n\n## Summary\n\nShort summary.\n",
			want: "Short summary.",
		},
		{
			name: "spec clause without H2 returns lead paragraph",
			body: "# Every claim carries evidence\n\nA report states what it measured and how.\n\nSecond paragraph.\n",
			want: "A report states what it measured and how.",
		},
		{
			name: "lead paragraph skips fenced code blocks",
			body: "# Title\n\n```yaml\n# fake heading\nkey: val\n```\n\nActual lead paragraph.\n",
			want: "Actual lead paragraph.",
		},
		{
			name: "custom H2 fallback skips metadata headings",
			body: "# Title\n\n## Status\n\nAccepted\n\n## Date\n\n2026-01-01\n\n## ステータス\n\nAccepted\n\n## Rationale\n\nBecause latency matters.\n",
			want: "Because latency matters.",
		},
		{
			name: "lead paragraph before metadata-only headings",
			body: "# Title\n\nIntro summary.\n\n## Status\n\nAccepted\n",
			want: "Intro summary.",
		},
		{
			name: "only metadata headings returns empty instead of status value",
			body: "# Title\n\n## Status\n\nAccepted\n\n## Metadata\n\nOwner: team\n",
			want: "",
		},
		{
			name: "empty body with only title returns empty",
			body: "# Title\n",
			want: "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := DefaultExcerpt(tt.body); got != tt.want {
				t.Errorf("DefaultExcerpt = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestBuildExplicitSectionIsStrictWhileEmptyUsesDefaultExcerpt(t *testing.T) {
	dir := t.TempDir()
	docPath := filepath.Join(dir, "0001-japanese.md")
	content := "---\ntitle: Japanese decision\nstatus: accepted\ndate: 2026-09-01\n---\n\n# 0001\n\n## 決定\n\n### D1. 決定の内容\n\n```yaml\nkey: value\n```\n"
	if err := os.WriteFile(docPath, []byte(content), 0o600); err != nil {
		t.Fatalf("write doc: %v", err)
	}
	cfg := config.ADRPreset()
	cfg.Dir = dir
	docs, err := parse.Dir(dir, cfg)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	g := graph.Build(docs, cfg)

	fallback, err := Build(g, cfg, "0001", Options{Depth: 1})
	if err != nil {
		t.Fatalf("Build default: %v", err)
	}
	if fallback.Ref.Excerpt != "D1. 決定の内容" {
		t.Errorf("default excerpt = %q, want %q", fallback.Ref.Excerpt, "D1. 決定の内容")
	}

	strict, err := Build(g, cfg, "0001", Options{Depth: 1, Section: "Nonexistent"})
	if err != nil {
		t.Fatalf("Build strict: %v", err)
	}
	if strict.Ref.Excerpt != "" {
		t.Errorf("strict excerpt = %q, want empty when explicit section is absent", strict.Ref.Excerpt)
	}
}

func TestFullSectionPreservesTablesListsSubheadingsAndFences(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		section string
		want    string
	}{
		{
			name:    "paragraph followed by markdown table and bullet list",
			body:    "# 0979\n\n## 運用面の予算\n\n例外コードの一覧。\n\n| Code | Meaning |\n| --- | --- |\n| E001 | timeout |\n| E002 | quota |\n\n- retry on E001\n- fail on E002\n\n## 帰結\n\nNext section.\n",
			section: "運用面の予算",
			want:    "例外コードの一覧。\n\n| Code | Meaning |\n| --- | --- |\n| E001 | timeout |\n| E002 | quota |\n\n- retry on E001\n- fail on E002",
		},
		{
			name:    "preserves child subheadings and fenced code containing fake sibling headings",
			body:    "## Decision\n\nOverview.\n\n### Part A\n\n```md\n## Not a boundary\n```\n\nStill Part A.\n\n## Consequences\n\nLater.\n",
			section: "Decision",
			want:    "Overview.\n\n### Part A\n\n```md\n## Not a boundary\n```\n\nStill Part A.",
		},
		{
			name:    "stops at sibling H3 or parent H2 when matched at H3",
			body:    "### Part A\n\nFirst para.\n\nSecond para.\n\n### Part B\n\nOther.\n",
			section: "Part A",
			want:    "First para.\n\nSecond para.",
		},
		{
			name:    "empty section returns empty string",
			body:    "## Decision\n\n## Consequences\n\nLater.\n",
			section: "Decision",
			want:    "",
		},
		{
			name:    "absent section returns empty string",
			body:    "## Context\n\nOnly context.\n",
			section: "Decision",
			want:    "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := FullSection(tt.body, tt.section); got != tt.want {
				t.Errorf("FullSection = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestBuildExplicitSectionUsesFullSectionForRefAndFirstParagraphForNeighbours(t *testing.T) {
	dir := t.TempDir()
	doc1 := "---\ntitle: Base\nstatus: accepted\ndate: 2026-09-01\n---\n\n# 0001\n\n## Consequences\n\nBase first paragraph.\n\n| Key | Val |\n| --- | --- |\n| A | 1 |\n"
	doc2 := "---\ntitle: Dependent\nstatus: accepted\ndate: 2026-09-02\ndepends-on:\n  - \"0001\"\n---\n\n# 0002\n\n## Consequences\n\nRef intro.\n\n| Code | Action |\n| --- | --- |\n| E001 | Retry |\n\n### Notes\n\nKeep bounded.\n\n## Related\n\nOther.\n"
	if err := os.WriteFile(filepath.Join(dir, "0001-base.md"), []byte(doc1), 0o600); err != nil {
		t.Fatalf("write doc1: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "0002-dependent.md"), []byte(doc2), 0o600); err != nil {
		t.Fatalf("write doc2: %v", err)
	}
	cfg := config.ADRPreset()
	cfg.Dir = dir
	docs, err := parse.Dir(dir, cfg)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	g := graph.Build(docs, cfg)

	b, err := Build(g, cfg, "0002", Options{Depth: 1, Section: "Consequences", Budget: DefaultBudget})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	wantRef := "Ref intro.\n\n| Code | Action |\n| --- | --- |\n| E001 | Retry |\n\n### Notes\n\nKeep bounded."
	if b.Ref.Excerpt != wantRef {
		t.Errorf("Ref.Excerpt = %q, want %q", b.Ref.Excerpt, wantRef)
	}
	if len(b.Descendants) != 1 {
		t.Fatalf("Descendants = %+v, want 1", b.Descendants)
	}
	if b.Descendants[0].Excerpt != "Base first paragraph." {
		t.Errorf("Descendant excerpt = %q, want first paragraph only", b.Descendants[0].Excerpt)
	}
}

func TestBuildReportsTheReferenceItself(t *testing.T) {
	b := testBuild(t, "ok-madr", "0002", Options{Depth: 1})

	if b.SchemaVersion != SchemaVersion {
		t.Errorf("schemaVersion = %d, want %d", b.SchemaVersion, SchemaVersion)
	}
	// The brief is headed by the revision the corpus was read under, so a
	// caller can pin what it was handed.
	if b.PresetVersion != config.ADRPresetVersion {
		t.Errorf("presetVersion = %d, want the preset's %d", b.PresetVersion, config.ADRPresetVersion)
	}
	if b.Ref.ID != model.ID("0002") {
		t.Errorf("ref = %+v, want 0002", b.Ref)
	}
	if b.Ref.Title != "Store thumbnails on the local disk" {
		t.Errorf("ref title = %q, want the frontmatter title", b.Ref.Title)
	}
	if b.Ref.Status != "superseded" {
		t.Errorf("ref status = %q, want the projected status", b.Ref.Status)
	}
	if !strings.HasPrefix(b.Ref.Excerpt, "Chosen option: a directory on the local disk") {
		t.Errorf("ref excerpt = %q, want the decision outcome paragraph", b.Ref.Excerpt)
	}
}

func TestBuildResolvesASupersededReference(t *testing.T) {
	b := testBuild(t, "ok-madr", "0002", Options{Depth: 1})

	testAssertIDs(t, "resolvesTo", b.ResolvesTo, []string{"0003"})
	// The successor is already reported as the resolution, so the neighbourhood
	// must not spend the budget on it twice.
	testAssertIDs(t, "ancestors", b.Ancestors, nil)
	testAssertIDs(t, "descendants", b.Descendants, nil)
}

func TestBuildLeavesACurrentReferenceUnresolved(t *testing.T) {
	b := testBuild(t, "ok-madr", "0004", Options{Depth: 1})

	testAssertIDs(t, "resolvesTo", b.ResolvesTo, nil)
	testAssertIDs(t, "descendants", b.Descendants, []string{"0003"})
}

func TestBuildWalksToTheRequestedDepth(t *testing.T) {
	shallow := testBuild(t, "ok-madr", "0001", Options{Depth: 1})
	testAssertIDs(t, "ancestors at depth 1", shallow.Ancestors, []string{"0003"})

	deep := testBuild(t, "ok-madr", "0001", Options{Depth: 2, All: true})
	testAssertIDs(t, "ancestors at depth 2", deep.Ancestors, []string{"0003", "0004"})
}

func TestBuildKeepsOnlyBindingNeighboursUnlessAskedForAll(t *testing.T) {
	binding := testBuild(t, "ok-madr", "0001", Options{Depth: 2})
	testAssertIDs(t, "ancestors", binding.Ancestors, []string{"0003"})

	all := testBuild(t, "ok-madr", "0001", Options{Depth: 2, All: true})
	testAssertIDs(t, "ancestors", all.Ancestors, []string{"0003", "0004"})
}

func TestBuildRestrictsTheWalkToTheGivenEdgeTypes(t *testing.T) {
	b := testBuild(t, "ok-madr", "0001", Options{Depth: 2, All: true, Types: []model.EdgeType{"supersedes"}})

	testAssertIDs(t, "ancestors", b.Ancestors, nil)
}

func TestBuildSpendsTheWholeBudgetWhenItIsEnough(t *testing.T) {
	opts := Options{Depth: 2, All: true}
	full := testBuild(t, "ok-madr", "0001", opts)
	if full.Budget.Degraded != 0 {
		t.Fatalf("degraded = %d, want none without a limit", full.Budget.Degraded)
	}

	opts.Budget = full.Budget.Used
	exact := testBuild(t, "ok-madr", "0001", opts)

	if exact.Budget.Degraded != 0 {
		t.Errorf("degraded = %d, want none: the budget covers the report exactly", exact.Budget.Degraded)
	}
	if exact.Budget.Used != full.Budget.Used {
		t.Errorf("used = %d, want %d", exact.Budget.Used, full.Budget.Used)
	}
}

func TestBuildDegradesTheEntriesThatDoNotFitTheBudget(t *testing.T) {
	opts := Options{Depth: 2, All: true}
	full := testBuild(t, "ok-madr", "0001", opts)

	opts.Budget = full.Budget.Used - 1
	tight := testBuild(t, "ok-madr", "0001", opts)

	if tight.Budget.Limit != opts.Budget {
		t.Errorf("limit = %d, want %d", tight.Budget.Limit, opts.Budget)
	}
	if tight.Budget.Used > opts.Budget {
		t.Errorf("used = %d, want it inside the budget of %d", tight.Budget.Used, opts.Budget)
	}
	if tight.Budget.Degraded != 1 {
		t.Fatalf("degraded = %d, want the one entry that did not fit", tight.Budget.Degraded)
	}
	if tight.Ref.Excerpt != full.Ref.Excerpt {
		t.Error("the reference lost its excerpt, want the budget spent on it first")
	}
	// The budget drops whole excerpts from the end: a half sentence is worse
	// than a one-line entry.
	kept, dropped := testExcerptRun(t, full, tight)
	if dropped != 1 || kept != len(testEntries(full))-1 {
		t.Errorf("kept %d excerpts and dropped %d, want the last one dropped", kept, dropped)
	}
}

func TestBuildRejectsAnUnknownReference(t *testing.T) {
	g, cfg := testCorpus(t, "ok-madr")

	if _, err := Build(g, cfg, model.ID("0099"), Options{Depth: 1}); err == nil {
		t.Fatal("err = nil, want an unknown reference reported")
	}
}

func TestEntryLineNamesTheDocument(t *testing.T) {
	e := Entry{ID: "0002", Title: "Store thumbnails", Status: "superseded", Path: "docs/adr/0002-store.md"}

	want := "0002  Store thumbnails  [superseded]  docs/adr/0002-store.md"
	if got := e.Line(); got != want {
		t.Errorf("Line = %q, want %q", got, want)
	}
}

func TestBuildSurfacesRetractionsOnInvolvedDocuments(t *testing.T) {
	g, cfg := testCorpus(t, "ok-madr")
	g.Retractions = []model.Retraction{
		{From: "0003", To: "0002", Type: config.EdgeSupersedes, By: "0004"},
	}

	want := Retraction{Edge: config.EdgeSupersedes, From: "0003", To: "0002", By: "0004"}
	for _, id := range []model.ID{"0003", "0002", "0004"} {
		b, err := Build(g, cfg, id, Options{Depth: 1})
		if err != nil {
			t.Fatalf("Build(%s): %v", id, err)
		}
		if len(b.Retracted) != 1 || b.Retracted[0] != want {
			t.Errorf("Build(%s).Retracted = %+v, want [%+v]", id, b.Retracted, want)
		}
	}

	unaffected, err := Build(g, cfg, "0001", Options{Depth: 1})
	if err != nil {
		t.Fatalf("Build(0001): %v", err)
	}
	if len(unaffected.Retracted) != 0 {
		t.Errorf("Build(0001).Retracted = %v, want empty", unaffected.Retracted)
	}
}

func TestBuildUsesInMemoryBodyInsteadOfDiskWhenBodyLineIsSet(t *testing.T) {
	dir := t.TempDir()
	docPath := filepath.Join(dir, "0001-memo.md")
	original := "---\ntitle: Memo\nstatus: accepted\ndate: 2026-09-01\n---\n\n# 0001\n\n## Decision\n\nSnapshot body.\n"
	if err := os.WriteFile(docPath, []byte(original), 0o600); err != nil {
		t.Fatalf("write doc: %v", err)
	}
	cfg := config.ADRPreset()
	cfg.Dir = dir
	docs, err := parse.Dir(dir, cfg)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	g := graph.Build(docs, cfg)

	// Overwrite the file on disk after parsing to simulate a working tree that
	// diverged from the parsed snapshot.
	modified := "---\ntitle: Memo\nstatus: accepted\ndate: 2026-09-01\n---\n\n# 0001\n\n## Decision\n\nWorking tree body.\n"
	if err := os.WriteFile(docPath, []byte(modified), 0o600); err != nil {
		t.Fatalf("overwrite doc: %v", err)
	}

	b, err := Build(g, cfg, "0001", Options{Depth: 1})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if b.Ref.Excerpt != "Snapshot body." {
		t.Errorf("Ref.Excerpt = %q, want %q from in-memory Body", b.Ref.Excerpt, "Snapshot body.")
	}

	// Synthetic nodes with BodyLine == 0 still fall back to reading from disk.
	g.Nodes["0001"].Body = ""
	g.Nodes["0001"].BodyLine = 0
	fallback, err := Build(g, cfg, "0001", Options{Depth: 1})
	if err != nil {
		t.Fatalf("Build fallback: %v", err)
	}
	if fallback.Ref.Excerpt != "Working tree body." {
		t.Errorf("fallback Excerpt = %q, want %q from disk", fallback.Ref.Excerpt, "Working tree body.")
	}
}

func TestTokensMeasuresRunesByDisplayWidth(t *testing.T) {
	tests := []struct {
		name string
		s    string
		want int
	}{
		{name: "empty", s: "", want: 0},
		{name: "4 ASCII chars", s: "abcd", want: 1},
		{name: "5 ASCII chars", s: "abcde", want: 2},
		{name: "2 Kanji", s: "決定", want: 1},
		{name: "4 Hiragana", s: "あいうえ", want: 2},
		{name: "3 Katakana", s: "アイウ", want: 2},
		{name: "2 Hangul", s: "한글", want: 1},
		{name: "fullwidth forms and CJK punctuation", s: "（Ａ）「決定」。", want: 4},
		{name: "halfwidth katakana is narrow", s: "ｱｲｳｴ", want: 1},
		{name: "mixed ASCII and Japanese", s: "ADR決定", want: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tokens(tt.s); got != tt.want {
				t.Errorf("tokens(%q) = %d, want %d", tt.s, got, tt.want)
			}
		})
	}
	// 100 Japanese characters = 200 width units = 50 tokens (whereas UTF-8 bytes
	// would be 300 bytes = 75 tokens).
	jp := strings.Repeat("あ", 100)
	if got := tokens(jp); got != 50 {
		t.Errorf("100 Japanese runes = %d tokens, want 50", got)
	}
}

func TestApplyBudgetExplicitSectionTruncatesAtLineBoundaryAndDegradesNeighboursFirst(t *testing.T) {
	dir := t.TempDir()
	base := "---\ntitle: Base decision\nstatus: accepted\ndate: 2026-09-01\n---\n\n# 0001\n\n## Decision\n\nBase first paragraph with enough prose to cost tokens.\n"
	longLines := make([]string, 30)
	for i := range longLines {
		longLines[i] = "Line of decision prose that adds to the section token budget."
	}
	ref := "---\ntitle: Main decision\nstatus: accepted\ndate: 2026-09-02\ndepends-on:\n  - \"0001\"\n---\n\n# 0002\n\n## Decision\n\n" + strings.Join(longLines, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(dir, "0001-base.md"), []byte(base), 0o600); err != nil {
		t.Fatalf("write base: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "0002-main.md"), []byte(ref), 0o600); err != nil {
		t.Fatalf("write ref: %v", err)
	}
	cfg := config.ADRPreset()
	cfg.Dir = dir
	docs, err := parse.Dir(dir, cfg)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	g := graph.Build(docs, cfg)

	full, err := Build(g, cfg, "0002", Options{Depth: 1, Section: "Decision", Budget: 0})
	if err != nil {
		t.Fatalf("Build unbounded: %v", err)
	}
	if full.Ref.Truncated {
		t.Fatal("unbounded build should not be truncated")
	}

	// Budget covers <ref>'s full section + headers, leaving no room for neighbour excerpt:
	// neighbour must degrade while <ref> keeps its full section untruncated.
	refCost := tokens(full.Ref.Line()) + tokens(full.Descendants[0].Line()) + tokens(full.Ref.Excerpt)
	keepRefOnly, err := Build(g, cfg, "0002", Options{Depth: 1, Section: "Decision", Budget: refCost})
	if err != nil {
		t.Fatalf("Build keepRefOnly: %v", err)
	}
	if keepRefOnly.Ref.Truncated {
		t.Errorf("Ref.Truncated = true, want false when ref fits after dropping neighbour")
	}
	if keepRefOnly.Ref.Excerpt != full.Ref.Excerpt {
		t.Error("Ref.Excerpt was modified even though it fits once neighbour degrades")
	}
	if keepRefOnly.Descendants[0].Excerpt != "" || keepRefOnly.Budget.Degraded != 1 {
		t.Errorf("neighbour not degraded first: excerpt=%q degraded=%d", keepRefOnly.Descendants[0].Excerpt, keepRefOnly.Budget.Degraded)
	}

	// Tighter budget forces <ref> truncation at a line boundary with the marker.
	tightLimit := 120
	tight, err := Build(g, cfg, "0002", Options{Depth: 1, Section: "Decision", Budget: tightLimit})
	if err != nil {
		t.Fatalf("Build tight: %v", err)
	}
	if !tight.Ref.Truncated {
		t.Fatal("Ref.Truncated = false, want true")
	}
	refTokens := tokens(tight.Ref.Line()) + tokens(tight.Ref.Excerpt)
	if refTokens > tightLimit {
		t.Errorf("ref tokens = %d, want <= %d", refTokens, tightLimit)
	}
	wantUsed := refTokens + tokens(tight.Descendants[0].Line())
	if tight.Budget.Used != wantUsed {
		t.Errorf("Budget.Used = %d, want %d (ref + neighbour header)", tight.Budget.Used, wantUsed)
	}
	if tight.Descendants[0].Excerpt != "" || tight.Budget.Degraded != 1 {
		t.Errorf("neighbour should be dropped when ref is truncated: excerpt=%q degraded=%d", tight.Descendants[0].Excerpt, tight.Budget.Degraded)
	}
	wantMarker := "[truncated to fit --budget 120; pass --budget 0 for full section]"
	if !strings.HasSuffix(tight.Ref.Excerpt, "\n"+wantMarker) {
		t.Errorf("Ref.Excerpt = %q, want suffix %q", tight.Ref.Excerpt, "\n"+wantMarker)
	}
	keptBody := strings.TrimSuffix(tight.Ref.Excerpt, "\n"+wantMarker)
	if !strings.HasPrefix(full.Ref.Excerpt, keptBody) {
		t.Errorf("truncated prefix %q is not a prefix of full excerpt", keptBody)
	}
	// Verify cut occurred at a whole line boundary.
	for _, line := range strings.Split(keptBody, "\n") {
		if line != longLines[0] {
			t.Errorf("partial line %q found; expected cut at line boundary", line)
		}
	}

	// Without explicit --section, <ref> is still dropped whole under a 1-token budget.
	noSection, err := Build(g, cfg, "0002", Options{Depth: 1, Budget: 1})
	if err != nil {
		t.Fatalf("Build noSection: %v", err)
	}
	if noSection.Ref.Excerpt != "" || noSection.Ref.Truncated {
		t.Errorf("without --section: excerpt=%q truncated=%v, want empty and false", noSection.Ref.Excerpt, noSection.Ref.Truncated)
	}
}

func TestApplyBudgetExplicitSectionTruncatesOverlongLineAtRuneBoundary(t *testing.T) {
	dir := t.TempDir()
	longJP := strings.Repeat("あ", 200) // single line of 200 multi-byte runes = 100 tokens
	doc := "---\ntitle: Long line\nstatus: accepted\ndate: 2026-09-01\n---\n\n# 0001\n\n## 決定\n\n" + longJP + "\n"
	if err := os.WriteFile(filepath.Join(dir, "0001-long.md"), []byte(doc), 0o600); err != nil {
		t.Fatalf("write doc: %v", err)
	}
	cfg := config.ADRPreset()
	cfg.Dir = dir
	docs, err := parse.Dir(dir, cfg)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	g := graph.Build(docs, cfg)
	// The header line carries the path; a long OS temp dir would spend the budget before the body.
	g.Nodes["0001"].Path = "0001-long.md"

	limit := 50
	b, err := Build(g, cfg, "0001", Options{Depth: 1, Section: "決定", Budget: limit})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if !b.Ref.Truncated {
		t.Fatal("Ref.Truncated = false, want true")
	}
	if b.Budget.Used > limit {
		t.Errorf("Budget.Used = %d, want <= %d", b.Budget.Used, limit)
	}
	if !utf8.ValidString(b.Ref.Excerpt) {
		t.Errorf("Ref.Excerpt is invalid UTF-8: %q", b.Ref.Excerpt)
	}
	wantMarker := "[truncated to fit --budget 50; pass --budget 0 for full section]"
	if !strings.HasSuffix(b.Ref.Excerpt, "\n"+wantMarker) {
		t.Errorf("Ref.Excerpt = %q, want suffix %q", b.Ref.Excerpt, "\n"+wantMarker)
	}
	prefix := strings.TrimSuffix(b.Ref.Excerpt, "\n"+wantMarker)
	if len(prefix) == 0 || !strings.HasPrefix(longJP, prefix) {
		t.Errorf("prefix %q should be a non-empty valid rune prefix of the line", prefix)
	}

	// Even an impossibly small budget keeps the marker and never drops <ref>.
	tiny, err := Build(g, cfg, "0001", Options{Depth: 1, Section: "決定", Budget: 1})
	if err != nil {
		t.Fatalf("Build tiny: %v", err)
	}
	if !tiny.Ref.Truncated || !strings.HasSuffix(tiny.Ref.Excerpt, "[truncated to fit --budget 1; pass --budget 0 for full section]") {
		t.Errorf("tiny brief = %+v, want truncated with marker", tiny.Ref)
	}
}

func TestApplyBudgetExplicitSectionIgnoresNeighbourHeadersWhenSizingRef(t *testing.T) {
	dir := t.TempDir()
	// 30 lines * 100 wide runes = 3000 runes = 6000 width units = 1500 tokens.
	lines := make([]string, 30)
	for i := range lines {
		lines[i] = strings.Repeat("決", 100)
	}
	refDoc := "---\ntitle: DocDag を規範文書向けプリセットで拡張する設計決定\nstatus: accepted\ndate: 2026-09-01\n---\n\n# 0001\n\n## 決定\n\n" +
		strings.Join(lines, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(dir, "0001-ref.md"), []byte(refDoc), 0o600); err != nil {
		t.Fatalf("write ref: %v", err)
	}
	const neighbourCount = 12
	for i := 2; i <= neighbourCount+1; i++ {
		id := filepath.Join(dir, fmt.Sprintf("%04d-neighbour.md", i))
		// ~40 tokens per header line so 12 neighbours cost ~480 tokens in headers alone.
		doc := "---\ntitle: 辺の合成に関する不変量と有効期間の射影規則を検査する長い日本語タイトルの記録\nstatus: accepted\ndate: 2026-09-02\ndepends-on:\n  - \"0001\"\n---\n\n# Neighbour\n\n## 決定\n\n隣接文書の決定本文。\n"
		if err := os.WriteFile(id, []byte(doc), 0o600); err != nil {
			t.Fatalf("write neighbour %d: %v", i, err)
		}
	}
	cfg := config.ADRPreset()
	cfg.Dir = dir
	docs, err := parse.Dir(dir, cfg)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	g := graph.Build(docs, cfg)

	full, err := Build(g, cfg, "0001", Options{Depth: 1, Section: "決定", Budget: 0})
	if err != nil {
		t.Fatalf("Build unbounded: %v", err)
	}
	if got := tokens(full.Ref.Excerpt); got < 1500 {
		t.Fatalf("full ref excerpt tokens = %d, want >= 1500", got)
	}

	b300, err := Build(g, cfg, "0001", Options{Depth: 1, Section: "決定", Budget: 300})
	if err != nil {
		t.Fatalf("Build budget 300: %v", err)
	}
	if !b300.Ref.Truncated {
		t.Fatal("budget 300: Ref.Truncated = false, want true")
	}
	if !strings.HasPrefix(b300.Ref.Excerpt, lines[0]) {
		t.Errorf("budget 300: Ref.Excerpt = %q, want Japanese prose before truncation marker", b300.Ref.Excerpt)
	}
	if refUsed := tokens(b300.Ref.Line()) + tokens(b300.Ref.Excerpt); refUsed > 300 {
		t.Errorf("budget 300: ref tokens = %d, want <= 300", refUsed)
	}
	if len(b300.Ancestors) != neighbourCount || b300.Budget.Degraded != neighbourCount {
		t.Errorf("budget 300: ancestors=%d degraded=%d, want %d neighbours with headers kept and excerpts dropped",
			len(b300.Ancestors), b300.Budget.Degraded, neighbourCount)
	}
	if b300.Budget.Used <= 300 {
		t.Errorf("budget 300: Budget.Used = %d, want > 300 because neighbour headers are still counted", b300.Budget.Used)
	}

	b400, err := Build(g, cfg, "0001", Options{Depth: 1, Section: "決定", Budget: 400})
	if err != nil {
		t.Fatalf("Build budget 400: %v", err)
	}
	if !b400.Ref.Truncated {
		t.Fatal("budget 400: Ref.Truncated = false, want true")
	}
	if len(b400.Ref.Excerpt) <= len(b300.Ref.Excerpt) {
		t.Errorf("budget 400 excerpt len (%d) <= budget 300 (%d), want allowance to scale with budget",
			len(b400.Ref.Excerpt), len(b300.Ref.Excerpt))
	}
	if refUsed := tokens(b400.Ref.Line()) + tokens(b400.Ref.Excerpt); refUsed > 400 {
		t.Errorf("budget 400: ref tokens = %d, want <= 400", refUsed)
	}
	if b400.Budget.Degraded != neighbourCount {
		t.Errorf("budget 400: degraded = %d, want %d", b400.Budget.Degraded, neighbourCount)
	}

	bDefault, err := Build(g, cfg, "0001", Options{Depth: 1, Section: "決定", Budget: DefaultBudget})
	if err != nil {
		t.Fatalf("Build default budget: %v", err)
	}
	if bDefault.Ref.Truncated {
		t.Errorf("default budget: Ref.Truncated = true, want 1500-token section returned whole")
	}
	if bDefault.Ref.Excerpt != full.Ref.Excerpt {
		t.Errorf("default budget: Ref.Excerpt was altered despite fitting in %d tokens", DefaultBudget)
	}
	if len(bDefault.Ancestors) != neighbourCount || bDefault.Budget.Degraded != neighbourCount {
		t.Errorf("default budget: ancestors=%d degraded=%d, want %d neighbours degraded",
			len(bDefault.Ancestors), bDefault.Budget.Degraded, neighbourCount)
	}
	for _, n := range bDefault.Ancestors {
		if n.Excerpt != "" {
			t.Errorf("default budget: neighbour %s kept excerpt %q, want dropped", n.ID, n.Excerpt)
		}
	}
	if bDefault.Budget.Used <= DefaultBudget {
		t.Errorf("default budget: Budget.Used = %d, want > %d when neighbour headers push total over limit",
			bDefault.Budget.Used, DefaultBudget)
	}
}
