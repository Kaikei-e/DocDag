package parse

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Kaikei-e/DocDag/config"
)

// testFixture resolves a fixture scenario: tests run with the package directory
// as the working directory, and the fixtures live at the repository root.
func testFixture(t *testing.T, name string) string {
	t.Helper()
	dir := filepath.Join("..", "..", "testdata", "fixtures", name)
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("fixture %s: %v", name, err)
	}
	return dir
}

func testFixtureFile(t *testing.T, scenario, name string) string {
	t.Helper()
	path := filepath.Join(testFixture(t, scenario), name)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("fixture file %s: %v", path, err)
	}
	return path
}

func testWriteDocs(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatalf("mkdir for %s: %v", name, err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	return dir
}

func testDoc(fm map[string]any) *Document {
	return &Document{
		Path:           "0002-a-decision.md",
		Name:           "0002-a-decision.md",
		ID:             "0002",
		Frontmatter:    fm,
		HasFrontmatter: fm != nil,
		MatchesPattern: true,
	}
}

func testNames(docs []*Document) []string {
	out := make([]string, 0, len(docs))
	for _, d := range docs {
		out = append(out, d.Name)
	}
	return out
}

func testIDs(docs []*Document) []string {
	out := make([]string, 0, len(docs))
	for _, d := range docs {
		out = append(out, d.ID.String())
	}
	return out
}

func TestSplitFrontmatter(t *testing.T) {
	tests := []struct {
		name        string
		src         string
		frontmatter string
		body        string
		ok          bool
	}{
		{
			name:        "a leading delimited block is the frontmatter",
			src:         "---\ntitle: A decision\nstatus: accepted\n---\n\n# A decision\n",
			frontmatter: "title: A decision\nstatus: accepted\n",
			body:        "\n# A decision\n",
			ok:          true,
		},
		{
			name:        "an empty block is still a block",
			src:         "---\n---\n# A decision\n",
			frontmatter: "",
			body:        "# A decision\n",
			ok:          true,
		},
		{
			name:        "a closing delimiter at end of file leaves an empty body",
			src:         "---\ntitle: A decision\n---",
			frontmatter: "title: A decision\n",
			body:        "",
			ok:          true,
		},
		{
			name:        "the first closing delimiter wins and the rest is body",
			src:         "---\ntitle: A decision\n---\n\nintro\n\n---\n\nmore\n",
			frontmatter: "title: A decision\n",
			body:        "\nintro\n\n---\n\nmore\n",
			ok:          true,
		},
		{
			name: "a file without a leading delimiter is all body",
			src:  "# A decision\n\nProse.\n",
			body: "# A decision\n\nProse.\n",
		},
		{
			name: "a delimiter after the first line does not open a block",
			src:  "\n---\ntitle: A decision\n---\n",
			body: "\n---\ntitle: A decision\n---\n",
		},
		{
			name: "an unterminated block is not frontmatter",
			src:  "---\ntitle: A decision\n\n# A decision\n",
			body: "---\ntitle: A decision\n\n# A decision\n",
		},
		{
			name: "a longer dash run is not a delimiter",
			src:  "----\ntitle: A decision\n----\n",
			body: "----\ntitle: A decision\n----\n",
		},
		{
			name: "an empty file has neither",
			src:  "",
			body: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			frontmatter, body, ok := SplitFrontmatter([]byte(tt.src))

			if ok != tt.ok {
				t.Fatalf("ok = %v, want %v", ok, tt.ok)
			}
			if string(frontmatter) != tt.frontmatter {
				t.Errorf("frontmatter = %q, want %q", frontmatter, tt.frontmatter)
			}
			if string(body) != tt.body {
				t.Errorf("body = %q, want %q", body, tt.body)
			}
		})
	}
}

func TestUnmarshalFrontmatter(t *testing.T) {
	t.Run("recognized keys decode as scalars", func(t *testing.T) {
		got, err := UnmarshalFrontmatter([]byte("title: A decision\nstatus: accepted\ndate: 2025-03-08\n"))
		if err != nil {
			t.Fatalf("UnmarshalFrontmatter: %v", err)
		}
		for key, want := range map[string]any{
			"title":  "A decision",
			"status": "accepted",
			"date":   "2025-03-08",
		} {
			if got[key] != want {
				t.Errorf("%s = %#v, want %#v", key, got[key], want)
			}
		}
	})

	t.Run("unknown keys are kept", func(t *testing.T) {
		got, err := UnmarshalFrontmatter([]byte("title: A decision\nowner: platform\n"))
		if err != nil {
			t.Fatalf("UnmarshalFrontmatter: %v", err)
		}
		if got["owner"] != "platform" {
			t.Fatalf("owner = %#v, want platform (other repositories carry extra fields)", got["owner"])
		}
	})

	t.Run("a list value decodes as a list", func(t *testing.T) {
		got, err := UnmarshalFrontmatter([]byte("supersedes:\n  - 0001\n  - ADR-2\n"))
		if err != nil {
			t.Fatalf("UnmarshalFrontmatter: %v", err)
		}
		list, ok := got["supersedes"].([]any)
		if !ok {
			t.Fatalf("supersedes = %#v, want a list", got["supersedes"])
		}
		if len(list) != 2 {
			t.Fatalf("supersedes = %#v, want two entries", list)
		}
	})

	t.Run("an empty block decodes to nothing", func(t *testing.T) {
		got, err := UnmarshalFrontmatter(nil)
		if err != nil {
			t.Fatalf("UnmarshalFrontmatter: %v", err)
		}
		if len(got) != 0 {
			t.Fatalf("frontmatter = %#v, want none", got)
		}
	})

	failures := []struct {
		name string
		src  string
	}{
		{name: "a reserved character is a decode failure", src: "title: `X-Api-Version` selects the contract\nstatus: proposed\n"},
		{name: "a tab indent is a decode failure", src: "title: A decision\n\tstatus: proposed\n"},
		{name: "an unterminated sequence is a decode failure", src: "supersedes: [0001\n"},
		{name: "a duplicate key is a decode failure", src: "status: proposed\nstatus: accepted\n"},
		{name: "a scalar document is not a mapping", src: "just a string\n"},
	}
	for _, tt := range failures {
		t.Run(tt.name, func(t *testing.T) {
			got, err := UnmarshalFrontmatter([]byte(tt.src))

			if err == nil {
				t.Fatalf("UnmarshalFrontmatter = %#v, want an error (strict YAML only)", got)
			}
			if len(got) != 0 {
				t.Errorf("frontmatter = %#v, want none on failure", got)
			}
		})
	}
}

func TestAttr(t *testing.T) {
	fm := map[string]any{
		"title":      "A decision",
		"status":     "accepted",
		"id":         uint64(7),
		"draft":      true,
		"ratio":      1.5,
		"empty":      "",
		"absent":     nil,
		"supersedes": []any{"0001"},
		"nested":     map[string]any{"k": "v"},
	}
	tests := []struct {
		name string
		fm   map[string]any
		key  string
		want string
		ok   bool
	}{
		{name: "a string value", fm: fm, key: "title", want: "A decision", ok: true},
		{name: "an integer scalar becomes its digits", fm: fm, key: "id", want: "7", ok: true},
		{name: "a boolean scalar becomes its literal", fm: fm, key: "draft", want: "true", ok: true},
		{name: "an empty string is still a value", fm: fm, key: "empty", want: "", ok: true},
		{name: "a missing key has no value", fm: fm, key: "owner"},
		{name: "an explicit null has no value", fm: fm, key: "absent"},
		{name: "a list is not a scalar", fm: fm, key: "supersedes"},
		{name: "a mapping is not a scalar", fm: fm, key: "nested"},
		{name: "a nil frontmatter has no values", fm: nil, key: "title"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := Attr(tt.fm, tt.key)

			if ok != tt.ok {
				t.Fatalf("ok = %v, want %v", ok, tt.ok)
			}
			if got != tt.want {
				t.Errorf("Attr(%q) = %q, want %q", tt.key, got, tt.want)
			}
		})
	}

	t.Run("a float scalar keeps its written form", func(t *testing.T) {
		got, ok := Attr(fm, "ratio")
		if !ok {
			t.Fatal("ratio has no value, want one")
		}
		if got != "1.5" {
			t.Fatalf("ratio = %q, want 1.5", got)
		}
	})
}

