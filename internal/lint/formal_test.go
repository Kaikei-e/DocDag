package lint

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Kaikei-e/DocDag/config"
	"github.com/Kaikei-e/DocDag/internal/graph"
	"github.com/Kaikei-e/DocDag/model"
)

type formalVectorFile struct {
	Vectors []formalVector `json:"vectors"`
}

type formalVector struct {
	Name          string           `json:"name"`
	KeyShapes     []formalKeyShape `json:"key_shapes"`
	Conjunct      []formalLiteral  `json:"conjunct"`
	ExpectedUnsat bool             `json:"expected_unsat"`
	Environments  []formalEnvCase  `json:"environments"`
}

type formalKeyShape struct {
	Key        string   `json:"key"`
	Scalar     bool     `json:"scalar"`
	NeverEmpty bool     `json:"never_empty"`
	Domain     []string `json:"domain"`
}

type formalLiteral struct {
	Op     string   `json:"op"`
	Key    string   `json:"key"`
	Value  string   `json:"value"`
	Values []string `json:"values"`
}

type formalEnvCase struct {
	Name          string       `json:"name"`
	Attrs         []formalAttr `json:"attrs"`
	ExpectedMatch bool         `json:"expected_match"`
}

type formalAttr struct {
	Key    string   `json:"key"`
	Kind   string   `json:"kind"`
	Scalar string   `json:"scalar"`
	List   []string `json:"list"`
}

func TestFormalVectorsLint(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "formal", "vectors.json"))
	if err != nil {
		t.Fatalf("read formal vectors: %v", err)
	}
	var file formalVectorFile
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatalf("decode formal vectors: %v", err)
	}
	if len(file.Vectors) == 0 {
		t.Fatal("formal vectors file is empty")
	}

	for _, vec := range file.Vectors {
		t.Run(vec.Name, func(t *testing.T) {
			cfg := buildFormalConfig(t, vec.KeyShapes)
			a := analyzer{cfg: cfg}
			assertFormalKeyShapes(t, a, vec.KeyShapes)

			conj := buildFormalConjunct(t, vec.Conjunct)

			// unsatisfiable combines contradictoryLiterals (which owns contains+not_contains)
			// with contradictoryAttrs; on single-kind attr-only conjuncts it is the complete
			// attribute UNSAT decision procedure.
			reason, unsat := a.unsatisfiable(conj, nil)
			if unsat != vec.ExpectedUnsat {
				t.Errorf("unsatisfiable = %v (%q), want %v", unsat, reason, vec.ExpectedUnsat)
			}

			// Directly verify soundness of contradictoryAttrs as well.
			attrReason, attrUnsat := a.contradictoryAttrs(conj, nil)
			if attrUnsat && !vec.ExpectedUnsat {
				t.Errorf("contradictoryAttrs = true (%q), want false", attrReason)
			}

			cond := buildFormalCondition(t, vec.Conjunct)
			for _, env := range vec.Environments {
				t.Run(env.Name, func(t *testing.T) {
					node := &model.Node{
						ID:    "0001",
						Attrs: buildFormalAttrs(t, env.Attrs),
					}
					g := model.NewGraph()
					g.Nodes[node.ID] = node

					matched := graph.MatchCondition(g, cfg, cond, node.ID, time.Time{})
					if (unsat || attrUnsat) && matched {
						t.Errorf("soundness violation: checker reported UNSAT (%q / %q) but runtime matched", reason, attrReason)
					}
					if matched != env.ExpectedMatch {
						t.Errorf("MatchCondition = %v, want %v", matched, env.ExpectedMatch)
					}
				})
			}
		})
	}
}

