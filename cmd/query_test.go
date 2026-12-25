package cmd

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Kaikei-e/DocDag/config"
	"github.com/Kaikei-e/DocDag/internal/render"
	"github.com/Kaikei-e/DocDag/model"
)

// testHit is a query result reduced to what a fixture-independent expectation
// can name: the document and the layer it was reached through.
type testHit struct {
	id        model.ID
	reference bool
}

func queryResults(t *testing.T, payload string) []testHit {
	t.Helper()
	records := decodeJSON[[]render.Record](t, payload)
	out := make([]testHit, 0, len(records))
	for _, r := range records {
		out = append(out, testHit{id: r.ID, reference: r.Reference})
	}
	return out
}

func assertResults(t *testing.T, got []testHit, want []testHit) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("results = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("result %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func typed(ids ...model.ID) []testHit {
	out := make([]testHit, 0, len(ids))
	for _, id := range ids {
		out = append(out, testHit{id: id})
	}
	return out
}

func TestQueryReachability(t *testing.T) {
	tests := []struct {
		name    string
		fixture string
		args    []string
		want    []testHit
	}{
		{
			name:    "ancestors are the impacted documents",
			fixture: "depends-impact",
			args:    []string{"0001", "--ancestors"},
			want:    typed("0002", "0003", "0004"),
		},
		{
			name:    "descendants are the dependencies",
			fixture: "depends-impact",
			args:    []string{"0003", "--descendants"},
			want:    typed("0001", "0002"),
		},
		{
			name:    "descendants are the default direction",
			fixture: "depends-impact",
			args:    []string{"0003"},
			want:    typed("0001", "0002"),
		},
		{
			name:    "a dependency has no descendants",
			fixture: "depends-impact",
			args:    []string{"0001", "--descendants"},
			want:    nil,
		},
		{
			name:    "every typed edge is walked by default",
			fixture: "ok-basic",
			args:    []string{"0004", "--descendants"},
			want:    typed("0001", "0002", "0003"),
		},
		{
			name:    "edge filter keeps the supersedes chain only",
			fixture: "ok-basic",
			args:    []string{"0004", "--descendants", "--edge", "supersedes"},
			want:    typed("0001", "0002"),
		},
		{
			name:    "edge filter keeps the dependencies only",
			fixture: "ok-basic",
			args:    []string{"0004", "--descendants", "--edge", "depends-on"},
			want:    typed("0003"),
		},
		{
			name:    "ancestors over every typed edge",
			fixture: "ok-basic",
			args:    []string{"0003", "--ancestors"},
			want:    typed("0004", "0005"),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := append([]string{"query"}, tt.args...)
			args = append(args, "--format", "json", "--dir", fixture(t, tt.fixture))
			got := run(t, args...)
			assertExit(t, got, 0)
			assertResults(t, queryResults(t, got.stdout), tt.want)
		})
	}
}

func TestQueryTextPrintsOneIdentifierPerLine(t *testing.T) {
	got := run(t, "query", "0001", "--ancestors", "--dir", fixture(t, "depends-impact"))
	assertExit(t, got, 0)
	assertLines(t, "query", lines(got.stdout), []string{"0002", "0003", "0004"})
}

func TestQueryIncludeRefsOverlaysTheReferenceLayer(t *testing.T) {
	dir := fixture(t, "ok-basic")

	without := run(t, "query", "0001", "--descendants", "--format", "json", "--dir", dir)
	assertExit(t, without, 0)
	assertResults(t, queryResults(t, without.stdout), nil)

	with := run(t, "query", "0001", "--descendants", "--include-refs", "--format", "json", "--dir", dir)
	assertExit(t, with, 0)
	assertResults(t, queryResults(t, with.stdout), []testHit{
		{id: "0002", reference: true},
	})
}

