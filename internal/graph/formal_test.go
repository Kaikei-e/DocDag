package graph

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Kaikei-e/DocDag/config"
	"github.com/Kaikei-e/DocDag/model"
)

type formalVectorFile struct {
	Vectors []formalVector `json:"vectors"`
}

type formalVector struct {
	Name          string          `json:"name"`
	Conjunct      []formalLiteral `json:"conjunct"`
	ExpectedUnsat bool            `json:"expected_unsat"`
	Environments  []formalEnvCase `json:"environments"`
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

func TestFormalVectorsRuntime(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "lint", "testdata", "formal", "vectors.json"))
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

	// Keep StatusField away from vector keys so runtime virtuals never shadow test data.
	cfg := config.Config{StatusField: "_formal_unused_status"}

	for _, vec := range file.Vectors {
		t.Run(vec.Name, func(t *testing.T) {
			cond := buildFormalCondition(t, vec.Conjunct)
			for _, env := range vec.Environments {
				t.Run(env.Name, func(t *testing.T) {
					node := &model.Node{
						ID:    "0001",
						Attrs: buildFormalAttrs(t, env.Attrs),
					}
					g := model.NewGraph()
					g.Nodes[node.ID] = node

					gotCond := MatchCondition(g, cfg, cond, node.ID, time.Time{})
					if gotCond != env.ExpectedMatch {
						t.Errorf("MatchCondition = %v, want %v", gotCond, env.ExpectedMatch)
					}

					ctx := newEvalContext(g, cfg, time.Time{})
					gotDirect := evalFormalConjunctDirect(t, ctx, node, vec.Conjunct)
					if gotDirect != env.ExpectedMatch {
						t.Errorf("direct matchAttr = %v, want %v", gotDirect, env.ExpectedMatch)
					}
				})
			}
		})
	}
}

func buildFormalAttrs(t *testing.T, attrs []formalAttr) map[string]any {
	t.Helper()
	out := make(map[string]any, len(attrs))
	for _, a := range attrs {
		switch a.Kind {
		case "scalar":
			out[a.Key] = a.Scalar
		case "list":
			// model.Node.AttrList requires []any (as YAML decoding produces), not []string.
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
	// Chain literals via single-element AnyOf because Condition.Attr holds one clause per key.
	cond := atomCond(lits[len(lits)-1])
	for i := len(lits) - 2; i >= 0; i-- {
		outer := atomCond(lits[i])
		outer.AnyOf = []config.Condition{cond}
		cond = outer
	}
	return cond
}

func evalFormalConjunctDirect(t *testing.T, ctx evalContext, node *model.Node, lits []formalLiteral) bool {
	t.Helper()
	for _, lit := range lits {
		want, neg := buildFormalAtom(t, lit)
		matched := ctx.matchAttr(node, lit.Key, want)
		if neg {
			matched = !matched
		}
		if !matched {
			return false
		}
	}
	return true
}