func buildFormalConfig(t *testing.T, shapes []formalKeyShape) config.Config {
	t.Helper()
	fields := make(map[string]config.FieldSpec, len(shapes))
	for _, ks := range shapes {
		var spec config.FieldSpec
		if ks.Scalar {
			if !ks.NeverEmpty {
				t.Fatalf("scalar key %q must set never_empty=true to match Go keyShape", ks.Key)
			}
			spec.Type = config.FieldTypeScalar
		} else {
			spec.Type = config.FieldTypeList
			if ks.NeverEmpty {
				spec.MinItems = 1
			}
		}
		if len(ks.Domain) > 0 {
			spec.OneOf = slices.Clone(ks.Domain)
		}
		fields[ks.Key] = spec
	}
	// Keep StatusField away from vector keys so keyShape reads only cfg.Fields.
	return config.Config{
		StatusField: "_formal_unused_status",
		Fields:      fields,
	}
}

func assertFormalKeyShapes(t *testing.T, a analyzer, shapes []formalKeyShape) {
	t.Helper()
	for _, ks := range shapes {
		scalar, neverEmpty := a.keyShape(ks.Key, nil)
		if scalar != ks.Scalar || neverEmpty != ks.NeverEmpty {
			t.Fatalf("keyShape(%q) = (%v, %v), want (%v, %v)",
				ks.Key, scalar, neverEmpty, ks.Scalar, ks.NeverEmpty)
		}
		dom, closed := a.domainForKinds(ks.Key, nil)
		wantClosed := len(ks.Domain) > 0
		if closed != wantClosed || !slices.Equal(dom, ks.Domain) {
			t.Fatalf("domainForKinds(%q) = (%v, %v), want (%v, %v)",
				ks.Key, dom, closed, ks.Domain, wantClosed)
		}
	}
}

func buildFormalAtom(t *testing.T, lit formalLiteral) (config.AttrCondition, bool) {
	t.Helper()
	v := lit.Value
	switch lit.Op {
	case "eq":
		return config.AttrCondition{Eq: &v}, false
	case "not":
		return config.AttrCondition{Not: &v}, false
	case "contains":
		return config.AttrCondition{Contains: &v}, false
	case "not_contains":
		return config.AttrCondition{NotContains: &v}, false
	case "subset_of":
		vals := lit.Values
		if vals == nil {
			vals = []string{}
		}
		return config.AttrCondition{SubsetOf: vals}, false
	case "not_subset_of":
		vals := lit.Values
		if vals == nil {
			vals = []string{}
		}
		return config.AttrCondition{SubsetOf: vals}, true
	default:
		t.Fatalf("unknown literal op %q", lit.Op)
		return config.AttrCondition{}, false
	}
}

func buildFormalConjunct(t *testing.T, lits []formalLiteral) conjunct {
	t.Helper()
	out := make([]literal, 0, len(lits))
	for _, fl := range lits {
		want, neg := buildFormalAtom(t, fl)
		l, ok := attrLiteral(fl.Key, want)
		if !ok {
			t.Fatalf("attrLiteral(%q, %+v) returned false", fl.Key, want)
		}
		if neg {
			l = negated(l)
		}
		out = append(out, l)
	}
	return newConjunct(out)
}

func buildFormalCondition(t *testing.T, lits []formalLiteral) config.Condition {
	t.Helper()
	if len(lits) == 0 {
		return config.Condition{}
	}
	atomCond := func(lit formalLiteral) config.Condition {
		want, neg := buildFormalAtom(t, lit)
		c := config.Condition{Attr: map[string]config.AttrCondition{lit.Key: want}}
		if neg {
			return config.Condition{Not: &c}
		}
		return c
	}
	cond := atomCond(lits[len(lits)-1])
	for i := len(lits) - 2; i >= 0; i-- {
		outer := atomCond(lits[i])
		outer.AnyOf = []config.Condition{cond}
		cond = outer
	}
	return cond
}

func buildFormalAttrs(t *testing.T, attrs []formalAttr) map[string]any {
	t.Helper()
	out := make(map[string]any, len(attrs))
	for _, a := range attrs {
		switch a.Kind {
		case "scalar":
			out[a.Key] = a.Scalar
		case "list":
			items := make([]any, len(a.List))
			for i, s := range a.List {
				items[i] = s
			}
			out[a.Key] = items
		default:
			t.Fatalf("unknown attr kind %q for key %q", a.Kind, a.Key)
		}
	}
	return out
}