func TestQueryBindingJSONCarriesEveryField(t *testing.T) {
	got := run(t, "query", "--binding", "--format", "json", "--dir", fixture(t, "ok-madr"))

	assertExit(t, got, 0)
	records := decodeJSON[[]render.Record](t, got.stdout)
	if len(records) != 2 {
		t.Fatalf("records = %+v, want two binding documents", records)
	}
	want := render.Record{ID: "0001", Title: "Cache rendered thumbnails", Status: "accepted"}
	got0 := records[0]
	if got0.ID != want.ID || got0.Title != want.Title || got0.Status != want.Status {
		t.Errorf("record = %+v, want %+v", got0, want)
	}
	if filepath.Base(got0.Path) != "0001-cache-rendered-thumbnails.md" {
		t.Errorf("path = %q, want the document file", got0.Path)
	}
	if got0.Reference {
		t.Errorf("record = %+v, want no reference marker on a binding document", got0)
	}
}

func TestQueryFieldsSelectTheTextColumns(t *testing.T) {
	dir := fixture(t, "ok-madr")

	bare := run(t, "query", "--binding", "--dir", dir)
	assertExit(t, bare, 0)
	assertLines(t, "binding", lines(bare.stdout), []string{"0001", "0003"})

	got := run(t, "query", "--binding", "--fields", "id,title,status", "--dir", dir)

	assertExit(t, got, 0)
	assertLines(t, "binding", lines(got.stdout), []string{
		"0001\tCache rendered thumbnails\taccepted",
		"0003\tStore thumbnails in object storage\taccepted",
	})
}

func TestQueryFieldsKeepTheGivenOrder(t *testing.T) {
	got := run(t, "query", "0004", "--descendants", "--fields", "status,id", "--dir", fixture(t, "ok-madr"))

	assertExit(t, got, 0)
	assertLines(t, "query", lines(got.stdout), []string{
		"accepted\t0001",
		"superseded\t0002",
		"accepted\t0003",
	})
}

func TestQueryFieldsMarkAReferenceLayerHit(t *testing.T) {
	got := run(t, "query", "0001", "--descendants", "--include-refs", "--fields", "id,title", "--dir", fixture(t, "ok-basic"))

	assertExit(t, got, 0)
	all := lines(got.stdout)
	if len(all) != 1 || !strings.HasSuffix(all[0], " (reference)") {
		t.Errorf("query = %q, want the reference-layer hit marked", got.stdout)
	}
}

func TestUnknownFieldIsAUsageError(t *testing.T) {
	for _, args := range [][]string{
		{"query", "--binding", "--fields", "id,colour"},
		{"resolve", "0001", "--fields", "colour"},
	} {
		t.Run(args[0], func(t *testing.T) {
			got := run(t, append(args, "--dir", fixture(t, "ok-basic"))...)

			assertExit(t, got, 2)
			if !strings.Contains(got.stderr, "unknown field") {
				t.Errorf("stderr = %q, want an unknown field diagnostic", got.stderr)
			}
		})
	}
}

func TestQueryBindingSkipsAWithdrawnDecision(t *testing.T) {
	got := run(t, "query", "--binding", "--dir", fixture(t, "withdrawn"))

	assertExit(t, got, 0)
	assertLines(t, "binding", lines(got.stdout), []string{"0002"})
}

func TestQueryBinding(t *testing.T) {
	tests := []struct {
		name    string
		fixture string
		want    []string
	}{
		{name: "accepted documents nobody supersedes", fixture: "ok-basic", want: []string{"0003", "0004", "0005"}},
		{name: "one binding document after a fan-in", fixture: "fan-in", want: []string{"0003"}},
		{name: "derived supersedes removes the binding", fixture: "ok-madr", want: []string{"0001", "0003"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := run(t, "query", "--binding", "--dir", fixture(t, tt.fixture))
			assertExit(t, got, 0)
			assertLines(t, "binding", lines(got.stdout), tt.want)
		})
	}
}

func TestQueryBindingJSON(t *testing.T) {
	got := run(t, "query", "--binding", "--format", "json", "--dir", fixture(t, "fan-in"))
	assertExit(t, got, 0)
	records := decodeJSON[[]render.Record](t, got.stdout)
	if len(records) != 1 || records[0].ID != model.ID("0003") {
		t.Errorf("records = %+v, want [0003]", records)
	}
}