func TestRefs(t *testing.T) {
	tests := []struct {
		name string
		fm   map[string]any
		key  string
		want []string
	}{
		{
			name: "a list of references",
			fm:   map[string]any{"supersedes": []any{"0001", "ADR-2"}},
			key:  "supersedes",
			want: []string{"0001", "ADR-2"},
		},
		{
			name: "a scalar is a single-element list",
			fm:   map[string]any{"supersedes": "0001"},
			key:  "supersedes",
			want: []string{"0001"},
		},
		{
			name: "numeric references are stringified without padding",
			fm:   map[string]any{"supersedes": []any{uint64(2), uint64(13)}},
			key:  "supersedes",
			want: []string{"2", "13"},
		},
		{
			name: "a numeric scalar is a single-element list",
			fm:   map[string]any{"supersedes": uint64(2)},
			key:  "supersedes",
			want: []string{"2"},
		},
		{
			name: "surrounding whitespace is trimmed",
			fm:   map[string]any{"supersedes": []any{"  0001  "}},
			key:  "supersedes",
			want: []string{"0001"},
		},
		{
			name: "blank entries are dropped",
			fm:   map[string]any{"supersedes": []any{"0001", "", "   "}},
			key:  "supersedes",
			want: []string{"0001"},
		},
		{
			name: "entries that are not scalars are dropped",
			fm:   map[string]any{"supersedes": []any{"0001", []any{"0002"}, map[string]any{"k": "v"}}},
			key:  "supersedes",
			want: []string{"0001"},
		},
		{
			name: "an empty list has no references",
			fm:   map[string]any{"supersedes": []any{}},
			key:  "supersedes",
		},
		{
			name: "a missing key has no references",
			fm:   map[string]any{"status": "accepted"},
			key:  "supersedes",
		},
		{
			name: "a nil frontmatter has no references",
			key:  "supersedes",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got, _ := Refs(tt.fm, tt.key); !slices.Equal(got, tt.want) {
				t.Fatalf("Refs(%q) = %#v, want %#v", tt.key, got, tt.want)
			}
		})
	}
}

func TestFile(t *testing.T) {
	cfg := config.ADRPreset()

	t.Run("a fixture document parses into everything the graph needs", func(t *testing.T) {
		path := testFixtureFile(t, "ok-basic", "000004.md")

		doc, err := File(path, cfg)
		if err != nil {
			t.Fatalf("File: %v", err)
		}
		if doc.Path != path {
			t.Errorf("path = %q, want %q", doc.Path, path)
		}
		if doc.Name != "000004.md" {
			t.Errorf("name = %q, want 000004.md", doc.Name)
		}
		if doc.ID != "0004" {
			t.Errorf("id = %q, want 0004 (the configured width is 4)", doc.ID)
		}
		if !doc.HasFrontmatter || !doc.MatchesPattern {
			t.Errorf("hasFrontmatter = %v, matchesPattern = %v, want both true", doc.HasFrontmatter, doc.MatchesPattern)
		}
		if doc.Err != nil {
			t.Errorf("err = %v, want none", doc.Err)
		}
		for key, want := range map[string]string{
			"title":  "Schedule feed polling from the ingestion queue",
			"status": "accepted",
			"date":   "2025-03-08",
		} {
			got, ok := Attr(doc.Frontmatter, key)
			if !ok || got != want {
				t.Errorf("attr %s = %q (ok=%v), want %q", key, got, ok, want)
			}
		}
		if got, _ := Refs(doc.Frontmatter, "supersedes"); !slices.Equal(got, []string{"000002"}) {
			t.Errorf("supersedes = %#v, want the reference as written, zeros and all", got)
		}
		if got, _ := Refs(doc.Frontmatter, "depends-on"); !slices.Equal(got, []string{"000003"}) {
			t.Errorf("depends-on = %#v, want the reference as written, zeros and all", got)
		}
		if !strings.HasPrefix(doc.Body, "\n# Schedule feed polling from the ingestion queue\n") {
			t.Errorf("body = %q, want it to start after the frontmatter block", doc.Body)
		}
		if strings.Contains(doc.Body, "status: accepted") {
			t.Errorf("body = %q, want the frontmatter excluded", doc.Body)
		}
	})

	t.Run("the identifier follows the configured width", func(t *testing.T) {
		wide := config.ADRPreset()
		wide.IDWidth = 6

		doc, err := File(testFixtureFile(t, "ok-basic", "000004.md"), wide)
		if err != nil {
			t.Fatalf("File: %v", err)
		}
		if doc.ID != "000004" {
			t.Fatalf("id = %q, want 000004", doc.ID)
		}
	})

	t.Run("a MADR status string survives as an attribute", func(t *testing.T) {
		doc, err := File(testFixtureFile(t, "ok-madr", "0002-store-thumbnails-on-the-local-disk.md"), cfg)
		if err != nil {
			t.Fatalf("File: %v", err)
		}
		got, ok := Attr(doc.Frontmatter, "status")
		if !ok || got != "superseded by 0003" {
			t.Fatalf("status = %q (ok=%v), want %q", got, ok, "superseded by 0003")
		}
	})

	t.Run("undecodable frontmatter is recorded on the document, not returned", func(t *testing.T) {
		doc, err := File(testFixtureFile(t, "invalid-yaml", "0002-negotiate-api-versions-by-header.md"), cfg)
		if err != nil {
			t.Fatalf("File: %v, want the failure on the document so later checks still run", err)
		}
		if doc.Err == nil {
			t.Fatal("doc.Err is nil, want the decode failure recorded")
		}
		if doc.ID != "0002" {
			t.Errorf("id = %q, want 0002 (the file is still a node)", doc.ID)
		}
		if !doc.HasFrontmatter {
			t.Error("hasFrontmatter = false, want true (the block is present, only its content is broken)")
		}
		if len(doc.Frontmatter) != 0 {
			t.Errorf("frontmatter = %#v, want none", doc.Frontmatter)
		}
		if !strings.Contains(doc.Body, "# Negotiate API versions by header") {
			t.Errorf("body = %q, want the body kept", doc.Body)
		}
	})

	t.Run("a managed filename without frontmatter keeps its body", func(t *testing.T) {
		body := "# No frontmatter here\n\nProse only.\n"
		dir := testWriteDocs(t, map[string]string{"0007-no-frontmatter.md": body})

		doc, err := File(filepath.Join(dir, "0007-no-frontmatter.md"), cfg)
		if err != nil {
			t.Fatalf("File: %v", err)
		}
		if doc.HasFrontmatter {
			t.Error("hasFrontmatter = true, want false")
		}
		if !doc.MatchesPattern {
			t.Error("matchesPattern = false, want true (this is the missing-frontmatter warning path)")
		}
		if doc.ID != "0007" {
			t.Errorf("id = %q, want 0007", doc.ID)
		}
		if doc.Body != body {
			t.Errorf("body = %q, want the whole file", doc.Body)
		}
		if doc.Err != nil {
			t.Errorf("err = %v, want none", doc.Err)
		}
	})

	t.Run("an unmanaged filename carries no identity", func(t *testing.T) {
		dir := testWriteDocs(t, map[string]string{"notes.md": "# Notes\n"})

		doc, err := File(filepath.Join(dir, "notes.md"), cfg)
		if err != nil {
			t.Fatalf("File: %v", err)
		}
		if doc.MatchesPattern {
			t.Error("matchesPattern = true, want false")
		}
		if doc.ID != "" {
			t.Errorf("id = %q, want none", doc.ID)
		}
	})

	t.Run("a missing file is an error", func(t *testing.T) {
		doc, err := File(filepath.Join(t.TempDir(), "absent.md"), cfg)

		if err == nil {
			t.Fatalf("File = %+v, want an error", doc)
		}
		if !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("err = %v, want it to wrap fs.ErrNotExist", err)
		}
	})
}

