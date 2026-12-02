package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"

	"github.com/Kaikei-e/DocDag/model"
)

// TestPresetYAMLRoundTrip holds each built-in preset to a marshal → load →
// DeepEqual cycle, and to byte-identical marshals across two calls. A
// configuration assembled in Go and written as docdag.yaml has to read back as
// the same value, and the bytes have to be deterministic so a CI regenerator
// can diff them.
func TestPresetYAMLRoundTrip(t *testing.T) {
	for _, tt := range []struct {
		name string
		cfg  Config
	}{
		{name: "adr", cfg: ADRPreset()},
		{name: "spec", cfg: SpecPreset()},
	} {
		t.Run(tt.name, func(t *testing.T) {
			first, err := yaml.Marshal(tt.cfg)
			if err != nil {
				t.Fatalf("Marshal: %v", err)
			}
			second, err := yaml.Marshal(tt.cfg)
			if err != nil {
				t.Fatalf("Marshal again: %v", err)
			}
			if string(first) != string(second) {
				t.Fatalf("Marshal is not deterministic:\n--- first ---\n%s\n--- second ---\n%s", first, second)
			}

			path := filepath.Join(t.TempDir(), DefaultConfigFile)
			if err := os.WriteFile(path, first, 0o600); err != nil {
				t.Fatalf("write: %v", err)
			}
			got, err := Load(path)
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if err := got.Validate(); err != nil {
				t.Fatalf("Validate after Load: %v", err)
			}
			if !reflect.DeepEqual(got, tt.cfg) {
				t.Fatalf("round-trip DeepEqual failed\n--- got ---\n%+v\n--- want ---\n%+v", got, tt.cfg)
			}
		})
	}
}