func TestQueryArgumentErrors(t *testing.T) {
	dir := fixture(t, "ok-basic")
	tests := []struct {
		name string
		args []string
		want string
	}{
		{name: "ancestors without a reference", args: []string{"query", "--ancestors"}, want: "--ancestors needs a reference"},
		{name: "descendants without a reference", args: []string{"query", "--descendants"}, want: "--descendants needs a reference"},
		{name: "an edge filter without a reference", args: []string{"query", "--edge", "supersedes"}, want: "--edge needs a reference"},
		{name: "an empty edge filter without a reference", args: []string{"query", "--edge", ""}, want: "--edge needs a reference"},
		{name: "the reference layer without a reference", args: []string{"query", "--include-refs"}, want: "--include-refs needs a reference"},
		{name: "binding with a reference", args: []string{"query", "--binding", "0001"}, want: "binding"},
		{name: "both directions", args: []string{"query", "0001", "--ancestors", "--descendants"}, want: "mutually exclusive"},
		{name: "unknown edge type", args: []string{"query", "0001", "--edge", "relates-to"}, want: "unknown edge type"},
		{name: "binding with a direction", args: []string{"query", "--binding", "--ancestors"}, want: "binding"},
		{name: "binding with an edge filter", args: []string{"query", "--binding", "--edge", "supersedes"}, want: "binding"},
		{name: "binding with the reference layer", args: []string{"query", "--binding", "--include-refs"}, want: "binding"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := run(t, append(tt.args, "--dir", dir)...)
			assertExit(t, got, 2)
			if !strings.Contains(got.stderr, tt.want) {
				t.Errorf("stderr = %q, want it to contain %q", got.stderr, tt.want)
			}
		})
	}
}

func TestQueryUnknownReference(t *testing.T) {
	got := run(t, "query", "0099", "--descendants", "--dir", fixture(t, "ok-basic"))
	assertExit(t, got, 1)
	if !strings.Contains(got.stderr, "unknown document") {
		t.Errorf("stderr = %q, want it to contain %q", got.stderr, "unknown document")
	}
}

func TestQueryBindingFollowsTheConfiguredProjection(t *testing.T) {
	dir := fixture(t, "projections")

	got := run(t, "query", "--binding", "--dir", dir, "--config", filepath.Join(dir, "docdag.yaml"))

	assertExit(t, got, 0)
	assertLines(t, "binding", lines(got.stdout), []string{"0001", "0002", "0004", "0005", "0006", "0008"})
}

func TestQueryFieldsReadTheConfiguredProjections(t *testing.T) {
	dir := fixture(t, "projections")

	got := run(t, "query", "--binding", "--fields", "id,enforced,effective_must,settled",
		"--dir", dir, "--config", filepath.Join(dir, "docdag.yaml"))

	assertExit(t, got, 0)
	assertLines(t, "binding", lines(got.stdout), []string{
		"0001\ttrue\ttrue\ttrue",
		"0002\tfalse\tfalse\tfalse",
		"0004\tfalse\tfalse\tfalse",
		"0005\tfalse\tfalse\ttrue",
		"0006\tfalse\tfalse\ttrue",
		"0008\tfalse\tfalse\tfalse",
	})
}

func TestAProjectionIsOnlyAFieldWhereItIsDeclared(t *testing.T) {
	dir := fixture(t, "projections")

	t.Run("a declared projection is a column", func(t *testing.T) {
		got := run(t, "resolve", "0007", "--fields", "id,current",
			"--dir", dir, "--config", filepath.Join(dir, "docdag.yaml"))

		assertExit(t, got, 0)
		assertLines(t, "resolve", lines(got.stdout), []string{"0008\ttrue"})
	})

	t.Run("the same name under the preset is not", func(t *testing.T) {
		got := run(t, "query", "--binding", "--fields", "id,current", "--dir", fixture(t, "ok-basic"))

		assertExit(t, got, 2)
		if !strings.Contains(got.stderr, "unknown field") {
			t.Errorf("stderr = %q, want an unknown field diagnostic", got.stderr)
		}
	})
}