func TestDir(t *testing.T) {
	cfg := config.ADRPreset()

	t.Run("every managed document comes back in name order", func(t *testing.T) {
		docs, err := Dir(testFixture(t, "ok-basic"), cfg)
		if err != nil {
			t.Fatalf("Dir: %v", err)
		}
		wantNames := []string{"000001.md", "000002.md", "000003.md", "000004.md", "000005.md", "000006.md"}
		if got := testNames(docs); !slices.Equal(got, wantNames) {
			t.Fatalf("names = %v, want %v", got, wantNames)
		}
		wantIDs := []string{"0001", "0002", "0003", "0004", "0005", "0006"}
		if got := testIDs(docs); !slices.Equal(got, wantIDs) {
			t.Fatalf("ids = %v, want %v", got, wantIDs)
		}
	})

	t.Run("an undecodable document does not stop the directory", func(t *testing.T) {
		docs, err := Dir(testFixture(t, "invalid-yaml"), cfg)
		if err != nil {
			t.Fatalf("Dir: %v", err)
		}
		if len(docs) != 2 {
			t.Fatalf("documents = %v, want both files", testNames(docs))
		}
		if docs[0].Err != nil {
			t.Errorf("%s err = %v, want none", docs[0].Name, docs[0].Err)
		}
		if docs[1].Err == nil {
			t.Errorf("%s err = nil, want the decode failure", docs[1].Name)
		}
	})

	t.Run("files that are neither frontmatter-bearing nor managed names are skipped", func(t *testing.T) {
		dir := testWriteDocs(t, map[string]string{
			"0001-keep-this.md":      "---\nstatus: accepted\n---\n\n# Keep this\n",
			"0002-no-frontmatter.md": "# No frontmatter\n",
			"_notes.md":              "# Loose notes\n",
			"0003-not-markdown.txt":  "---\nstatus: accepted\n---\n",
			"docdag.yaml":            "id_width: 4\n",
		})

		docs, err := Dir(dir, cfg)
		if err != nil {
			t.Fatalf("Dir: %v", err)
		}
		want := []string{"0001-keep-this.md", "0002-no-frontmatter.md"}
		if got := testNames(docs); !slices.Equal(got, want) {
			t.Fatalf("names = %v, want %v", got, want)
		}
	})

	t.Run("unmanaged markdown files are recorded while exempt files are skipped", func(t *testing.T) {
		testCfg := cfg
		testCfg.Template = "template.md"
		dir := testWriteDocs(t, map[string]string{
			"0001-keep.md": "---\nstatus: accepted\n---\n",
			"ADR-1.md":     "# Loose ADR\n",
			"template.md":  "# Template\n",
			"README.md":    "# Readme\n",
			"index.md":     "# Index\n",
			"_draft.md":    "# Hidden draft\n",
			".notes.md":    "# Dot note\n",
		})

		docs, err := Dir(dir, testCfg)
		if err != nil {
			t.Fatalf("Dir: %v", err)
		}
		wantNames := []string{"0001-keep.md"}
		if got := testNames(docs); !slices.Equal(got, wantNames) {
			t.Fatalf("names = %v, want %v", got, wantNames)
		}
		unmanaged := Unmanaged(dir, testCfg)
		wantUnmanaged := []string{filepath.Join(dir, "ADR-1.md")}
		if !slices.Equal(unmanaged, wantUnmanaged) {
			t.Fatalf("unmanaged = %v, want %v", unmanaged, wantUnmanaged)
		}
	})

	t.Run("template.md is exempt by default even when template is not configured", func(t *testing.T) {
		testCfg := cfg
		testCfg.Template = ""
		dir := testWriteDocs(t, map[string]string{
			"0001-keep.md": "---\nstatus: accepted\n---\n",
			"ADR-1.md":     "# Loose ADR\n",
			"template.md":  "# Lowercase template\n",
			"Template.md":  "# Capitalized template\n",
		})

		docs, err := Dir(dir, testCfg)
		if err != nil {
			t.Fatalf("Dir: %v", err)
		}
		if got := testNames(docs); !slices.Equal(got, []string{"0001-keep.md"}) {
			t.Fatalf("names = %v, want [0001-keep.md]", got)
		}
		unmanaged := Unmanaged(dir, testCfg)
		wantUnmanaged := []string{filepath.Join(dir, "ADR-1.md")}
		if !slices.Equal(unmanaged, wantUnmanaged) {
			t.Fatalf("unmanaged = %v, want %v", unmanaged, wantUnmanaged)
		}
	})

	t.Run("a file whose name carries no identifier is not a managed document", func(t *testing.T) {
		dir := testWriteDocs(t, map[string]string{
			"README.md":         "---\ntitle: Index of decisions\n---\n\n# Index\n",
			"0001-keep-this.md": "---\nstatus: accepted\n---\n\n# Keep this\n",
		})

		docs, err := Dir(dir, cfg)
		if err != nil {
			t.Fatalf("Dir: %v", err)
		}
		if got := testNames(docs); !slices.Equal(got, []string{"0001-keep-this.md"}) {
			t.Fatalf("names = %v, want only the identified document", got)
		}
	})

	t.Run("subdirectories are not descended", func(t *testing.T) {
		dir := testWriteDocs(t, map[string]string{
			"0001-keep-this.md":        "---\nstatus: accepted\n---\n\n# Keep this\n",
			"archive/0002-archived.md": "---\nstatus: rejected\n---\n\n# Archived\n",
		})

		docs, err := Dir(dir, cfg)
		if err != nil {
			t.Fatalf("Dir: %v", err)
		}
		if got := testNames(docs); !slices.Equal(got, []string{"0001-keep-this.md"}) {
			t.Fatalf("names = %v, want only the top-level document", got)
		}
	})

	t.Run("an empty directory yields no documents", func(t *testing.T) {
		docs, err := Dir(t.TempDir(), cfg)
		if err != nil {
			t.Fatalf("Dir: %v", err)
		}
		if len(docs) != 0 {
			t.Fatalf("documents = %v, want none", testNames(docs))
		}
	})

	t.Run("a missing directory is an error", func(t *testing.T) {
		docs, err := Dir(filepath.Join(t.TempDir(), "absent"), cfg)

		if err == nil {
			t.Fatalf("Dir = %v, want an error", testNames(docs))
		}
		if !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("err = %v, want it to wrap fs.ErrNotExist", err)
		}
	})

	t.Run("a filename that does not match the pattern is not a managed document", func(t *testing.T) {
		dir := testWriteDocs(t, map[string]string{
			"0001-keep-this.md": "---\nstatus: accepted\n---\n\n# Keep this\n",
			"template-v2.md":    "---\nstatus: proposed\n---\n\n# Template\n",
			"notes-2024.md":     "---\nstatus: accepted\n---\n\n# Notes\n",
		})

		docs, err := Dir(dir, cfg)
		if err != nil {
			t.Fatalf("Dir: %v", err)
		}
		if got := testNames(docs); !slices.Equal(got, []string{"0001-keep-this.md"}) {
			t.Fatalf("names = %v, want only the document whose name matches the pattern", got)
		}
	})
}

// testBOM is the byte order mark a Windows editor may write in front of the
// opening delimiter.
var testBOM = string([]byte{0xEF, 0xBB, 0xBF})

func TestFrontmatterSpan(t *testing.T) {
	tests := []struct {
		name  string
		src   string
		block string
		body  string
	}{
		{
			name:  "unix line endings",
			src:   "---\ntitle: Unix\n---\n\n# Unix\n",
			block: "title: Unix\n",
			body:  "\n# Unix\n",
		},
		{
			name:  "windows line endings",
			src:   "---\r\ntitle: Windows\r\n---\r\n\r\n# Windows\r\n",
			block: "title: Windows\r\n",
			body:  "\r\n# Windows\r\n",
		},
		{
			name:  "a byte order mark in front of the delimiter",
			src:   testBOM + "---\ntitle: Marked\n---\n\n# Marked\n",
			block: "title: Marked\n",
			body:  "\n# Marked\n",
		},
		{
			name:  "an empty block",
			src:   "---\n---\nBody only\n",
			block: "",
			body:  "Body only\n",
		},
		{
			name:  "a closing delimiter without a trailing newline",
			src:   "---\ntitle: Terse\n---",
			block: "title: Terse\n",
			body:  "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			start, end, ok := FrontmatterSpan([]byte(tt.src))
			if !ok {
				t.Fatalf("FrontmatterSpan(%q) reported no block", tt.src)
			}
			if got := tt.src[start:end]; got != tt.block {
				t.Errorf("block = %q, want %q", got, tt.block)
			}
			frontmatter, body, ok := SplitFrontmatter([]byte(tt.src))
			if !ok {
				t.Fatalf("SplitFrontmatter(%q) reported no block", tt.src)
			}
			if string(frontmatter) != tt.block {
				t.Errorf("frontmatter = %q, want %q", frontmatter, tt.block)
			}
			if string(body) != tt.body {
				t.Errorf("body = %q, want %q", body, tt.body)
			}
		})
	}

	t.Run("a document without a block reports none", func(t *testing.T) {
		for _, src := range []string{"# No frontmatter\n", "---\ntitle: Unterminated\n", "", "---\n"} {
			if _, _, ok := FrontmatterSpan([]byte(src)); ok {
				t.Errorf("FrontmatterSpan(%q) reported a block", src)
			}
		}
	})
}

func TestFileParsesAWindowsAuthoredDocument(t *testing.T) {
	cfg := config.ADRPreset()
	dir := testWriteDocs(t, map[string]string{
		"0002-ship-logs.md": "---\r\ntitle: Ship logs\r\nstatus: accepted\r\nsupersedes:\r\n  - \"0001\"\r\n---\r\n\r\n# Ship logs\r\n",
	})

	doc, err := File(filepath.Join(dir, "0002-ship-logs.md"), cfg)
	if err != nil {
		t.Fatalf("File: %v", err)
	}
	if !doc.HasFrontmatter {
		t.Fatal("hasFrontmatter = false, want true: CRLF is a line ending, not a missing block")
	}
	if doc.Err != nil {
		t.Fatalf("err = %v, want none", doc.Err)
	}
	for key, want := range map[string]string{"title": "Ship logs", "status": "accepted"} {
		if got, ok := Attr(doc.Frontmatter, key); !ok || got != want {
			t.Errorf("attr %s = %q (ok=%v), want %q", key, got, ok, want)
		}
	}
	refs, invalid := Refs(doc.Frontmatter, "supersedes")
	if !slices.Equal(refs, []string{"0001"}) {
		t.Errorf("supersedes = %#v, want the declared reference", refs)
	}
	if len(invalid) != 0 {
		t.Errorf("invalid = %#v, want none", invalid)
	}
}