func TestSectionsYAMLRoundTrip(t *testing.T) {
	cfg := ADRPreset()
	cfg.Sections = &SectionsSpec{
		Required: []string{"Context", "Decision", "Consequences"},
		Level:    2,
		Ordered:  true,
		When:     &SectionsWhen{Status: []string{"accepted"}},
	}

	first, err := yaml.Marshal(cfg)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	second, err := yaml.Marshal(cfg)
	if err != nil {
		t.Fatalf("Marshal again: %v", err)
	}
	if string(first) != string(second) {
		t.Fatalf("Marshal is not deterministic:\n--- first ---\n%s\n--- second ---\n%s", first, second)
	}

	path := filepath.Join(t.TempDir(), DefaultConfigFile)
	if err := os.WriteFile(path, first, 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if err := got.Validate(); err != nil {
		t.Fatalf("Validate after Load: %v", err)
	}
	if !reflect.DeepEqual(got, cfg) {
		t.Fatalf("round-trip DeepEqual failed\n--- got ---\n%+v\n--- want ---\n%+v", got, cfg)
	}
}

func TestFieldsYAMLRoundTrip(t *testing.T) {
	cfg := ADRPreset()
	cfg.Fields = map[string]FieldSpec{
		"affected_services": {
			Type:     FieldTypeList,
			Required: true,
			MinItems: 1,
			OneOf:    []string{"alt-backend", "alt-notifier"},
		},
		"category": {Type: FieldTypeScalar, OneOf: []string{"architecture", "ops"}},
	}

	first, err := yaml.Marshal(cfg)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	path := filepath.Join(t.TempDir(), DefaultConfigFile)
	if err := os.WriteFile(path, first, 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if err := got.Validate(); err != nil {
		t.Fatalf("Validate after Load: %v", err)
	}
	if !reflect.DeepEqual(got, cfg) {
		t.Fatalf("round-trip DeepEqual failed\n--- got ---\n%+v\n--- want ---\n%+v", got, cfg)
	}
}

func TestEdgeOptionsYAMLRoundTrip(t *testing.T) {
	cfg := ADRPreset()
	cfg.Edges = append(cfg.Edges, EdgeSpec{
		Name:           "amends",
		Key:            "amends",
		Direction:      DirectionForward,
		Appendable:     true,
		RequireMention: string(model.SeverityWarn),
	})

	first, err := yaml.Marshal(cfg)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	path := filepath.Join(t.TempDir(), DefaultConfigFile)
	if err := os.WriteFile(path, first, 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if err := got.Validate(); err != nil {
		t.Fatalf("Validate after Load: %v", err)
	}
	if !reflect.DeepEqual(got, cfg) {
		t.Fatalf("round-trip DeepEqual failed\n--- got ---\n%+v\n--- want ---\n%+v", got, cfg)
	}
}

func TestEdgeConditionYAMLRoundTrip(t *testing.T) {
	tests := []struct {
		name string
		src  string
		want EdgeCondition
	}{
		{
			name: "scalar stays scalar",
			src:  "inbound: supersedes\n",
			want: EdgeCondition{Edge: "supersedes"},
		},
		{
			name: "default min collapses to scalar",
			src:  "inbound: {edge: supersedes, min: 1}\n",
			want: EdgeCondition{Edge: "supersedes"},
		},
		{
			name: "raised min stays a mapping",
			src:  "inbound: {edge: supersedes, min: 5}\n",
			want: EdgeCondition{Edge: "supersedes", Min: testInt(5)},
		},
		{
			name: "max stays a mapping",
			src:  "inbound: {edge: supersedes, max: 1}\n",
			want: EdgeCondition{Edge: "supersedes", Max: testInt(1)},
		},
		{
			name: "both bounds stay a mapping",
			src:  "inbound:\n  edge: supersedes\n  min: 2\n  max: 4\n",
			want: EdgeCondition{Edge: "supersedes", Min: testInt(2), Max: testInt(4)},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var first Condition
			if err := yaml.Unmarshal([]byte(tt.src), &first); err != nil {
				t.Fatalf("Unmarshal: %v", err)
			}
			out, err := yaml.Marshal(first)
			if err != nil {
				t.Fatalf("Marshal: %v", err)
			}
			if tt.want.scalarForm() {
				if strings.Contains(string(out), "edge:") {
					t.Fatalf("Marshal = %q, want the scalar form", out)
				}
			} else if !strings.Contains(string(out), "edge:") {
				t.Fatalf("Marshal = %q, want the mapping form", out)
			}
			var second Condition
			if err := yaml.Unmarshal(out, &second); err != nil {
				t.Fatalf("re-Unmarshal: %v", err)
			}
			if !reflect.DeepEqual(second.Inbound, tt.want) {
				t.Fatalf("inbound = %+v, want %+v", second.Inbound, tt.want)
			}
		})
	}
}

// TestConfigYAMLTagsCoverExportedFields refuses a new exported field that
// cannot survive a YAML round trip. A field without a yaml tag is silently
// dropped by Marshal and would make DeepEqual on presets pass while the
// generated file lost the value.
func TestConfigYAMLTagsCoverExportedFields(t *testing.T) {
	seen := map[reflect.Type]bool{}
	var missing []string
	var walk func(prefix string, typ reflect.Type)
	walk = func(prefix string, typ reflect.Type) {
		for typ.Kind() == reflect.Pointer {
			typ = typ.Elem()
		}
		switch typ.Kind() {
		case reflect.Struct:
			if seen[typ] {
				return
			}
			seen[typ] = true
			if typ.PkgPath() != "" && !strings.HasPrefix(typ.PkgPath(), "github.com/Kaikei-e/DocDag/") {
				return
			}
			for i := 0; i < typ.NumField(); i++ {
				field := typ.Field(i)
				if !field.IsExported() {
					continue
				}
				name := prefix + "." + field.Name
				if field.Tag.Get("yaml") == "" && field.Type != reflect.TypeFor[model.Severity]() {
					// model.Severity is a string alias used as a map value; the
					// map itself carries the yaml tag on Config.Structural.
					if typ == reflect.TypeFor[Config]() || typ.PkgPath() == "github.com/Kaikei-e/DocDag/config" {
						missing = append(missing, name)
					}
				}
				walk(name, field.Type)
			}
		case reflect.Slice, reflect.Array, reflect.Map:
			walk(prefix+"[]", typ.Elem())
			if typ.Kind() == reflect.Map {
				walk(prefix+"{}", typ.Key())
			}
		}
	}
	walk("Config", reflect.TypeFor[Config]())
	if len(missing) > 0 {
		t.Fatalf("exported fields without yaml tags: %s", strings.Join(missing, ", "))
	}
}

func TestExtendYAMLRoundTrip(t *testing.T) {
	tests := []struct {
		name  string
		file  Config
		base  Config
		check func(t *testing.T, resolved Config)
	}{
		{
			name: "adr extend with id, supersede_note and rule lint",
			base: ADRPreset(),
			file: Config{
				Preset:        PresetADR,
				ID:            `^RFC-\d{3}$`,
				SupersedeNote: "Superseded by {id} on {date}.",
				Extend: &ExtendSpec{
					Edges: []EdgeSpec{{Name: "amends", Key: "amends", Direction: DirectionForward}},
					Rules: []Rule{{
						Name:     "custom_rule",
						Severity: model.SeverityWarn,
						When:     Condition{Outbound: EdgeCondition{Edge: "amends"}},
						Message:  "amends another decision",
						Lint:     &RuleLint{Allow: []string{LintAllowSubsumed, LintAllowShadowed}},
					}},
					Projections: []ProjectionSpec{{
						Name: "amended",
						When: Condition{Inbound: EdgeCondition{Edge: "amends"}},
					}},
					PathConstraints: []PathConstraint{{
						Name:   "amend_leaf",
						Path:   []string{"amends", "^supersedes"},
						Equals: PathEqualsNone,
					}},
					Fields: map[string]FieldSpec{
						"owner": {Type: FieldTypeScalar, Required: true},
					},
					Structural: map[string]model.Severity{
						model.RuleMissingFrontmatter: model.SeverityError,
					},
				},
			},
			check: func(t *testing.T, resolved Config) {
				if resolved.Extend != nil {
					t.Errorf("resolved.Extend = %+v, want nil", resolved.Extend)
				}
				if len(resolved.Edges) != 3 || len(resolved.Rules) != 3 || len(resolved.Projections) != 2 || len(resolved.PathConstraints) != 1 {
					t.Errorf("extend entries not applied: edges=%d rules=%d projections=%d path_constraints=%d",
						len(resolved.Edges), len(resolved.Rules), len(resolved.Projections), len(resolved.PathConstraints))
				}
				if resolved.ID != `^RFC-\d{3}$` || resolved.SupersedeNote != "Superseded by {id} on {date}." {
					t.Errorf("ID=%q SupersedeNote=%q", resolved.ID, resolved.SupersedeNote)
				}
			},
		},
		{
			name: "spec extend with kinds",
			base: SpecPreset(),
			file: Config{
				Preset: PresetSpec,
				Extend: &ExtendSpec{
					Kinds: map[string]KindSpec{
						"note": {Dir: "spec/notes", ID: `^note-\d{3}$`},
					},
				},
			},
			check: func(t *testing.T, resolved Config) {
				if resolved.Extend != nil {
					t.Errorf("resolved.Extend = %+v, want nil", resolved.Extend)
				}
				if _, ok := resolved.Kind("note"); !ok {
					t.Errorf("resolved kinds missing note: %v", resolved.KindNames())
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			first, err := yaml.Marshal(tt.file)
			if err != nil {
				t.Fatalf("Marshal: %v", err)
			}
			second, err := yaml.Marshal(tt.file)
			if err != nil {
				t.Fatalf("Marshal again: %v", err)
			}
			if string(first) != string(second) {
				t.Fatalf("Marshal is not deterministic:\n--- first ---\n%s\n--- second ---\n%s", first, second)
			}

			path := filepath.Join(t.TempDir(), DefaultConfigFile)
			if err := os.WriteFile(path, first, 0o600); err != nil {
				t.Fatalf("write: %v", err)
			}
			got, err := Load(path)
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if !reflect.DeepEqual(got, tt.file) {
				t.Fatalf("written file round-trip mismatch\n--- got ---\n%+v\n--- want ---\n%+v", got, tt.file)
			}

			gotBytes, err := LoadBytes(first, DefaultConfigFile)
			if err != nil {
				t.Fatalf("LoadBytes: %v", err)
			}
			if !reflect.DeepEqual(gotBytes, tt.file) {
				t.Fatalf("LoadBytes round-trip mismatch\n--- got ---\n%+v\n--- want ---\n%+v", gotBytes, tt.file)
			}

			resolved, err := ResolveBytes(first, Options{Root: t.TempDir()})
			if err != nil {
				t.Fatalf("ResolveBytes: %v", err)
			}
			tt.check(t, resolved)

			// Resolved config also round-trips cleanly with Extend cleared.
			resYAML, err := yaml.Marshal(resolved)
			if err != nil {
				t.Fatalf("Marshal resolved: %v", err)
			}
			if strings.Contains(string(resYAML), "extend:") {
				t.Fatalf("resolved YAML still contains extend:\n%s", resYAML)
			}
			reloaded, err := LoadBytes(resYAML, DefaultConfigFile)
			if err != nil {
				t.Fatalf("LoadBytes resolved: %v", err)
			}
			if err := reloaded.Validate(); err != nil {
				t.Fatalf("Validate resolved: %v", err)
			}
			if !reflect.DeepEqual(reloaded, resolved) {
				t.Fatalf("resolved round-trip mismatch\n--- got ---\n%+v\n--- want ---\n%+v", reloaded, resolved)
			}
		})
	}
}

func TestSingleKindIDRuleLintAndSupersedeNoteYAMLRoundTrip(t *testing.T) {
	cfg := ADRPreset()
	cfg.ID = `^RFC-\d{3}$`
	cfg.SupersedeNote = "Superseded by {id} on {date}."
	cfg.Rules[0].Lint = &RuleLint{Allow: []string{LintAllowSubsumed}}
	cfg.Rules[1].Lint = &RuleLint{Allow: []string{LintAllowShadowed}}

	first, err := yaml.Marshal(cfg)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	second, err := yaml.Marshal(cfg)
	if err != nil {
		t.Fatalf("Marshal again: %v", err)
	}
	if string(first) != string(second) {
		t.Fatalf("Marshal is not deterministic")
	}

	got, err := LoadBytes(first, DefaultConfigFile)
	if err != nil {
		t.Fatalf("LoadBytes: %v", err)
	}
	if err := got.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if !reflect.DeepEqual(got, cfg) {
		t.Fatalf("round-trip mismatch\n--- got ---\n%+v\n--- want ---\n%+v", got, cfg)
	}
}