func TestQueryAndResolveReadOneGraphOverEveryKind(t *testing.T) {
	config := filepath.Join(fixture(t, "kinds"), "docdag.yaml")

	t.Run("the binding set spans the kinds", func(t *testing.T) {
		got := run(t, "query", "--binding", "--config", config)

		assertExit(t, got, 0)
		assertLines(t, "binding", lines(got.stdout), []string{
			"UZ-V-001", "UZ-V-003", "UZ-V-004", "UZ-V-005", "UZ-V-006",
			"conform/uz-v-001", "conform/wrong-target", "dev-0001",
		})
	})

	t.Run("ancestors cross a kind boundary", func(t *testing.T) {
		got := run(t, "query", "UZ-V-001", "--ancestors", "--config", config)

		assertExit(t, got, 0)
		// The conformance test reaching the deviation that deviates from the
		// clause is two hops of two edge types: one graph, three kinds.
		assertLines(t, "ancestors", lines(got.stdout), []string{"UZ-V-006", "conform/uz-v-001", "conform/wrong-target", "dev-0001"})
	})

	t.Run("resolve follows the supersedes chain of one kind", func(t *testing.T) {
		got := run(t, "resolve", "UZ-V-002", "--config", config)

		assertExit(t, got, 0)
		assertLines(t, "resolve", lines(got.stdout), []string{"UZ-V-003"})
	})

	t.Run("an identifier of another kind resolves to itself", func(t *testing.T) {
		got := run(t, "resolve", "conform/uz-v-001", "--config", config)

		assertExit(t, got, 0)
		assertLines(t, "resolve", lines(got.stdout), []string{"conform/uz-v-001"})
	})

	t.Run("a reference no kind accepts is unrecognized", func(t *testing.T) {
		got := run(t, "resolve", "uz-v-002", "--config", config)

		assertExit(t, got, 1)
		if !strings.Contains(got.stderr, "unrecognized reference") {
			t.Errorf("stderr = %q, want an unrecognized reference diagnostic", got.stderr)
		}
	})
}

func TestQueryTheBindingSetOfTheSpecPreset(t *testing.T) {
	config := specVaultConfig(t)

	t.Run("binding is every clause in force, at the strength it is in force at", func(t *testing.T) {
		got := run(t, "query", "--binding", "--config", config)

		// The modality is a column rather than a thing to read the identifiers
		// for: a permission and a prohibition are both in force, and the set is
		// unreadable without it. UZ-V-005 is missing because it is superseded,
		// and nothing else is: a MUST nothing enforces is still in force, at
		// the strength of a SHOULD.
		assertExit(t, got, 0)
		assertLines(t, "binding", lines(got.stdout), []string{
			"UZ-V-001\tMUST",
			"UZ-V-002\tMUST",
			"UZ-V-003\tSHOULD",
			"UZ-V-004\tSHOULD",
			"UZ-V-006\tMAY",
			"UZ-V-008\tSHOULD_NOT",
			"UZ-V-009\tMUST",
			"UZ-V-010\tMUST_NOT",
		})
	})

	t.Run("named columns replace the default set", func(t *testing.T) {
		got := run(t, "query", "--binding", "--fields", "id,effective_must", "--config", config)

		assertExit(t, got, 0)
		assertLines(t, "binding", lines(got.stdout), []string{
			"UZ-V-001\ttrue",
			"UZ-V-002\tfalse",
			"UZ-V-003\tfalse",
			"UZ-V-004\tfalse",
			"UZ-V-006\tfalse",
			"UZ-V-008\tfalse",
			"UZ-V-009\ttrue",
			"UZ-V-010\ttrue",
		})
	})

	t.Run("the projections read as columns", func(t *testing.T) {
		got := run(t, "query", "UZ-V-001", "--ancestors", "--fields", "id,enforced,effective_must", "--config", config)

		assertExit(t, got, 0)
		assertLines(t, "fields", lines(got.stdout), []string{
			"UZ-V-006\tfalse\tfalse",
			"conform/uz-v-001\tfalse\tfalse",
			"interp/UZ-V-001@2026-08-01\tfalse\tfalse",
		})
	})

	t.Run("a declared field reads as a column, and a document without it says so", func(t *testing.T) {
		got := run(t, "query", "UZ-V-001", "--ancestors", "--fields", "id,modality", "--config", config)

		assertExit(t, got, 0)
		assertLines(t, "fields", lines(got.stdout), []string{
			"UZ-V-006\tMAY",
			"conform/uz-v-001\t-",
			"interp/UZ-V-001@2026-08-01\t-",
		})
	})
}