func TestRefsReportsEntriesThatAreNotReferences(t *testing.T) {
	// An unquoted Obsidian wikilink decodes as a nested sequence, and a mapping
	// value is just as wrong: a tool for finding missing links must not drop a
	// malformed reference without saying so.
	fm := map[string]any{"supersedes": []any{"0001", []any{uint64(2)}, map[string]any{"k": "v"}}}

	refs, invalid := Refs(fm, "supersedes")

	if !slices.Equal(refs, []string{"0001"}) {
		t.Errorf("refs = %#v, want only the scalar entry", refs)
	}
	if len(invalid) != 2 {
		t.Fatalf("invalid = %#v, want both malformed entries", invalid)
	}
	for _, entry := range invalid {
		if strings.TrimSpace(entry) == "" {
			t.Errorf("invalid entry = %q, want a rendering of the offending value", entry)
		}
	}
}

func TestFileRecordsFrontmatterPositions(t *testing.T) {
	cfg := config.ADRPreset()
	tests := []struct {
		name     string
		content  string
		wantKeys map[string]int
	}{
		{
			name:     "unix line endings",
			content:  "---\ntitle: A decision\nstatus: accepted\nsupersedes:\n  - 0001\ndate: 2025-01-01\n---\n\n# A decision\n",
			wantKeys: map[string]int{"title": 2, "status": 3, "supersedes": 4, "date": 6},
		},
		{
			name:     "windows line endings",
			content:  "---\r\ntitle: A decision\r\nstatus: accepted\r\nsupersedes:\r\n  - 0001\r\ndate: 2025-01-01\r\n---\r\n\r\n# A decision\r\n",
			wantKeys: map[string]int{"title": 2, "status": 3, "supersedes": 4, "date": 6},
		},
		{
			name:     "a byte order mark does not shift the block",
			content:  "\xef\xbb\xbf---\ntitle: A decision\nstatus: accepted\n---\n\n# A decision\n",
			wantKeys: map[string]int{"title": 2, "status": 3},
		},
		{
			name:     "a comment and a blank line inside the block are counted",
			content:  "---\n# a note\n\ntitle: A decision\n\nstatus: accepted\n---\n\n# A decision\n",
			wantKeys: map[string]int{"title": 4, "status": 6},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := testWriteDocs(t, map[string]string{"0001-a-decision.md": tt.content})

			doc, err := File(filepath.Join(dir, "0001-a-decision.md"), cfg)
			if err != nil {
				t.Fatalf("File: %v", err)
			}
			if doc.FrontmatterLine != 1 {
				t.Errorf("frontmatterLine = %d, want 1", doc.FrontmatterLine)
			}
			for key, want := range tt.wantKeys {
				if got := doc.KeyLines[key]; got != want {
					t.Errorf("keyLines[%s] = %d, want %d (all lines: %v)", key, got, want, doc.KeyLines)
				}
			}
			if len(doc.KeyLines) != len(tt.wantKeys) {
				t.Errorf("keyLines = %v, want exactly %v", doc.KeyLines, tt.wantKeys)
			}
		})
	}
}

func TestFileRecordsWhereTheBodyStarts(t *testing.T) {
	cfg := config.ADRPreset()
	tests := []struct {
		name    string
		content string
		want    int
	}{
		{
			name:    "the line after the closing delimiter",
			content: "---\ntitle: A decision\nstatus: accepted\n---\n\n# A decision\n",
			want:    5,
		},
		{
			name:    "windows line endings",
			content: "---\r\ntitle: A decision\r\nstatus: accepted\r\n---\r\n\r\n# A decision\r\n",
			want:    5,
		},
		{
			name:    "a byte order mark does not shift the body",
			content: "\xef\xbb\xbf---\ntitle: A decision\nstatus: accepted\n---\n# A decision\n",
			want:    5,
		},
		{
			name:    "a file without frontmatter is all body",
			content: "# Bare\n",
			want:    1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := testWriteDocs(t, map[string]string{"0001-a-decision.md": tt.content})

			doc, err := File(filepath.Join(dir, "0001-a-decision.md"), cfg)
			if err != nil {
				t.Fatalf("File: %v", err)
			}
			if doc.BodyLine != tt.want {
				t.Errorf("bodyLine = %d, want %d", doc.BodyLine, tt.want)
			}
		})
	}
}

func TestFileWithoutFrontmatterHasNoPositions(t *testing.T) {
	dir := testWriteDocs(t, map[string]string{"0001-bare.md": "# Bare\n"})

	doc, err := File(filepath.Join(dir, "0001-bare.md"), config.ADRPreset())
	if err != nil {
		t.Fatalf("File: %v", err)
	}
	if doc.FrontmatterLine != 0 {
		t.Errorf("frontmatterLine = %d, want 0", doc.FrontmatterLine)
	}
	if len(doc.KeyLines) != 0 {
		t.Errorf("keyLines = %v, want none", doc.KeyLines)
	}
}

func TestFileLocatesADecodeFailureInTheFile(t *testing.T) {
	doc, err := File(testFixtureFile(t, "invalid-yaml", "0002-negotiate-api-versions-by-header.md"), config.ADRPreset())
	if err != nil {
		t.Fatalf("File: %v", err)
	}

	var fe *FrontmatterError
	if !errors.As(doc.Err, &fe) {
		t.Fatalf("doc.Err = %v (%T), want a *FrontmatterError", doc.Err, doc.Err)
	}
	if fe.Line != 2 {
		t.Errorf("line = %d, want 2: the offending key sits on the second line of the file", fe.Line)
	}
	if fe.Column < 1 {
		t.Errorf("column = %d, want a 1-based column", fe.Column)
	}
	if strings.ContainsAny(fe.Message, "\n\r") {
		t.Errorf("message = %q, want one line without the source excerpt", fe.Message)
	}
	if strings.Contains(fe.Message, "[") {
		t.Errorf("message = %q, want the position carried by the fields, not the text", fe.Message)
	}
}

func TestUnmarshalFrontmatterReportsTheBlockRelativePosition(t *testing.T) {
	const block = "title: A decision\nstatus: accepted\n  bogus: 1\n"
	dir := testWriteDocs(t, map[string]string{"0001-a-decision.md": Delimiter + "\n" + block + Delimiter + "\n"})

	_, err := UnmarshalFrontmatter([]byte(block))
	var relative *FrontmatterError
	if !errors.As(err, &relative) {
		t.Fatalf("err = %v (%T), want a *FrontmatterError", err, err)
	}
	if relative.Line < 1 || relative.Line > 3 {
		t.Fatalf("line = %d, want a line inside the block", relative.Line)
	}
	if relative.Error() == "" {
		t.Error("Error() is empty, want a diagnostic")
	}

	doc, err := File(filepath.Join(dir, "0001-a-decision.md"), config.ADRPreset())
	if err != nil {
		t.Fatalf("File: %v", err)
	}
	var absolute *FrontmatterError
	if !errors.As(doc.Err, &absolute) {
		t.Fatalf("doc.Err = %v (%T), want a *FrontmatterError", doc.Err, doc.Err)
	}
	if absolute.Line != relative.Line+1 {
		t.Errorf("file line = %d, block line = %d: want the block line offset by the delimiter", absolute.Line, relative.Line)
	}
	if absolute.Column != relative.Column {
		t.Errorf("column = %d, want the block column %d unchanged", absolute.Column, relative.Column)
	}
}

func TestFileOffsetsThePositionADecodeFailureEmbeds(t *testing.T) {
	dir := testWriteDocs(t, map[string]string{
		"0001-a-decision.md": Delimiter + "\ntitle: A decision\nstatus: accepted\ntitle: Again\n" + Delimiter + "\n",
	})

	doc, err := File(filepath.Join(dir, "0001-a-decision.md"), config.ADRPreset())
	if err != nil {
		t.Fatalf("File: %v", err)
	}
	var fe *FrontmatterError
	if !errors.As(doc.Err, &fe) {
		t.Fatalf("doc.Err = %v (%T), want a *FrontmatterError", doc.Err, doc.Err)
	}
	if fe.Line != 4 {
		t.Errorf("line = %d, want the file line the duplicate key sits on", fe.Line)
	}
	if !strings.Contains(fe.Message, "[2:1]") {
		t.Errorf("message = %q, want the position it embeds counted from the file, not from the block", fe.Message)
	}
}

