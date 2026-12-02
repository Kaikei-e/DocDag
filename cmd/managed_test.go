package cmd

import (
	"path/filepath"
	"testing"

	"github.com/Kaikei-e/DocDag/config"
)

func TestIsManagedMarkdown(t *testing.T) {
	t.Run("single-kind adr directory and exemptions", func(t *testing.T) {
		root := writeDocs(t, map[string]string{
			"docs/adr/0001-first.md":      "# First\n",
			"docs/adr/README.md":          "# README\n",
			"docs/adr/index.md":           "# Index\n",
			"docs/adr/template.md":        "# Template\n",
			"docs/adr/custom-tpl.md":      "# Custom\n",
			"docs/adr/_draft.md":          "# Draft\n",
			"docs/adr/.hidden.md":         "# Hidden\n",
			"docs/adr/sub/0002-nested.md": "# Nested\n",
			"docs/adr/notes.txt":          "notes\n",
			"README.md":                   "# Root\n",
		})
		t.Chdir(root)

		cfg := config.ADRPreset()
		cfg.Dir = filepath.Join(root, "docs", "adr")
		cfg.Template = "docs/adr/custom-tpl.md"

		cases := []struct {
			path string
			want bool
		}{
			{"docs/adr/0001-first.md", true},
			{filepath.Join(root, "docs", "adr", "0001-first.md"), true},
			{"docs/adr/0099-new.md", true},
			{"docs/adr/stray.md", true},
			{"docs/adr/README.md", false},
			{"docs/adr/readme.md", false},
			{"docs/adr/index.md", false},
			{"docs/adr/template.md", false},
			{"docs/adr/Template.md", false},
			{"docs/adr/custom-tpl.md", false},
			{"docs/adr/_draft.md", false},
			{"docs/adr/.hidden.md", false},
			{"docs/adr/sub/0002-nested.md", false},
			{"docs/adr/notes.txt", false},
			{"docs/adr", false},
			{"docs/adr/", false},
			{"docs/adr/0001-first.md/", false},
			{"README.md", false},
			{"", false},
			{"   ", false},
		}
		for _, tc := range cases {
			if got := isManagedMarkdown(tc.path, cfg); got != tc.want {
				t.Errorf("isManagedMarkdown(%q) = %v, want %v", tc.path, got, tc.want)
			}
		}

		// A template declared in another directory must not exempt a same-named file here.
		otherTplCfg := cfg
		otherTplCfg.Template = "other/custom-tpl.md"
		if !isManagedMarkdown("docs/adr/custom-tpl.md", otherTplCfg) {
			t.Error("isManagedMarkdown(docs/adr/custom-tpl.md) = false when template lives in other/, want true")
		}
	})

	t.Run("multi-kind spec directories and exemptions", func(t *testing.T) {
		root := writeDocs(t, map[string]string{
			"docdag.yaml":                  "preset: spec\n",
			"spec/clauses/UZ-V-001.md":     "# Clause\n",
			"spec/clauses/README.md":       "# Clauses\n",
			"spec/clauses/template.md":     "# Template\n",
			"spec/clauses/_wip.md":         "# WIP\n",
			"spec/clauses/.hidden.md":      "# Hidden\n",
			"spec/clauses/sub/UZ-V-002.md": "# Nested\n",
			"spec/conform/uz-v-001.md":     "# Conform\n",
		})
		t.Chdir(root)

		cfg, err := config.Resolve(config.Options{Root: root})
		if err != nil {
			t.Fatalf("Resolve: %v", err)
		}

		cases := []struct {
			path string
			want bool
		}{
			{"spec/clauses/UZ-V-001.md", true},
			{"spec/conform/uz-v-001.md", true},
			{"spec/deviations/dev-0001.md", true},
			{"spec/clauses/README.md", false},
			{"spec/clauses/readme.md", false},
			{"spec/clauses/index.md", false},
			{"spec/clauses/template.md", false},
			{"spec/clauses/_wip.md", false},
			{"spec/clauses/.hidden.md", false},
			{"spec/clauses/sub/UZ-V-002.md", false},
			{"spec/clauses", false},
			{"spec/README.md", false},
		}
		for _, tc := range cases {
			if got := isManagedMarkdown(tc.path, cfg); got != tc.want {
				t.Errorf("isManagedMarkdown(%q) = %v, want %v", tc.path, got, tc.want)
			}
		}
	})
}