// TestQueryTheBindingSetOfTheADRPreset pins the other half of the default
// column set: a corpus that declares no modality is listed exactly as it was
// before there was one to declare.
func TestQueryTheBindingSetOfTheADRPreset(t *testing.T) {
	got := run(t, "query", "--binding", "--dir", fixture(t, "ok-madr"))

	assertExit(t, got, 0)
	for _, line := range lines(got.stdout) {
		if strings.Contains(line, "\t") {
			t.Errorf("binding line = %q, want the identifier alone", line)
		}
	}
}

func TestQueryAndResolveDeclaredFieldsAndProjections(t *testing.T) {
	dir := writeDocs(t, map[string]string{
		"docdag.yaml": strings.Join([]string{
			"fields:",
			"  affected_services: {}",
			"  owner: {}",
			"  meta: {}",
		}, "\n") + "\n",
		"docs/adr/0001-base.md":  "---\ntitle: Base\nstatus: accepted\ndate: 2025-01-01\naffected_services: [auth, billing]\nowner: platform\n---\n\n# Base\n",
		"docs/adr/0002-block.md": "---\ntitle: Block\nstatus: accepted\ndate: 2025-01-02\naffected_services:\n  - search\n  - index\nmeta:\n  tier: core\nsupersedes:\n  - 0003\n---\n\n# Block\n",
		"docs/adr/0003-old.md":   "---\ntitle: Old\nstatus: superseded\ndate: 2025-01-01\n---\n\n# Old\n",
	})
	cfgPath := filepath.Join(dir, "docdag.yaml")
	docsDir := filepath.Join(dir, "docs", "adr")

	t.Run("text prints list fields comma-joined and unwritten or mapping as dash", func(t *testing.T) {
		got := run(t, "query", "--binding", "--fields", "id,affected_services,owner,meta",
			"--dir", docsDir, "--config", cfgPath)

		assertExit(t, got, 0)
		assertLines(t, "binding", lines(got.stdout), []string{
			"0001\tauth,billing\tplatform\t-",
			"0002\tsearch,index\t-\t-",
		})
	})

	t.Run("json carries all projections and declared fields even with default fields", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			args []string
			want int
			proj string
		}{
			{name: "query binding", args: []string{"query", "--binding", "--format", "json", "--dir", docsDir, "--config", cfgPath}, want: 2, proj: "true"},
			{name: "query walk", args: []string{"query", "0002", "--descendants", "--format", "json", "--dir", docsDir, "--config", cfgPath}, want: 1, proj: "false"},
			{name: "resolve", args: []string{"resolve", "0003", "--format", "json", "--dir", docsDir, "--config", cfgPath}, want: 1, proj: "true"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				got := run(t, tc.args...)
				assertExit(t, got, 0)
				if strings.Contains(got.stdout, `"-"`) {
					t.Errorf("json = %s, must not emit '-' placeholder", got.stdout)
				}
				records := decodeJSON[[]render.Record](t, got.stdout)
				if len(records) != tc.want {
					t.Fatalf("len(records) = %d, want %d", len(records), tc.want)
				}
				for _, r := range records {
					if r.Projections["accepted_unsuperseded"] != tc.proj {
						t.Errorf("%s projections = %+v, want accepted_unsuperseded=%s", r.ID, r.Projections, tc.proj)
					}
					if _, hasOwner := r.Fields["owner"]; !hasOwner {
						t.Errorf("%s fields = %+v, want owner key present", r.ID, r.Fields)
					}
				}
			})
		}

		got := run(t, "query", "--binding", "--format", "json", "--dir", docsDir, "--config", cfgPath)
		assertExit(t, got, 0)
		records := decodeJSON[[]render.Record](t, got.stdout)
		if !reflect.DeepEqual(records[0].Fields["affected_services"], []any{"auth", "billing"}) {
			t.Errorf("0001 affected_services = %#v, want [auth billing]", records[0].Fields["affected_services"])
		}
		if records[0].Fields["owner"] != "platform" {
			t.Errorf("0001 owner = %#v, want platform", records[0].Fields["owner"])
		}
		if records[0].Fields["meta"] != nil {
			t.Errorf("0001 meta = %#v, want nil", records[0].Fields["meta"])
		}
		if !reflect.DeepEqual(records[1].Fields["affected_services"], []any{"search", "index"}) {
			t.Errorf("0002 affected_services = %#v, want [search index]", records[1].Fields["affected_services"])
		}
		if records[1].Fields["owner"] != nil {
			t.Errorf("0002 owner = %#v, want nil", records[1].Fields["owner"])
		}
		if records[1].Fields["meta"] != nil {
			t.Errorf("0002 meta = %#v, want nil for mapping", records[1].Fields["meta"])
		}
	})

	t.Run("json omits fields when config declares none and still validates --fields", func(t *testing.T) {
		got := run(t, "query", "--binding", "--format", "json", "--dir", fixture(t, "ok-madr"))
		assertExit(t, got, 0)
		if strings.Contains(got.stdout, `"fields"`) {
			t.Errorf("json = %s, want fields omitted when none declared", got.stdout)
		}
		records := decodeJSON[[]render.Record](t, got.stdout)
		if records[0].Projections["accepted_unsuperseded"] != "true" {
			t.Errorf("projections = %+v, want accepted_unsuperseded=true", records[0].Projections)
		}

		bad := run(t, "query", "--binding", "--format", "json", "--fields", "unknown", "--dir", docsDir, "--config", cfgPath)
		assertExit(t, bad, 2)
	})
}