func TestLocalize(t *testing.T) {
	// A rooted path with no volume is not absolute on Windows; borrow the temp dir's.
	root := filepath.VolumeName(os.TempDir()) + string(filepath.Separator)
	base := filepath.Join(root, "repo", "root")
	tests := []struct {
		name string
		path string
		want string
	}{
		{
			name: "a document under the base becomes relative with forward slashes",
			path: filepath.Join(base, "docs", "adr", "0001-a.md"),
			want: "docs/adr/0001-a.md",
		},
		{
			name: "a document outside the base keeps its absolute path",
			path: filepath.Join(root, "elsewhere", "0001-a.md"),
			want: filepath.ToSlash(filepath.Join(root, "elsewhere", "0001-a.md")),
		},
		{
			name: "an already relative path only loses its separators",
			path: filepath.Join("..", "..", "testdata", "0001-a.md"),
			want: "../../testdata/0001-a.md",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			docs := []*Document{{Path: tt.path}}

			Localize(docs, base)

			if docs[0].Path != tt.want {
				t.Fatalf("path = %q, want %q", docs[0].Path, tt.want)
			}
		})
	}
}

func TestRefEntries(t *testing.T) {
	tests := []struct {
		name string
		fm   map[string]any
		key  string
		want []RefEntry
		bad  []string
	}{
		{
			name: "a list of plain references carries no attributes",
			fm:   map[string]any{"supersedes": []any{"0001", "ADR-2"}},
			key:  "supersedes",
			want: []RefEntry{{Ref: "0001"}, {Ref: "ADR-2"}},
		},
		{
			name: "a mapping naming a ref is an attributed reference",
			fm: map[string]any{"supersedes": []any{
				map[string]any{"ref": "0001", "reason": "conflict"},
			}},
			key:  "supersedes",
			want: []RefEntry{{Ref: "0001", Attrs: map[string]any{"reason": "conflict"}}},
		},
		{
			name: "a list mixes plain and attributed references",
			fm: map[string]any{"supersedes": []any{
				"0001",
				map[string]any{"ref": "0002", "reason": "vocabulary"},
			}},
			key: "supersedes",
			want: []RefEntry{
				{Ref: "0001"},
				{Ref: "0002", Attrs: map[string]any{"reason": "vocabulary"}},
			},
		},
		{
			name: "attribute values keep the type YAML decoded them as",
			fm: map[string]any{"measures": []any{
				map[string]any{"ref": "0001", "agreement": 0.92, "model": "haiku", "expires": "2026-01-01"},
			}},
			key: "measures",
			want: []RefEntry{{Ref: "0001", Attrs: map[string]any{
				"agreement": 0.92, "model": "haiku", "expires": "2026-01-01",
			}}},
		},
		{
			name: "a numeric reference is stringified, in a mapping too",
			fm: map[string]any{"supersedes": []any{
				uint64(2),
				map[string]any{"ref": uint64(13), "reason": "conflict"},
			}},
			key: "supersedes",
			want: []RefEntry{
				{Ref: "2"},
				{Ref: "13", Attrs: map[string]any{"reason": "conflict"}},
			},
		},
		{
			name: "a scalar is a single-element list",
			fm:   map[string]any{"supersedes": "0001"},
			key:  "supersedes",
			want: []RefEntry{{Ref: "0001"}},
		},
		{
			name: "a lone mapping is a single-element list",
			fm:   map[string]any{"supersedes": map[string]any{"ref": "0001", "reason": "conflict"}},
			key:  "supersedes",
			want: []RefEntry{{Ref: "0001", Attrs: map[string]any{"reason": "conflict"}}},
		},
		{
			name: "surrounding whitespace is trimmed on both spellings",
			fm: map[string]any{"supersedes": []any{
				"  0001  ",
				map[string]any{"ref": "  0002  "},
			}},
			key:  "supersedes",
			want: []RefEntry{{Ref: "0001"}, {Ref: "0002", Attrs: map[string]any{}}},
		},
		{
			name: "blank entries are dropped",
			fm:   map[string]any{"supersedes": []any{"0001", "", "   "}},
			key:  "supersedes",
			want: []RefEntry{{Ref: "0001"}},
		},
		{
			name: "a mapping without a ref names nothing and is reported",
			fm: map[string]any{"supersedes": []any{
				"0001",
				map[string]any{"reason": "conflict"},
			}},
			key:  "supersedes",
			want: []RefEntry{{Ref: "0001"}},
			bad:  []string{"map[reason:conflict]"},
		},
		{
			name: "a mapping whose ref is blank names nothing either",
			fm:   map[string]any{"supersedes": []any{map[string]any{"ref": "   ", "reason": "conflict"}}},
			key:  "supersedes",
			want: []RefEntry{},
			bad:  []string{"map[reason:conflict ref:   ]"},
		},
		{
			name: "a mapping whose ref is not a scalar names nothing either",
			fm:   map[string]any{"supersedes": []any{map[string]any{"ref": []any{"0001"}}}},
			key:  "supersedes",
			want: []RefEntry{},
			bad:  []string{"map[ref:[0001]]"},
		},
		{
			name: "a nested sequence is not a reference",
			fm:   map[string]any{"supersedes": []any{"0001", []any{uint64(2)}}},
			key:  "supersedes",
			want: []RefEntry{{Ref: "0001"}},
			bad:  []string{"[2]"},
		},
		{
			name: "an empty list has no entries",
			fm:   map[string]any{"supersedes": []any{}},
			key:  "supersedes",
			want: []RefEntry{},
		},
		{name: "a missing key has no entries", fm: map[string]any{"status": "accepted"}, key: "supersedes"},
		{name: "a nil frontmatter has no entries", key: "supersedes"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, bad := RefEntries(tt.fm, tt.key)

			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("RefEntries(%q) = %#v, want %#v", tt.key, got, tt.want)
			}
			if !slices.Equal(bad, tt.bad) {
				t.Errorf("RefEntries(%q) invalid = %#v, want %#v", tt.key, bad, tt.bad)
			}
		})
	}
}

func TestRefEntriesLeavesRefsAlone(t *testing.T) {
	// An edge that declares no attributes reads its key with Refs, and a mapping
	// there has to keep meaning what it always meant: an entry that names no
	// document. The two readings of one list are what makes attributes opt-in.
	fm := map[string]any{"supersedes": []any{"0001", map[string]any{"ref": "0002", "reason": "conflict"}}}

	refs, invalid := Refs(fm, "supersedes")

	if !slices.Equal(refs, []string{"0001"}) {
		t.Errorf("refs = %#v, want only the scalar entry", refs)
	}
	if !slices.Equal(invalid, []string{"map[reason:conflict ref:0002]"}) {
		t.Errorf("invalid = %#v, want the mapping rendered as written", invalid)
	}
}

func TestFileRecordsKeyLinesWithAttributedEntries(t *testing.T) {
	// An attributed entry is a mapping inside a list, not a frontmatter key, so
	// a finding about it still lands on the line the edge key was written on.
	cfg := config.ADRPreset()
	content := "---\ntitle: A decision\nstatus: accepted\nsupersedes:\n  - ref: \"0001\"\n    reason: conflict\ndate: 2025-01-01\n---\n\n# A decision\n"
	dir := testWriteDocs(t, map[string]string{"0002-a-decision.md": content})

	doc, err := File(filepath.Join(dir, "0002-a-decision.md"), cfg)
	if err != nil {
		t.Fatalf("File: %v", err)
	}

	want := map[string]int{"title": 2, "status": 3, "supersedes": 4, "date": 7}
	if !maps.Equal(doc.KeyLines, want) {
		t.Fatalf("keyLines = %v, want %v", doc.KeyLines, want)
	}
	entries, invalid := RefEntries(doc.Frontmatter, "supersedes")
	if len(invalid) != 0 {
		t.Fatalf("invalid = %v, want none", invalid)
	}
	if len(entries) != 1 || entries[0].Ref != "0001" || entries[0].Attrs["reason"] != "conflict" {
		t.Fatalf("entries = %#v, want one attributed reference to 0001", entries)
	}
}

// testKindsConfig is the multi-kind configuration the kind tests read: one kind
// whose identifiers a file name can carry, one whose identifiers carry a slash
// and cannot, and one keeping the digit-run rules.
func testKindsConfig(root string) config.Config {
	cfg := config.ADRPreset()
	cfg.Kinds = map[string]config.KindSpec{
		"clause":  {Dir: filepath.Join(root, "clauses"), ID: `^UZ-[A-Z]-\d{3}$`},
		"conform": {Dir: filepath.Join(root, "conform"), ID: `^conform/[a-z0-9-]+$`},
		"pm":      {Dir: filepath.Join(root, "pm")},
	}
	return cfg
}