func TestQueryWhereFilters(t *testing.T) {
	dir := writeDocs(t, map[string]string{
		"docdag.yaml": strings.Join([]string{
			"fields:",
			"  tags: {}",
			"  owner: {}",
			"  note: {}",
			"period:",
			"  from: date",
			"  until: expires",
		}, "\n") + "\n",
		"docs/adr/0001-auth.md":   "---\ntitle: Auth\nstatus: accepted\ndate: 2025-01-01\ntags: [security, api]\nowner: platform\nnote: \"a:b=c\"\n---\n\n# Auth\n\nSee [[0004]].\n",
		"docs/adr/0002-cache.md":  "---\ntitle: Cache\nstatus: accepted\ndate: 2025-01-02\ntags: security\n---\n\n# Cache\n",
		"docs/adr/0003-legacy.md": "---\ntitle: Legacy\nstatus: accepted\ndate: 2025-01-03\ntags: [security, deprecated]\nexpires: 2026-06-01\nsupersedes:\n  - 0001\ndepends-on:\n  - 0002\n---\n\n# Legacy\n",
		"docs/adr/0004-ref.md":    "---\ntitle: Ref\nstatus: proposed\ndate: 2025-01-04\ntags: [api]\n---\n\n# Ref\n",
	})
	cfgPath := filepath.Join(dir, "docdag.yaml")
	docsDir := filepath.Join(dir, "docs", "adr")

	t.Run("each op and rule semantics", func(t *testing.T) {
		tests := []struct {
			name  string
			where []string
			want  []string
		}{
			{name: "eq case-insensitive", where: []string{"owner=eq:PLATFORM"}, want: nil},
			{name: "not holds when absent", where: []string{"owner=not:platform"}, want: []string{"0002", "0003"}},
			{name: "contains matches scalar as one-element list", where: []string{"tags=contains:SECURITY"}, want: []string{"0002", "0003"}},
			{name: "not_contains holds when absent or missing item", where: []string{"owner=not_contains:platform"}, want: []string{"0002", "0003"}},
			{name: "subset_of with comma-separated list", where: []string{"tags=subset_of:security,deprecated"}, want: []string{"0002", "0003"}},
			{name: "AND of two where flags including same key twice", where: []string{"tags=contains:security", "tags=not_contains:deprecated"}, want: []string{"0002"}},
			{name: "projection filter", where: []string{"accepted_unsuperseded=eq:true"}, want: []string{"0002", "0003"}},
			{name: "in_force respects as-of", where: []string{"in_force=eq:true"}, want: []string{"0002", "0003"}},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				args := []string{"query", "--binding", "--as-of", "2026-05-01", "--dir", docsDir, "--config", cfgPath}
				for _, w := range tt.where {
					args = append(args, "--where", w)
				}
				got := run(t, args...)
				assertExit(t, got, 0)
				assertLines(t, "where", lines(got.stdout), tt.want)
			})
		}
	})

	t.Run("in_force after expiry", func(t *testing.T) {
		got := run(t, "query", "--binding", "--as-of", "2026-07-01", "--where", "in_force=eq:true", "--dir", docsDir, "--config", cfgPath)
		assertExit(t, got, 0)
		assertLines(t, "where", lines(got.stdout), []string{"0002"})
	})

	t.Run("walk mode with include-refs and colon/equals in value", func(t *testing.T) {
		got := run(t, "query", "0003", "--descendants", "--where", "note=eq:a:b=c", "--dir", docsDir, "--config", cfgPath)
		assertExit(t, got, 0)
		assertLines(t, "walk where", lines(got.stdout), []string{"0001"})

		refs := run(t, "query", "0001", "--descendants", "--include-refs", "--where", "tags=contains:api", "--dir", docsDir, "--config", cfgPath)
		assertExit(t, refs, 0)
		assertLines(t, "walk include-refs where", lines(refs.stdout), []string{"0004 (reference)"})
	})

	t.Run("errors", func(t *testing.T) {
		t.Run("unknown key lists allowed keys", func(t *testing.T) {
			got := run(t, "query", "--binding", "--where", "bogus=eq:x", "--dir", docsDir, "--config", cfgPath)
			assertExit(t, got, 2)
			for _, want := range []string{"unknown --where key", "status", "tags", "accepted_unsuperseded", "in_force"} {
				if !strings.Contains(got.stderr, want) {
					t.Errorf("stderr = %q, want %q", got.stderr, want)
				}
			}
		})

		for _, expr := range []string{"status", "status=accepted", "=eq:accepted", "status=like:accepted"} {
			t.Run("malformed_"+expr, func(t *testing.T) {
				got := run(t, "query", "--binding", "--where", expr, "--dir", docsDir, "--config", cfgPath)
				assertExit(t, got, 2)
				for _, want := range []string{"key=op:value", "eq", "not", "contains", "not_contains", "subset_of"} {
					if !strings.Contains(got.stderr, want) {
						t.Errorf("stderr = %q, want %q", got.stderr, want)
					}
				}
			})
		}
	})
}