func TestKindFile(t *testing.T) {
	root := testWriteDocs(t, map[string]string{
		filepath.Join("clauses", "UZ-V-001.md"): "---\ntitle: Evidence\nkind: clause\nstatus: accepted\n---\n\n# Evidence\n",
		filepath.Join("clauses", "written.md"):  "---\ntitle: Written\nid: UZ-V-002\n---\n\n# Written\n",
		filepath.Join("clauses", "README.md"):   "# Clauses\n",
		filepath.Join("conform", "uz-v-001.md"): "---\ntitle: Check\nid: conform/uz-v-001\n---\n\n# Check\n",
		filepath.Join("conform", "no-id.md"):    "---\ntitle: No identifier\n---\n\n# No identifier\n",
		filepath.Join("pm", "0007-outage.md"):   "---\ntitle: Outage\n---\n\n# Outage\n",
		filepath.Join("clauses", "wrapped.md"):  "---\ntitle: Wrapped\nid: \"[[UZ-V-003]]\"\n---\n\n# Wrapped\n",
	})
	cfg := testKindsConfig(root)

	tests := []struct {
		name     string
		kind     string
		file     string
		wantID   string
		identity string
	}{
		{name: "the file name carries the identity", kind: "clause", file: filepath.Join("clauses", "UZ-V-001.md"), wantID: "UZ-V-001", identity: "UZ-V-001"},
		{name: "a written id wins over the file name", kind: "clause", file: filepath.Join("clauses", "written.md"), wantID: "UZ-V-002", identity: "UZ-V-002"},
		{name: "a wikilinked id is unwrapped", kind: "clause", file: filepath.Join("clauses", "wrapped.md"), wantID: "UZ-V-003", identity: "[[UZ-V-003]]"},
		{name: "an identifier carrying a slash is written down", kind: "conform", file: filepath.Join("conform", "uz-v-001.md"), wantID: "conform/uz-v-001", identity: "conform/uz-v-001"},
		{name: "a kind without a pattern keeps the digit run", kind: "pm", file: filepath.Join("pm", "0007-outage.md"), wantID: "0007", identity: "0007-outage"},
		{name: "a name no pattern accepts yields no identity", kind: "clause", file: filepath.Join("clauses", "README.md"), identity: "README"},
		{name: "a slash pattern without a written id yields no identity", kind: "conform", file: filepath.Join("conform", "no-id.md"), identity: "no-id"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc, err := KindFile(filepath.Join(root, tt.file), cfg, tt.kind)
			if err != nil {
				t.Fatalf("KindFile: %v", err)
			}

			if doc.ID.String() != tt.wantID {
				t.Errorf("id = %q, want %q", doc.ID, tt.wantID)
			}
			if doc.Identity != tt.identity {
				t.Errorf("identity = %q, want %q", doc.Identity, tt.identity)
			}
			if doc.Kind != tt.kind {
				t.Errorf("kind = %q, want %q", doc.Kind, tt.kind)
			}
			// Membership of the kind's directory is what makes a file one of
			// its documents, so nothing is measured against a name pattern.
			if !doc.MatchesPattern {
				t.Error("MatchesPattern = false, want every file in a kind's directory to be one of its documents")
			}
		})
	}
}

func TestKinds(t *testing.T) {
	root := testWriteDocs(t, map[string]string{
		filepath.Join("clauses", "UZ-V-002.md"): "---\ntitle: Second\n---\n\n# Second\n",
		filepath.Join("clauses", "UZ-V-001.md"): "---\ntitle: First\n---\n\n# First\n",
		filepath.Join("conform", "check.md"):    "---\ntitle: Check\nid: conform/check\n---\n\n# Check\n",
		filepath.Join("conform", "notes.txt"):   "not markdown\n",
		filepath.Join("pm", "0007-outage.md"):   "---\ntitle: Outage\n---\n\n# Outage\n",
	})
	cfg := testKindsConfig(root)

	t.Run("the kinds are read in sorted order, each directory in name order", func(t *testing.T) {
		docs, err := Kinds(cfg)
		if err != nil {
			t.Fatalf("Kinds: %v", err)
		}

		wantIDs := []string{"UZ-V-001", "UZ-V-002", "conform/check", "0007"}
		if got := testIDs(docs); !slices.Equal(got, wantIDs) {
			t.Fatalf("ids = %v, want %v", got, wantIDs)
		}
		wantKinds := []string{"clause", "clause", "conform", "pm"}
		got := make([]string, 0, len(docs))
		for _, doc := range docs {
			got = append(got, doc.Kind)
		}
		if !slices.Equal(got, wantKinds) {
			t.Fatalf("kinds = %v, want %v", got, wantKinds)
		}
	})

	// A preset declares the whole vocabulary a corpus may grow into, and a vault
	// adopts it before it has written its first premise. The declared kind is an
	// empty one until the directory appears, and the kinds beside it are read.
	t.Run("a kind directory that does not exist is a kind with no documents", func(t *testing.T) {
		missing := testKindsConfig(root)
		missing.Kinds["premise"] = config.KindSpec{Dir: filepath.Join(root, "premises")}

		docs, err := Kinds(missing)
		if err != nil {
			t.Fatalf("Kinds: %v, want the missing directory read as an empty kind", err)
		}
		wantIDs := []string{"UZ-V-001", "UZ-V-002", "conform/check", "0007"}
		if got := testIDs(docs); !slices.Equal(got, wantIDs) {
			t.Fatalf("ids = %v, want the documents the other kinds hold %v", got, wantIDs)
		}
	})

	// Every other failure is a fact about the machine rather than about the
	// corpus, so it still stops the run.
	t.Run("a kind directory that is a file is still an error", func(t *testing.T) {
		path := filepath.Join(root, "premises.md")
		if err := os.WriteFile(path, []byte("not a directory\n"), 0o600); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
		broken := testKindsConfig(root)
		broken.Kinds["premise"] = config.KindSpec{Dir: path}

		if _, err := Kinds(broken); err == nil {
			t.Fatal("Kinds = nil, want the unreadable directory reported")
		}
	})

	t.Run("Documents reads the kinds when there are kinds", func(t *testing.T) {
		docs, err := Documents(cfg)
		if err != nil {
			t.Fatalf("Documents: %v", err)
		}
		if len(docs) != 4 {
			t.Fatalf("documents = %v, want the four the kinds hold", testIDs(docs))
		}
	})

	t.Run("Documents reads the one directory when there are none", func(t *testing.T) {
		single := config.ADRPreset()
		single.Dir = testFixture(t, "ok-basic")

		docs, err := Documents(single)
		if err != nil {
			t.Fatalf("Documents: %v", err)
		}
		if len(docs) != 6 {
			t.Fatalf("documents = %v, want the six of the corpus", testIDs(docs))
		}
		for _, doc := range docs {
			if doc.Kind != "" {
				t.Fatalf("%s kind = %q, want none on a single-kind corpus", doc.Name, doc.Kind)
			}
		}
	})
}

func TestKindDirKeepsWhatDirSkips(t *testing.T) {
	// Unlike Dir, KindDir keeps non-exempt files that yield no identity so
	// CheckDocuments can report id_mismatch; exempt files (README.md, etc.)
	// are skipped in both paths.
	root := testWriteDocs(t, map[string]string{
		filepath.Join("clauses", "UZ-V-001.md"): "---\ntitle: First\n---\n\n# First\n",
		filepath.Join("clauses", "notes.md"):    "# Loose notes\n",
		filepath.Join("clauses", "README.md"):   "# Clauses\n",
	})
	cfg := testKindsConfig(root)

	docs, err := KindDir(cfg.Kinds["clause"].Dir, cfg, "clause")
	if err != nil {
		t.Fatalf("KindDir: %v", err)
	}

	if got := testNames(docs); !slices.Equal(got, []string{"UZ-V-001.md", "notes.md"}) {
		t.Fatalf("names = %v, want only the document and the non-exempt stray file", got)
	}
	if docs[1].ID != "" {
		t.Errorf("notes id = %q, want none", docs[1].ID)
	}
}

func TestIsExempt(t *testing.T) {
	cfgWithTpl := config.ADRPreset()
	cfgWithTpl.Template = "docs/adr/custom-template.md"

	cfgFlatTpl := config.ADRPreset()
	cfgFlatTpl.Template = "custom-template.md"

	tests := []struct {
		name string
		file string
		dir  string
		cfg  config.Config
		want bool
	}{
		{name: "underscore prefix", file: "_draft.md", dir: "docs/adr", cfg: config.ADRPreset(), want: true},
		{name: "dot prefix", file: ".notes.md", dir: "docs/adr", cfg: config.ADRPreset(), want: true},
		{name: "README.md", file: "README.md", dir: "docs/adr", cfg: config.ADRPreset(), want: true},
		{name: "readme.md case-insensitive", file: "readme.md", dir: "docs/adr", cfg: config.ADRPreset(), want: true},
		{name: "index.md", file: "index.md", dir: "docs/adr", cfg: config.ADRPreset(), want: true},
		{name: "INDEX.md case-insensitive", file: "INDEX.md", dir: "docs/adr", cfg: config.ADRPreset(), want: true},
		{name: "template.md", file: "template.md", dir: "docs/adr", cfg: config.ADRPreset(), want: true},
		{name: "Template.md case-insensitive", file: "Template.md", dir: "docs/adr", cfg: config.ADRPreset(), want: true},
		{name: "configured template in matching dir", file: "custom-template.md", dir: "docs/adr", cfg: cfgWithTpl, want: true},
		{name: "configured template under rooted dir", file: "custom-template.md", dir: "/repo/docs/adr", cfg: cfgWithTpl, want: true},
		{name: "configured template with clean-equivalent dir", file: "custom-template.md", dir: "./docs/adr/", cfg: cfgWithTpl, want: true},
		{name: "configured template without dir matches any dir", file: "custom-template.md", dir: "docs/rfc", cfg: cfgFlatTpl, want: true},
		{name: "configured template in different dir is not exempt", file: "custom-template.md", dir: "docs/rfc", cfg: cfgWithTpl, want: false},
		{name: "regular ADR filename", file: "0001-decision.md", dir: "docs/adr", cfg: config.ADRPreset(), want: false},
		{name: "non-exempt stray markdown", file: "notes.md", dir: "docs/adr", cfg: config.ADRPreset(), want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := IsExempt(tt.file, tt.dir, tt.cfg); got != tt.want {
				t.Errorf("IsExempt(%q, %q) = %v, want %v", tt.file, tt.dir, got, tt.want)
			}
		})
	}
}