func TestQueryEnvelope(t *testing.T) {
	dir := gitRepo(t, map[string]string{
		"docs/adr/0001-first.md":  "---\ntitle: First\nstatus: accepted\ndate: 2025-01-01\n---\n\n# First\n",
		"docs/adr/0002-second.md": "---\ntitle: Second\nstatus: accepted\ndepends-on:\n  - 0001\ndate: 2025-02-01\n---\n\n# Second\n",
	})
	t.Chdir(dir)

	t.Run("binding default is bare array and envelope wraps exact elements", func(t *testing.T) {
		bare := run(t, "query", "--binding", "--format", "json", "--as-of", "2026-12-02")
		assertExit(t, bare, 0)
		if !strings.HasPrefix(strings.TrimSpace(bare.stdout), "[") {
			t.Fatalf("default json = %s, want bare JSON array", bare.stdout)
		}

		wrapped := run(t, "query", "--binding", "--format", "json", "--envelope", "--as-of", "2026-12-02", "--at", "HEAD")
		assertExit(t, wrapped, 0)
		env := decodeJSON[render.RecordsEnvelope](t, wrapped.stdout)
		if env.SchemaVersion != render.RecordsSchemaVersion {
			t.Errorf("schema_version = %d, want %d", env.SchemaVersion, render.RecordsSchemaVersion)
		}
		if env.PresetVersion != config.ADRPresetVersion || env.AsOf != "2026-12-02" || env.At != "HEAD" {
			t.Errorf("header = %+v", env)
		}
		var raw struct {
			Results json.RawMessage `json:"results"`
		}
		if err := json.Unmarshal([]byte(wrapped.stdout), &raw); err != nil {
			t.Fatalf("decode raw results: %v", err)
		}
		bareRecs := decodeJSON[[]render.Record](t, bare.stdout)
		envRecs := decodeJSON[[]render.Record](t, string(raw.Results))
		if !reflect.DeepEqual(envRecs, bareRecs) {
			t.Errorf("envelope results = %+v, want %+v", envRecs, bareRecs)
		}
	})

	t.Run("walk mode envelope carries empty results array", func(t *testing.T) {
		wrapped := run(t, "query", "0001", "--descendants", "--format", "json", "--envelope", "--as-of", "2026-12-02")
		assertExit(t, wrapped, 0)
		if !strings.Contains(wrapped.stdout, `"results": []`) {
			t.Errorf("envelope = %s, want empty results array", wrapped.stdout)
		}
	})

	t.Run("envelope without format json exits 2", func(t *testing.T) {
		for _, args := range [][]string{
			{"query", "--binding", "--envelope"},
			{"query", "--binding", "--format", "text", "--envelope"},
			{"query", "0001", "--envelope"},
		} {
			got := run(t, args...)
			assertExit(t, got, 2)
			if !strings.Contains(got.stderr, "--envelope requires --format json") {
				t.Errorf("stderr = %q, want usage message", got.stderr)
			}
		}
	})
}