func TestKindDirSkipsExemptFiles(t *testing.T) {
	tests := []struct {
		name     string
		template string
		files    map[string]string
		want     []string
	}{
		{
			name:     "conventional exempt files are skipped while stray files stay",
			template: "custom-tpl.md",
			files: map[string]string{
				"UZ-V-001.md":   "---\ntitle: First\n---\n",
				"README.md":     "# Clauses\n",
				"readme.md":     "# Lowercase readme\n",
				"index.md":      "# Index\n",
				"template.md":   "# Template\n",
				"custom-tpl.md": "# Configured template\n",
				"_scratch.md":   "# Scratch\n",
				".hidden.md":    "# Hidden\n",
				"stray.md":      "# Stray non-exempt file\n",
			},
			want: []string{"UZ-V-001.md", "stray.md"},
		},
		{
			name:     "configured template in kind subdir path is skipped",
			template: "clauses/tpl.md",
			files: map[string]string{
				"UZ-V-001.md": "---\ntitle: First\n---\n",
				"tpl.md":      "# Kind template\n",
			},
			want: []string{"UZ-V-001.md"},
		},
		{
			name:     "configured template in another dir is not skipped",
			template: "other/tpl.md",
			files: map[string]string{
				"UZ-V-001.md": "---\ntitle: First\n---\n",
				"tpl.md":      "# Same basename elsewhere\n",
			},
			want: []string{"UZ-V-001.md", "tpl.md"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := make(map[string]string, len(tt.files))
			for name, body := range tt.files {
				files[filepath.Join("clauses", name)] = body
			}
			root := testWriteDocs(t, files)
			cfg := testKindsConfig(root)
			cfg.Template = tt.template

			docs, err := KindDir(cfg.Kinds["clause"].Dir, cfg, "clause")
			if err != nil {
				t.Fatalf("KindDir: %v", err)
			}
			if got := testNames(docs); !slices.Equal(got, tt.want) {
				t.Fatalf("names = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestFileWithSingleKindID(t *testing.T) {
	tests := []struct {
		name          string
		idPattern     string
		filename      string
		content       string
		wantID        string
		wantIdentity  string
		wantMatch     bool
		wantFront     bool
		wantDecodeErr bool
	}{
		{
			name:         "stem carries identity when frontmatter id is absent",
			idPattern:    `RFC-\d{3}`,
			filename:     "RFC-001.md",
			content:      "---\ntitle: Protocol\nstatus: accepted\n---\n\n# Protocol\n",
			wantID:       "RFC-001",
			wantIdentity: "RFC-001",
			wantMatch:    true,
			wantFront:    true,
		},
		{
			name:         "stem carries identity when frontmatter is absent",
			idPattern:    `RFC-\d{3}`,
			filename:     "RFC-002.md",
			content:      "# No frontmatter\n",
			wantID:       "RFC-002",
			wantIdentity: "RFC-002",
			wantMatch:    true,
			wantFront:    false,
		},
		{
			name:          "stem carries identity when frontmatter fails to decode",
			idPattern:     `RFC-\d{3}`,
			filename:      "RFC-003.md",
			content:       "---\ntitle: [unterminated\n---\n",
			wantID:        "RFC-003",
			wantIdentity:  "RFC-003",
			wantMatch:     true,
			wantFront:     true,
			wantDecodeErr: true,
		},
		{
			name:         "frontmatter id overrides slugged filename",
			idPattern:    `RFC-\d{3}`,
			filename:     "RFC-004-streaming.md",
			content:      "---\ntitle: Streaming\nid: RFC-004\n---\n\n# Streaming\n",
			wantID:       "RFC-004",
			wantIdentity: "RFC-004",
			wantMatch:    true,
			wantFront:    true,
		},
		{
			name:         "wikilinked frontmatter id is unwrapped",
			idPattern:    `RFC-\d{3}`,
			filename:     "wrapped.md",
			content:      "---\ntitle: Wrapped\nid: \"[[RFC-005]]\"\n---\n",
			wantID:       "RFC-005",
			wantIdentity: "[[RFC-005]]",
			wantMatch:    true,
			wantFront:    true,
		},
		{
			name:         "slash pattern reads identity from frontmatter id",
			idPattern:    `conform/[a-z0-9-]+`,
			filename:     "check-one.md",
			content:      "---\ntitle: Check one\nid: conform/check-one\n---\n",
			wantID:       "conform/check-one",
			wantIdentity: "conform/check-one",
			wantMatch:    true,
			wantFront:    true,
		},
		{
			name:         "slash pattern without frontmatter id yields no match",
			idPattern:    `conform/[a-z0-9-]+`,
			filename:     "check-one.md",
			content:      "---\ntitle: Check one\n---\n",
			wantID:       "",
			wantIdentity: "check-one",
			wantMatch:    false,
			wantFront:    true,
		},
		{
			name:         "non-matching frontmatter id overrides matching stem and rejects",
			idPattern:    `RFC-\d{3}`,
			filename:     "RFC-006.md",
			content:      "---\ntitle: Bad ID\nid: ADR-006\n---\n",
			wantID:       "",
			wantIdentity: "ADR-006",
			wantMatch:    false,
			wantFront:    true,
		},
		{
			name:         "blank frontmatter id yields no match",
			idPattern:    `RFC-\d{3}`,
			filename:     "RFC-007.md",
			content:      "---\ntitle: Blank ID\nid: \"   \"\n---\n",
			wantID:       "",
			wantIdentity: "",
			wantMatch:    false,
			wantFront:    true,
		},
		{
			name:         "non-matching stem without frontmatter id yields no match",
			idPattern:    `RFC-\d{3}`,
			filename:     "notes.md",
			content:      "# Notes\n",
			wantID:       "",
			wantIdentity: "notes",
			wantMatch:    false,
			wantFront:    false,
		},
		{
			name:         "numeric literal frontmatter id preserves leading zeros",
			idPattern:    `\d{4}`,
			filename:     "eleven.md",
			content:      "---\nid: 0011\ntitle: Eleven\n---\n",
			wantID:       "0011",
			wantIdentity: "0011",
			wantMatch:    true,
			wantFront:    true,
		},
		{
			name:         "without cfg.ID frontmatter id is ignored and ADR filename rules hold",
			idPattern:    "",
			filename:     "0004-decision.md",
			content:      "---\nid: 9999\ntitle: Decision\n---\n",
			wantID:       "0004",
			wantIdentity: "0004-decision.md",
			wantMatch:    true,
			wantFront:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := config.ADRPreset()
			if tt.idPattern != "" {
				cfg.ID = tt.idPattern
				cfg.IDWidth = 0
			}
			dir := testWriteDocs(t, map[string]string{tt.filename: tt.content})

			doc, err := File(filepath.Join(dir, tt.filename), cfg)
			if err != nil {
				t.Fatalf("File: %v", err)
			}
			if doc.ID.String() != tt.wantID {
				t.Errorf("ID = %q, want %q", doc.ID, tt.wantID)
			}
			if doc.Identity != tt.wantIdentity {
				t.Errorf("Identity = %q, want %q", doc.Identity, tt.wantIdentity)
			}
			if doc.MatchesPattern != tt.wantMatch {
				t.Errorf("MatchesPattern = %v, want %v", doc.MatchesPattern, tt.wantMatch)
			}
			if doc.HasFrontmatter != tt.wantFront {
				t.Errorf("HasFrontmatter = %v, want %v", doc.HasFrontmatter, tt.wantFront)
			}
			if (doc.Err != nil) != tt.wantDecodeErr {
				t.Errorf("Err = %v, wantDecodeErr = %v", doc.Err, tt.wantDecodeErr)
			}
		})
	}
}

func TestDirAndUnmanagedWithSingleKindID(t *testing.T) {
	tests := []struct {
		name          string
		idPattern     string
		files         map[string]string
		wantManaged   []string
		wantIDs       []string
		wantUnmanaged []string
	}{
		{
			name:      "stem and frontmatter ids are managed while mismatches are unmanaged and exempts are skipped",
			idPattern: `RFC-\d{3}`,
			files: map[string]string{
				"RFC-001.md":           "---\ntitle: First\n---\n",
				"RFC-002-streaming.md": "---\nid: RFC-002\ntitle: Second\n---\n",
				"RFC-003.md":           "---\nid: bad-id\ntitle: Bad\n---\n",
				"notes.md":             "# Loose notes\n",
				"README.md":            "# RFCs\n",
				"index.md":             "# Index\n",
				"template.md":          "# Template\n",
				"_draft.md":            "# Draft\n",
				".hidden.md":           "# Hidden\n",
			},
			wantManaged:   []string{"RFC-001.md", "RFC-002-streaming.md"},
			wantIDs:       []string{"RFC-001", "RFC-002"},
			wantUnmanaged: []string{"RFC-003.md", "notes.md"},
		},
		{
			name:      "exempt names are still skipped even when pattern matches their stem",
			idPattern: `[A-Za-z0-9_-]+`,
			files: map[string]string{
				"RFC-001.md":  "---\ntitle: First\n---\n",
				"README.md":   "# Readme\n",
				"index.md":    "# Index\n",
				"template.md": "# Template\n",
				"_draft.md":   "# Draft\n",
				".notes.md":   "# Notes\n",
			},
			wantManaged: []string{"RFC-001.md"},
			wantIDs:     []string{"RFC-001"},
		},
		{
			name:      "without cfg.ID frontmatter id does not make an unmanaged filename managed",
			idPattern: "",
			files: map[string]string{
				"0001-first.md": "---\ntitle: First\n---\n",
				"notes.md":      "---\nid: \"0002\"\ntitle: Notes\n---\n",
				"README.md":     "# Readme\n",
			},
			wantManaged:   []string{"0001-first.md"},
			wantIDs:       []string{"0001"},
			wantUnmanaged: []string{"notes.md"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := config.ADRPreset()
			if tt.idPattern != "" {
				cfg.ID = tt.idPattern
				cfg.IDWidth = 0
			}
			dir := testWriteDocs(t, tt.files)

			docs, err := Dir(dir, cfg)
			if err != nil {
				t.Fatalf("Dir: %v", err)
			}
			if got := testNames(docs); !slices.Equal(got, tt.wantManaged) {
				t.Errorf("Dir names = %v, want %v", got, tt.wantManaged)
			}
			if got := testIDs(docs); !slices.Equal(got, tt.wantIDs) {
				t.Errorf("Dir IDs = %v, want %v", got, tt.wantIDs)
			}

			var wantPaths []string
			for _, name := range tt.wantUnmanaged {
				wantPaths = append(wantPaths, filepath.Join(dir, name))
			}
			if got := Unmanaged(dir, cfg); !slices.Equal(got, wantPaths) {
				t.Errorf("Unmanaged = %v, want %v", got, wantPaths)
			}
		})
	}
}

// TestUnmarshalFrontmatterReadsNumbersAsWritten pins the decode rule the
// reference layer rests on: a token written in digits comes back as those
// digits. YAML would read `0011` as octal and hand over 9, which is a different
// document; every entry below is a reference an author would expect to resolve
// to the document they typed.
func TestUnmarshalFrontmatterReadsNumbersAsWritten(t *testing.T) {
	tests := []struct {
		name string
		src  string
		want []string
	}{
		{
			name: "an unquoted leading zero is a reference, not octal",
			src:  "supersedes: [0011]\n",
			want: []string{"0011"},
		},
		{
			name: "a quoted reference reads exactly the same way",
			src:  "supersedes: [\"0011\"]\n",
			want: []string{"0011"},
		},
		{
			name: "a token no octal accepts reads the same way too",
			src:  "supersedes: [0009]\n",
			want: []string{"0009"},
		},
		{
			name: "a plain integer is the token it was written as",
			src:  "supersedes: [11]\n",
			want: []string{"11"},
		},
		{
			name: "a scalar value is a one-entry list",
			src:  "supersedes: 0011\n",
			want: []string{"0011"},
		},
		{
			name: "a block sequence reads like a flow one",
			src:  "supersedes:\n  - 0011\n  - \"0012\"\n  - 13\n",
			want: []string{"0011", "0012", "13"},
		},
		{
			name: "a mixed list keeps every entry as its author wrote it",
			src:  "supersedes: [0007, 0011, \"0013\", ADR-14]\n",
			want: []string{"0007", "0011", "0013", "ADR-14"},
		},
		{
			name: "a hexadecimal token stays the text it is",
			src:  "supersedes: [0x1f]\n",
			want: []string{"0x1f"},
		},
		{
			name: "an octal token stays the text it is",
			src:  "supersedes: [0o17]\n",
			want: []string{"0o17"},
		},
		{
			name: "an exponent stays the text it is",
			src:  "supersedes: [1e3]\n",
			want: []string{"1e3"},
		},
		{
			name: "a float keeps the width it was written at",
			src:  "supersedes: [1.10]\n",
			want: []string{"1.10"},
		},
		{
			name: "an anchored reference is the scalar it names",
			src:  "supersedes: [&first 0011]\n",
			want: []string{"0011"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fm, err := UnmarshalFrontmatter([]byte(tt.src))
			if err != nil {
				t.Fatalf("UnmarshalFrontmatter: %v", err)
			}
			refs, invalid := Refs(fm, "supersedes")
			if len(invalid) != 0 {
				t.Fatalf("invalid = %#v, want none", invalid)
			}
			if !slices.Equal(refs, tt.want) {
				t.Fatalf("supersedes = %#v, want %#v", refs, tt.want)
			}
		})
	}
}

// TestUnmarshalFrontmatterKeepsEverythingElse guards the blast radius of the
// rule above: only the scalars YAML would type as numbers change, and they
// change into their own text.
func TestUnmarshalFrontmatterKeepsEverythingElse(t *testing.T) {
	const src = "title: A decision\n" +
		"status: accepted\n" +
		"date: 2025-03-08\n" +
		"draft: true\n" +
		"empty: null\n" +
		"tagged: !!int 0011\n" +
		"note: |\n  a block\n" +
		"nested:\n  id: 0011\n"

	fm, err := UnmarshalFrontmatter([]byte(src))
	if err != nil {
		t.Fatalf("UnmarshalFrontmatter: %v", err)
	}
	for key, want := range map[string]any{
		"title":  "A decision",
		"status": "accepted",
		"date":   "2025-03-08",
		"draft":  true,
		"empty":  nil,
		"note":   "a block\n",
	} {
		if fm[key] != want {
			t.Errorf("%s = %#v, want %#v", key, fm[key], want)
		}
	}
	// An explicit tag is an author asking for a number rather than writing a
	// name that happens to be digits, so it keeps the value YAML resolved.
	if _, isText := fm["tagged"].(string); isText {
		t.Errorf("tagged = %#v, want the number the !!int tag asked for", fm["tagged"])
	}
	nested, isMapping := fm["nested"].(map[string]any)
	if !isMapping {
		t.Fatalf("nested = %#v, want a mapping", fm["nested"])
	}
	if nested["id"] != "0011" {
		t.Errorf("nested id = %#v, want \"0011\": the walk reaches every depth", nested["id"])
	}
}

// TestAttrReadsAnIdentifierAsWritten covers the identity key, which under a
// kind decides what the document is rather than what it points at: an octal
// reading there gives the document another document's name.
func TestAttrReadsAnIdentifierAsWritten(t *testing.T) {
	fm, err := UnmarshalFrontmatter([]byte("id: 0011\nstatus: accepted\n"))
	if err != nil {
		t.Fatalf("UnmarshalFrontmatter: %v", err)
	}
	got, ok := Attr(fm, config.KeyID)
	if !ok || got != "0011" {
		t.Fatalf("id = %q (ok=%v), want 0011", got, ok)
	}
}