func TestQueryWithoutAReferenceAnswersAsBinding(t *testing.T) {
	t.Chdir(gitRepo(t, map[string]string{
		"docs/adr/0001-first.md":  "---\ntitle: First\nstatus: superseded\ndate: 2025-01-01\n---\n\n# First\n",
		"docs/adr/0002-second.md": "---\ntitle: Second\nstatus: accepted\nsupersedes:\n  - 0001\ndate: 2025-02-01\n---\n\n# Second\n",
		"docs/adr/0003-draft.md":  "---\ntitle: Draft\nstatus: proposed\ndate: 2025-03-01\n---\n\n# Draft\n",
	}))

	t.Run("neither reference nor binding", func(t *testing.T) {
		got := run(t, "query")
		assertExit(t, got, 0)
		assertLines(t, "query", lines(got.stdout), []string{"0002"})
	})

	for _, flags := range [][]string{
		{"--fields", "id,title,status"},
		{"--where", "status=eq:accepted"},
		{"--where", "status=eq:proposed"},
		{"--format", "json"},
		{"--format", "json", "--envelope", "--as-of", "2026-12-02", "--at", "HEAD"},
		{"--as-of", "2026-12-02"},
		{"--at", "HEAD"},
		{"--dir", "docs/adr"},
		{"--envelope"},
		{"--fields", "colour"},
		{"--where", "bogus=eq:x"},
		{"--at", "no-such-ref"},
	} {
		t.Run(strings.Join(flags, " "), func(t *testing.T) {
			want := run(t, append([]string{"query", "--binding"}, flags...)...)
			got := run(t, append([]string{"query"}, flags...)...)
			if got != want {
				t.Errorf("query = %+v, want what query --binding answers: %+v", got, want)
			}
		})
	}
}

func TestQueryBindingOnCustomBindingCorpusWithoutSupersedes(t *testing.T) {
	cfg := strings.Join([]string{
		"edges:",
		"  - name: replaces",
		"    key: replaces",
		"    acyclic: true",
		"    direction: forward",
		"rules: []",
		"derived_edges: []",
		"projections:",
		"  - name: active",
		"    when:",
		"      not_inbound: replaces",
		"      attr:",
		"        status:",
		"          eq: accepted",
		"binding: active",
	}, "\n") + "\n"

	dir := writeDocs(t, map[string]string{
		"docdag.yaml":                  cfg,
		"docs/adr/0001-old.md":         "---\ntitle: Old\nstatus: accepted\ndate: 2025-01-01\n---\n\n# Old\n",
		"docs/adr/0002-replacement.md": "---\ntitle: Replacement\nstatus: accepted\nreplaces:\n  - \"0001\"\ndate: 2025-02-01\n---\n\n# Replacement\n",
		"docs/adr/0003-draft.md":       "---\ntitle: Draft\nstatus: proposed\ndate: 2025-03-01\n---\n\n# Draft\n",
	})
	t.Chdir(dir)

	got := run(t, "query", "--binding")
	assertExit(t, got, 0)
	assertLines(t, "custom binding", lines(got.stdout), []string{"0002"})

	gotJSON := run(t, "query", "--binding", "--format", "json", "--envelope")
	assertExit(t, gotJSON, 0)
	env := decodeJSON[render.RecordsEnvelope](t, gotJSON.stdout)
	if env.SchemaVersion != render.RecordsSchemaVersion || len(env.Results) != 1 || env.Results[0].ID != "0002" {
		t.Errorf("envelope = %+v, want [0002]", env)
	}
}
