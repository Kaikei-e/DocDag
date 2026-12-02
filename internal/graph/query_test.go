package graph

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Kaikei-e/DocDag/config"
	"github.com/Kaikei-e/DocDag/internal/parse"
	"github.com/Kaikei-e/DocDag/model"
)

func TestResolve(t *testing.T) {
	tests := []struct {
		name  string
		graph *model.Graph
		id    string
		want  []string
	}{
		{
			name: "a document nothing supersedes resolves to itself",
			graph: testGraph(
				[]*model.Node{testNode("0001", config.StatusAccepted)},
				nil,
				nil,
			),
			id:   "0001",
			want: []string{"0001"},
		},
		{
			name:  "a chain resolves to the sink",
			graph: testSupersedesChain(),
			id:    "0001",
			want:  []string{"0003"},
		},
		{
			name:  "a mid-chain document resolves to the same sink",
			graph: testSupersedesChain(),
			id:    "0002",
			want:  []string{"0003"},
		},
		{
			name:  "the sink resolves to itself",
			graph: testSupersedesChain(),
			id:    "0003",
			want:  []string{"0003"},
		},
		{
			name: "fan-in converges on the single successor",
			graph: testGraph(
				[]*model.Node{
					testNode("0001", config.StatusSuperseded),
					testNode("0002", config.StatusSuperseded),
					testNode("0003", config.StatusAccepted),
				},
				[]model.Edge{
					testEdge("0003", "0001", config.EdgeSupersedes),
					testEdge("0003", "0002", config.EdgeSupersedes),
				},
				nil,
			),
			id:   "0001",
			want: []string{"0003"},
		},
		{
			name:  "a diamond reports the shared sink once",
			graph: testSupersedesDiamond(),
			id:    "0001",
			want:  []string{"0004"},
		},
		{
			name: "two independent successors are both reported, sorted",
			graph: testGraph(
				[]*model.Node{
					testNode("0001", config.StatusSuperseded),
					testNode("0002", config.StatusAccepted),
					testNode("0003", config.StatusAccepted),
				},
				[]model.Edge{
					testEdge("0003", "0001", config.EdgeSupersedes),
					testEdge("0002", "0001", config.EdgeSupersedes),
				},
				nil,
			),
			id:   "0001",
			want: []string{"0002", "0003"},
		},
		{
			name: "edges of another type are not followed",
			graph: testGraph(
				[]*model.Node{testNode("0001", config.StatusAccepted), testNode("0002", config.StatusAccepted)},
				[]model.Edge{testEdge("0002", "0001", config.EdgeDependsOn)},
				nil,
			),
			id:   "0001",
			want: []string{"0001"},
		},
		{
			name: "derived successors are followed like structured ones",
			graph: testGraph(
				[]*model.Node{testNode("0001", config.StatusSuperseded), testNode("0002", config.StatusAccepted)},
				[]model.Edge{testDerivedEdge("0002", "0001", config.EdgeSupersedes)},
				nil,
			),
			id:   "0001",
			want: []string{"0002"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Resolve(tt.graph, model.ID(tt.id), config.EdgeSupersedes)
			if err != nil {
				t.Fatalf("Resolve: %v", err)
			}
			testAssertIDs(t, "Resolve", got, testIDs(tt.want...))
		})
	}
}

func TestResolveErrors(t *testing.T) {
	t.Run("an unknown id is reported", func(t *testing.T) {
		_, err := Resolve(testSupersedesChain(), "0099", config.EdgeSupersedes)

		if !errors.Is(err, model.ErrUnknownID) {
			t.Fatalf("error = %v, want %v", err, model.ErrUnknownID)
		}
	})

	t.Run("a cycle is reported instead of walked forever", func(t *testing.T) {
		g := testSupersedesCycle()

		var err error
		testMustNotHang(t, 5*time.Second, func() { _, err = Resolve(g, "0001", config.EdgeSupersedes) })

		if !errors.Is(err, model.ErrCycle) {
			t.Fatalf("error = %v, want %v", err, model.ErrCycle)
		}
	})
}

func TestResolveOnDeepChain(t *testing.T) {
	const n = 10000
	g := testDeepChainGraph(n)

	var (
		got []model.ID
		err error
	)
	testMustNotHang(t, 30*time.Second, func() {
		got, err = Resolve(g, model.ID(testChainID(0)), config.EdgeSupersedes)
	})

	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	testAssertIDs(t, "Resolve", got, testIDs(testChainID(n-1)))
}

func TestAncestorsAndDescendants(t *testing.T) {
	g := testMixedFixture()

	tests := []struct {
		name      string
		direction Direction
		id        string
		types     []model.EdgeType
		want      []string
	}{
		{
			name:      "descendants follow every typed edge forwards",
			direction: DirectionDescendants,
			id:        "0004",
			want:      []string{"0001", "0002", "0003"},
		},
		{
			name:      "ancestors follow every typed edge backwards",
			direction: DirectionAncestors,
			id:        "0002",
			want:      []string{"0003", "0004"},
		},
		{
			name:      "descendants filter by edge type",
			direction: DirectionDescendants,
			id:        "0004",
			types:     []model.EdgeType{config.EdgeDependsOn},
			want:      []string{"0003"},
		},
		{
			name:      "ancestors filter by edge type",
			direction: DirectionAncestors,
			id:        "0002",
			types:     []model.EdgeType{config.EdgeSupersedes},
			want:      []string{"0003"},
		},
		{
			name:      "a sink has no descendants",
			direction: DirectionDescendants,
			id:        "0001",
			want:      nil,
		},
		{
			name:      "a source has no ancestors",
			direction: DirectionAncestors,
			id:        "0004",
			want:      nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var (
				got []model.ID
				err error
			)
			if tt.direction == DirectionAncestors {
				got, err = Ancestors(g, model.ID(tt.id), tt.types...)
			} else {
				got, err = Descendants(g, model.ID(tt.id), tt.types...)
			}
			if err != nil {
				t.Fatalf("query: %v", err)
			}
			testAssertIDs(t, "reachable", got, testIDs(tt.want...))
		})
	}
}

func TestAncestorsAndDescendantsEdgeCases(t *testing.T) {
	t.Run("an unknown id is reported by both directions", func(t *testing.T) {
		g := testMixedFixture()

		if _, err := Ancestors(g, "0099"); !errors.Is(err, model.ErrUnknownID) {
			t.Errorf("Ancestors error = %v, want %v", err, model.ErrUnknownID)
		}
		if _, err := Descendants(g, "0099"); !errors.Is(err, model.ErrUnknownID) {
			t.Errorf("Descendants error = %v, want %v", err, model.ErrUnknownID)
		}
	})

	t.Run("a cycle terminates and never reports the start node", func(t *testing.T) {
		g := testSupersedesCycle()

		var (
			got []model.ID
			err error
		)
		testMustNotHang(t, 5*time.Second, func() { got, err = Descendants(g, "0001") })

		if err != nil {
			t.Fatalf("Descendants: %v", err)
		}
		testAssertIDs(t, "Descendants", got, testIDs("0002", "0003"))
	})

	t.Run("results are sorted and exclude the start node", func(t *testing.T) {
		g := testSupersedesDiamond()

		got, err := Descendants(g, "0004", config.EdgeSupersedes)
		if err != nil {
			t.Fatalf("Descendants: %v", err)
		}
		testAssertIDs(t, "Descendants", got, testIDs("0001", "0002", "0003"))
	})

	t.Run("edges to unknown documents are not reachable results", func(t *testing.T) {
		g := testGraph(
			[]*model.Node{testNode("0002", config.StatusAccepted)},
			[]model.Edge{testEdge("0002", "0099", config.EdgeSupersedes)},
			nil,
		)

		got, err := Descendants(g, "0002")
		if err != nil {
			t.Fatalf("Descendants: %v", err)
		}
		testAssertIDs(t, "Descendants", got, nil)
	})
}

func TestQuery(t *testing.T) {
	g := testQueryFixture()

	t.Run("typed results carry the typed layer", func(t *testing.T) {
		got, err := Query(g, "0002", QueryOptions{Direction: DirectionDescendants})
		if err != nil {
			t.Fatalf("Query: %v", err)
		}
		want := []QueryResult{{ID: "0001", Layer: LayerTyped}}
		if !slices.Equal(got, want) {
			t.Fatalf("Query = %+v, want %+v", got, want)
		}
	})

	t.Run("ancestors direction walks the other way", func(t *testing.T) {
		got, err := Query(g, "0002", QueryOptions{Direction: DirectionAncestors})
		if err != nil {
			t.Fatalf("Query: %v", err)
		}
		want := []QueryResult{
			{ID: "0003", Layer: LayerTyped},
			{ID: "0004", Layer: LayerTyped},
		}
		if !slices.Equal(got, want) {
			t.Fatalf("Query = %+v, want %+v", got, want)
		}
	})

	t.Run("edge type filter applies to the typed layer", func(t *testing.T) {
		got, err := Query(g, "0002", QueryOptions{
			Direction: DirectionAncestors,
			Types:     []model.EdgeType{config.EdgeSupersedes},
		})
		if err != nil {
			t.Fatalf("Query: %v", err)
		}
		want := []QueryResult{{ID: "0003", Layer: LayerTyped}}
		if !slices.Equal(got, want) {
			t.Fatalf("Query = %+v, want %+v", got, want)
		}
	})

	t.Run("reference neighbours are overlaid only when asked for", func(t *testing.T) {
		got, err := Query(g, "0002", QueryOptions{Direction: DirectionDescendants, IncludeRefs: true})
		if err != nil {
			t.Fatalf("Query: %v", err)
		}
		want := []QueryResult{
			{ID: "0001", Layer: LayerTyped},
			{ID: "0004", Layer: LayerReference},
		}
		if !slices.Equal(got, want) {
			t.Fatalf("Query = %+v, want %+v (typed results first, then reference, each sorted)", got, want)
		}
	})

	t.Run("a document reached through both layers is reported once as typed", func(t *testing.T) {
		got, err := Query(g, "0002", QueryOptions{Direction: DirectionDescendants, IncludeRefs: true})
		if err != nil {
			t.Fatalf("Query: %v", err)
		}
		seen := map[model.ID]int{}
		for _, r := range got {
			seen[r.ID]++
		}
		if seen["0001"] != 1 {
			t.Fatalf("0001 appears %d times in %+v, want once", seen["0001"], got)
		}
	})

	t.Run("an unknown id is reported", func(t *testing.T) {
		if _, err := Query(g, "0099", QueryOptions{Direction: DirectionDescendants}); !errors.Is(err, model.ErrUnknownID) {
			t.Fatalf("error = %v, want %v", err, model.ErrUnknownID)
		}
	})

	t.Run("an unset direction is an error rather than a silent default", func(t *testing.T) {
		if _, err := Query(g, "0002", QueryOptions{}); err == nil {
			t.Fatal("error = nil, want a direction error")
		}
	})
}

func TestReferenceNeighbors(t *testing.T) {
	g := testQueryFixture()

	t.Run("outbound links are neighbours", func(t *testing.T) {
		testAssertIDs(t, "ReferenceNeighbors(0002)", ReferenceNeighbors(g, "0002"), testIDs("0001", "0004"))
	})

	t.Run("inbound backlinks are neighbours too", func(t *testing.T) {
		testAssertIDs(t, "ReferenceNeighbors(0004)", ReferenceNeighbors(g, "0004"), testIDs("0002"))
	})

	t.Run("duplicate links collapse", func(t *testing.T) {
		dup := testGraph(
			[]*model.Node{testNode("0001", config.StatusAccepted), testNode("0002", config.StatusAccepted)},
			nil,
			[]model.Edge{testRefEdge("0002", "0001"), testRefEdge("0002", "0001"), testRefEdge("0001", "0002")},
		)

		testAssertIDs(t, "ReferenceNeighbors(0002)", ReferenceNeighbors(dup, "0002"), testIDs("0001"))
	})

	t.Run("a document without reference links has no neighbours", func(t *testing.T) {
		testAssertIDs(t, "ReferenceNeighbors(0003)", ReferenceNeighbors(g, "0003"), nil)
	})
}

func TestBinding(t *testing.T) {
	cfg := config.ADRPreset()
	g := testGraph(
		[]*model.Node{
			testNode("0001", config.StatusSuperseded),
			testNode("0002", config.StatusAccepted),
			testNode("0003", config.StatusProposed),
			testNode("0004", "Accepted"),
			testNode("0005", config.StatusAccepted),
		},
		[]model.Edge{
			testEdge("0002", "0001", config.EdgeSupersedes),
			testEdge("0002", "0005", config.EdgeSupersedes),
			testEdge("0004", "0003", config.EdgeDependsOn),
		},
		nil,
	)

	tests := []struct {
		name string
		id   string
		want bool
	}{
		{name: "accepted without inbound supersedes is binding", id: "0002", want: true},
		{name: "superseded is not binding", id: "0001", want: false},
		{name: "proposed is not binding", id: "0003", want: false},
		{name: "the status comparison is case-insensitive", id: "0004", want: true},
		{name: "accepted with an inbound supersedes edge is not binding", id: "0005", want: false},
		{name: "an unknown id is not binding", id: "0099", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Binding(g, cfg, model.ID(tt.id), testAsOf); got != tt.want {
				t.Fatalf("Binding(%s) = %v, want %v", tt.id, got, tt.want)
			}
		})
	}

	t.Run("BindingSet lists every binding document sorted", func(t *testing.T) {
		testAssertIDs(t, "BindingSet", BindingSet(g, cfg, testAsOf), testIDs("0002", "0004"))
	})

	t.Run("BindingSet is empty when nothing is accepted", func(t *testing.T) {
		none := testGraph([]*model.Node{testNode("0001", config.StatusProposed)}, nil, nil)

		testAssertIDs(t, "BindingSet", BindingSet(none, cfg, testAsOf), nil)
	})

	t.Run("a status that only opens with a vocabulary word is not binding", func(t *testing.T) {
		prose := testGraph([]*model.Node{testNode("0001", "accepted by the architecture board")}, nil, nil)

		testAssertIDs(t, "BindingSet", BindingSet(prose, cfg, testAsOf), nil)
	})
}

func TestResolveNeverNamesADocumentTheCorpusDoesNotHold(t *testing.T) {
	t.Run("a reference to an unknown successor resolves to the document itself", func(t *testing.T) {
		g := testGraph(
			[]*model.Node{testNode("0007", config.StatusSuperseded)},
			[]model.Edge{testDerivedEdge("0099", "0007", config.EdgeSupersedes)},
			nil,
		)

		got, err := Resolve(g, "0007", config.EdgeSupersedes)
		if err != nil {
			t.Fatalf("Resolve: %v", err)
		}
		testAssertIDs(t, "Resolve(0007)", got, testIDs("0007"))
	})

	t.Run("a chain stops at its last known document", func(t *testing.T) {
		g := testGraph(
			[]*model.Node{testNode("0001", config.StatusSuperseded), testNode("0002", config.StatusSuperseded)},
			[]model.Edge{
				testEdge("0002", "0001", config.EdgeSupersedes),
				testDerivedEdge("0099", "0002", config.EdgeSupersedes),
			},
			nil,
		)

		got, err := Resolve(g, "0001", config.EdgeSupersedes)
		if err != nil {
			t.Fatalf("Resolve: %v", err)
		}
		testAssertIDs(t, "Resolve(0001)", got, testIDs("0002"))
	})
}

func testSupersedesChain() *model.Graph {
	return testGraph(
		[]*model.Node{
			testNode("0001", config.StatusSuperseded),
			testNode("0002", config.StatusSuperseded),
			testNode("0003", config.StatusAccepted),
		},
		[]model.Edge{
			testEdge("0002", "0001", config.EdgeSupersedes),
			testEdge("0003", "0002", config.EdgeSupersedes),
		},
		nil,
	)
}

// testSupersedesDiamond has 0001 replaced twice and both replacements replaced
// by 0004, so resolution has to deduplicate the converged sink.
func testSupersedesDiamond() *model.Graph {
	return testGraph(
		[]*model.Node{
			testNode("0001", config.StatusSuperseded),
			testNode("0002", config.StatusSuperseded),
			testNode("0003", config.StatusSuperseded),
			testNode("0004", config.StatusAccepted),
		},
		[]model.Edge{
			testEdge("0002", "0001", config.EdgeSupersedes),
			testEdge("0003", "0001", config.EdgeSupersedes),
			testEdge("0004", "0002", config.EdgeSupersedes),
			testEdge("0004", "0003", config.EdgeSupersedes),
		},
		nil,
	)
}

func testSupersedesCycle() *model.Graph {
	return testGraph(
		[]*model.Node{
			testNode("0001", config.StatusSuperseded),
			testNode("0002", config.StatusSuperseded),
			testNode("0003", config.StatusSuperseded),
		},
		[]model.Edge{
			testEdge("0001", "0002", config.EdgeSupersedes),
			testEdge("0002", "0003", config.EdgeSupersedes),
			testEdge("0003", "0001", config.EdgeSupersedes),
		},
		nil,
	)
}

// testMixedFixture chains supersedes 0003 -> 0002 -> 0001 and hangs a depends-on
// edge 0004 -> 0003 off it, so edge-type filters have something to filter.
func testMixedFixture() *model.Graph {
	return testGraph(
		[]*model.Node{
			testNode("0001", config.StatusSuperseded),
			testNode("0002", config.StatusSuperseded),
			testNode("0003", config.StatusAccepted),
			testNode("0004", config.StatusAccepted),
		},
		[]model.Edge{
			testEdge("0002", "0001", config.EdgeSupersedes),
			testEdge("0003", "0002", config.EdgeSupersedes),
			testEdge("0004", "0003", config.EdgeDependsOn),
		},
		nil,
	)
}

func testQueryFixture() *model.Graph {
	g := testMixedFixture()
	g.RefEdges = []model.Edge{
		testRefEdge("0002", "0004"),
		testRefEdge("0002", "0001"),
	}
	return g
}

func testDeepChainGraph(n int) *model.Graph {
	nodes := make([]*model.Node, 0, n)
	edges := make([]model.Edge, 0, n-1)
	for i := 0; i < n; i++ {
		nodes = append(nodes, testNode(testChainID(i), config.StatusSuperseded))
	}
	for i := 0; i+1 < n; i++ {
		edges = append(edges, testEdge(testChainID(i+1), testChainID(i), config.EdgeSupersedes))
	}
	return testGraph(nodes, edges, nil)
}

func TestBindingSetAnswersTheBuiltInDefinition(t *testing.T) {
	// A configuration that clears its projections or names no binding falls back
	// on the exact same definition as the ADR preset's projection on every
	// corpus the repository carries.
	cfg := config.ADRPreset()
	fallback := config.ADRPreset()
	fallback.Projections = nil
	fallback.Binding = ""
	for _, name := range testFixtureNames(t) {
		t.Run(name, func(t *testing.T) {
			g, _ := testFixtureGraph(t, name)

			want := BindingSet(g, cfg, testAsOf)
			testAssertIDs(t, "BindingSet", BindingSet(g, fallback, testAsOf), want)
			for _, id := range g.NodeIDs() {
				if got, expected := Binding(g, fallback, id, testAsOf), Binding(g, cfg, id, testAsOf); got != expected {
					t.Fatalf("Binding(%s) = %v, want %v", id, got, expected)
				}
			}
		})
	}
}

func TestBindingWithoutABindingProjection(t *testing.T) {
	g := testGraph(
		[]*model.Node{
			testNode("0001", config.StatusSuperseded),
			testNode("0002", config.StatusAccepted),
			testNode("0003", config.StatusProposed),
		},
		[]model.Edge{testEdge("0002", "0001", config.EdgeSupersedes)},
		nil,
	)

	t.Run("a configuration that cleared its projections falls back", func(t *testing.T) {
		cleared := config.ADRPreset()
		cleared.Projections = []config.ProjectionSpec{}

		testAssertIDs(t, "BindingSet", BindingSet(g, cleared, testAsOf), testIDs("0002"))
		if !Binding(g, cleared, "0002", testAsOf) || Binding(g, cleared, "0001", testAsOf) {
			t.Fatal("Binding disagrees with the built-in definition")
		}
	})

	t.Run("a configuration naming no binding falls back", func(t *testing.T) {
		unnamed := config.ADRPreset()
		unnamed.Binding = ""

		testAssertIDs(t, "BindingSet", BindingSet(g, unnamed, testAsOf), testIDs("0002"))
	})

	t.Run("proposed successor does not un-bind on fallback path", func(t *testing.T) {
		pg := testGraph(
			[]*model.Node{
				testNode("0001", config.StatusAccepted),
				testNode("0002", config.StatusProposed),
			},
			[]model.Edge{testEdge("0002", "0001", config.EdgeSupersedes)},
			nil,
		)
		for _, mode := range []struct {
			name string
			cfg  config.Config
		}{
			{
				name: "cleared projections",
				cfg: func() config.Config {
					c := config.ADRPreset()
					c.Projections = []config.ProjectionSpec{}
					return c
				}(),
			},
			{
				name: "unnamed binding",
				cfg: func() config.Config {
					c := config.ADRPreset()
					c.Binding = ""
					return c
				}(),
			},
		} {
			t.Run(mode.name, func(t *testing.T) {
				testAssertIDs(t, "BindingSet", BindingSet(pg, mode.cfg, testAsOf), testIDs("0001"))
				if !Binding(pg, mode.cfg, "0001", testAsOf) || Binding(pg, mode.cfg, "0002", testAsOf) {
					t.Fatal("Binding disagrees with ADR preset on proposed successor")
				}
			})
		}
	})

	t.Run("a projection of its own replaces the definition", func(t *testing.T) {
		own := config.ADRPreset()
		own.Projections = []config.ProjectionSpec{{
			Name: "proposed_only",
			When: config.Condition{Attr: map[string]config.AttrCondition{
				config.DefaultStatusField: testAttrEq(config.StatusProposed),
			}},
		}}
		own.Binding = "proposed_only"

		testAssertIDs(t, "BindingSet", BindingSet(g, own, testAsOf), testIDs("0003"))
		if !Binding(g, own, "0003", testAsOf) || Binding(g, own, "0002", testAsOf) {
			t.Fatal("Binding does not follow the configured projection")
		}
	})
}

func TestBindingIgnoresAnInboundEdgeFromAnUnknownDocument(t *testing.T) {
	// A "superseded by 0099" status derives an inbound supersedes edge from a
	// document nobody wrote. The dangling reference is a finding of its own, and
	// an unknown successor cannot be accepted or in force, so it does not un-bind 0001.
	g := testGraph(
		[]*model.Node{testNode("0001", config.StatusAccepted)},
		[]model.Edge{testDerivedEdge("0099", "0001", config.EdgeSupersedes)},
		nil,
	)
	cfg := config.ADRPreset()

	if !Binding(g, cfg, "0001", testAsOf) {
		t.Fatal("Binding = false, want an inbound supersedes from an unknown document not to un-bind it")
	}
	testAssertIDs(t, "BindingSet", BindingSet(g, cfg, testAsOf), testIDs("0001"))
}

func TestResolveAtBindingStatus(t *testing.T) {
	cfg := config.ADRPreset()

	t.Run("proposed successor ignored", func(t *testing.T) {
		g := testGraph(
			[]*model.Node{
				testNode("0001", config.StatusAccepted),
				testNode("0002", config.StatusProposed),
			},
			[]model.Edge{
				testEdge("0002", "0001", config.EdgeSupersedes),
			},
			nil,
		)

		got, pending, err := ResolveWithPending(g, cfg, "0001", config.EdgeSupersedes, testAsOf)
		if err != nil {
			t.Fatalf("ResolveWithPending: %v", err)
		}
		testAssertIDs(t, "ResolveWithPending", got, testIDs("0001"))
		wantPending := []PendingSuccessor{{ID: "0002", Predecessor: "0001", Status: "proposed"}}
		if !slices.Equal(pending, wantPending) {
			t.Fatalf("pending = %+v, want %+v", pending, wantPending)
		}

		atGot, err := ResolveAt(g, cfg, "0001", config.EdgeSupersedes, testAsOf)
		if err != nil {
			t.Fatalf("ResolveAt: %v", err)
		}
		testAssertIDs(t, "ResolveAt", atGot, testIDs("0001"))
	})

	t.Run("accepted successor followed", func(t *testing.T) {
		g := testGraph(
			[]*model.Node{
				testNode("0001", config.StatusSuperseded),
				testNode("0002", config.StatusAccepted),
			},
			[]model.Edge{
				testEdge("0002", "0001", config.EdgeSupersedes),
			},
			nil,
		)

		got, pending, err := ResolveWithPending(g, cfg, "0001", config.EdgeSupersedes, testAsOf)
		if err != nil {
			t.Fatalf("ResolveWithPending: %v", err)
		}
		testAssertIDs(t, "ResolveWithPending", got, testIDs("0002"))
		if len(pending) != 0 {
			t.Fatalf("pending = %+v, want empty", pending)
		}

		atGot, err := ResolveAt(g, cfg, "0001", config.EdgeSupersedes, testAsOf)
		if err != nil {
			t.Fatalf("ResolveAt: %v", err)
		}
		testAssertIDs(t, "ResolveAt", atGot, testIDs("0002"))
	})

	t.Run("chain accepted->proposed stops at the accepted one", func(t *testing.T) {
		g := testGraph(
			[]*model.Node{
				testNode("0001", config.StatusSuperseded),
				testNode("0002", config.StatusAccepted),
				testNode("0003", config.StatusProposed),
			},
			[]model.Edge{
				testEdge("0002", "0001", config.EdgeSupersedes),
				testEdge("0003", "0002", config.EdgeSupersedes),
			},
			nil,
		)

		got, pending, err := ResolveWithPending(g, cfg, "0001", config.EdgeSupersedes, testAsOf)
		if err != nil {
			t.Fatalf("ResolveWithPending: %v", err)
		}
		testAssertIDs(t, "ResolveWithPending(0001)", got, testIDs("0002"))
		wantPending := []PendingSuccessor{{ID: "0003", Predecessor: "0002", Status: "proposed"}}
		if !slices.Equal(pending, wantPending) {
			t.Fatalf("pending = %+v, want %+v", pending, wantPending)
		}

		atGot, err := ResolveAt(g, cfg, "0001", config.EdgeSupersedes, testAsOf)
		if err != nil {
			t.Fatalf("ResolveAt(0001): %v", err)
		}
		testAssertIDs(t, "ResolveAt(0001)", atGot, testIDs("0002"))

		// Resolving 0002 directly stops at 0002
		got2, pending2, err := ResolveWithPending(g, cfg, "0002", config.EdgeSupersedes, testAsOf)
		if err != nil {
			t.Fatalf("ResolveWithPending(0002): %v", err)
		}
		testAssertIDs(t, "ResolveWithPending(0002)", got2, testIDs("0002"))
		if !slices.Equal(pending2, wantPending) {
			t.Fatalf("pending2 = %+v, want %+v", pending2, wantPending)
		}

		atGot2, err := ResolveAt(g, cfg, "0002", config.EdgeSupersedes, testAsOf)
		if err != nil {
			t.Fatalf("ResolveAt(0002): %v", err)
		}
		testAssertIDs(t, "ResolveAt(0002)", atGot2, testIDs("0002"))
	})

	t.Run("both proposed in lineage stops at starting document", func(t *testing.T) {
		g := testGraph(
			[]*model.Node{
				testNode("000970", config.StatusProposed),
				testNode("000974", config.StatusProposed),
			},
			[]model.Edge{
				testEdge("000974", "000970", config.EdgeSupersedes),
			},
			nil,
		)

		got, pending, err := ResolveWithPending(g, cfg, "000970", config.EdgeSupersedes, testAsOf)
		if err != nil {
			t.Fatalf("ResolveWithPending: %v", err)
		}
		testAssertIDs(t, "ResolveWithPending", got, testIDs("000970"))
		wantPending := []PendingSuccessor{{ID: "000974", Predecessor: "000970", Status: "proposed"}}
		if !slices.Equal(pending, wantPending) {
			t.Fatalf("pending = %+v, want %+v", pending, wantPending)
		}

		atGot, err := ResolveAt(g, cfg, "000970", config.EdgeSupersedes, testAsOf)
		if err != nil {
			t.Fatalf("ResolveAt: %v", err)
		}
		testAssertIDs(t, "ResolveAt", atGot, testIDs("000970"))
	})
}

func TestBindingSetMatchesResolveWithPendingInvariant(t *testing.T) {
	periodFromDate := func() config.Config {
		c := config.ADRPreset()
		c.Period = &config.PeriodSpec{From: "date"}
		return c
	}
	periodWithExpiry := func() config.Config {
		c := config.ADRPreset()
		c.Period = &config.PeriodSpec{From: "date", Until: "expires"}
		return c
	}
	day := func(y int, m time.Month, d int) time.Time {
		return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	}

	cases := []struct {
		name        string
		cfg         config.Config
		asOf        time.Time
		nodes       []*model.Node
		edges       []model.Edge
		wantBinding []string
	}{
		{
			name: "accepted superseded by proposed",
			cfg:  config.ADRPreset(),
			nodes: []*model.Node{
				testNode("0001", config.StatusAccepted),
				testNode("0002", config.StatusProposed),
			},
			edges:       []model.Edge{testEdge("0002", "0001", config.EdgeSupersedes)},
			wantBinding: []string{"0001"},
		},
		{
			name: "accepted superseded by withdrawn",
			cfg:  config.ADRPreset(),
			nodes: []*model.Node{
				testNode("0001", config.StatusAccepted),
				testNode("0002", config.StatusWithdrawn),
			},
			edges:       []model.Edge{testEdge("0002", "0001", config.EdgeSupersedes)},
			wantBinding: []string{"0001"},
		},
		{
			name: "superseded by accepted",
			cfg:  config.ADRPreset(),
			nodes: []*model.Node{
				testNode("0001", config.StatusSuperseded),
				testNode("0002", config.StatusAccepted),
			},
			edges:       []model.Edge{testEdge("0002", "0001", config.EdgeSupersedes)},
			wantBinding: []string{"0002"},
		},
		{
			name: "three-link chain",
			cfg:  config.ADRPreset(),
			nodes: []*model.Node{
				testNode("0001", config.StatusSuperseded),
				testNode("0002", config.StatusSuperseded),
				testNode("0003", config.StatusAccepted),
			},
			edges: []model.Edge{
				testEdge("0002", "0001", config.EdgeSupersedes),
				testEdge("0003", "0002", config.EdgeSupersedes),
			},
			wantBinding: []string{"0003"},
		},
		{
			name: "drifting chain accepted <- superseded <- accepted",
			cfg:  config.ADRPreset(),
			nodes: []*model.Node{
				testNode("0001", config.StatusAccepted),
				testNode("0002", config.StatusSuperseded),
				testNode("0003", config.StatusAccepted),
			},
			edges: []model.Edge{
				testEdge("0002", "0001", config.EdgeSupersedes),
				testEdge("0003", "0002", config.EdgeSupersedes),
			},
			wantBinding: []string{"0003"},
		},
		{
			name: "period: future accepted successor leaves predecessor binding",
			cfg:  periodFromDate(),
			asOf: day(2026, time.June, 1),
			nodes: []*model.Node{
				testNodeAttrs("0001", config.StatusAccepted, map[string]any{"date": "2026-01-01"}),
				testNodeAttrs("0002", config.StatusAccepted, map[string]any{"date": "2027-01-01"}),
			},
			edges:       []model.Edge{testEdge("0002", "0001", config.EdgeSupersedes)},
			wantBinding: []string{"0001"},
		},
		{
			name: "period: same corpus after successor starts",
			cfg:  periodFromDate(),
			asOf: day(2027, time.June, 1),
			nodes: []*model.Node{
				testNodeAttrs("0001", config.StatusAccepted, map[string]any{"date": "2026-01-01"}),
				testNodeAttrs("0002", config.StatusAccepted, map[string]any{"date": "2027-01-01"}),
			},
			edges:       []model.Edge{testEdge("0002", "0001", config.EdgeSupersedes)},
			wantBinding: []string{"0002"},
		},
		{
			name: "period: expired successor and expired predecessor leave independent doc binding",
			cfg:  periodWithExpiry(),
			asOf: day(2026, time.July, 1),
			nodes: []*model.Node{
				testNodeAttrs("0001", config.StatusAccepted, map[string]any{"date": "2025-01-01"}),
				testNodeAttrs("0002", config.StatusAccepted, map[string]any{"date": "2025-01-02"}),
				testNodeAttrs("0003", config.StatusAccepted, map[string]any{"date": "2025-01-03", "expires": "2026-06-01"}),
			},
			edges:       []model.Edge{testEdge("0003", "0001", config.EdgeSupersedes)},
			wantBinding: []string{"0002"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := testGraph(tc.nodes, tc.edges, nil)
			binding := BindingSet(g, tc.cfg, tc.asOf)
			testAssertIDs(t, "BindingSet", binding, testIDs(tc.wantBinding...))

			periods := EvalPeriods(g, tc.cfg, tc.asOf)
			for _, n := range tc.nodes {
				inBinding := slices.Contains(binding, n.ID)
				status, ok := canonicalKindStatus(tc.cfg, n.Kind, n.Status)
				resolved, _, err := ResolveWithPending(g, tc.cfg, n.ID, config.EdgeSupersedes, tc.asOf)
				if err != nil {
					t.Fatalf("ResolveWithPending(%s): %v", n.ID, err)
				}
				resolvesToSelf := len(resolved) == 1 && resolved[0] == n.ID
				want := ok && status == config.StatusAccepted && periods.InForce(n.ID) && resolvesToSelf
				if inBinding != want {
					t.Errorf("doc %s (status=%s, inForce=%v): inBinding=%v, want=%v (resolved=%v)",
						n.ID, n.Status, periods.InForce(n.ID), inBinding, want, resolved)
				}
			}
		})
	}

	// Known one-hop limit: when an accepted document has an inbound supersedes
	// edge from a superseded orphan (accepted <- superseded with no successor),
	// the one-hop projection drops 0001 because 0002 says superseded and the
	// condition language stays within one hop. Resolve walks past 0002, finds no
	// binding sink, and answers 0001 with 0002 reported as pending. Validate
	// already flags this shape under status_drift (0001) and superseded_orphan (0002).
	t.Run("accepted superseded by superseded orphan diverges across one-hop limit", func(t *testing.T) {
		cfg := config.ADRPreset()
		g := testGraph(
			[]*model.Node{
				testNode("0001", config.StatusAccepted),
				testNode("0002", config.StatusSuperseded),
			},
			[]model.Edge{testEdge("0002", "0001", config.EdgeSupersedes)},
			nil,
		)
		if got := BindingSet(g, cfg, testAsOf); len(got) != 0 {
			t.Fatalf("BindingSet = %v, want [] under one-hop projection", got)
		}
		resolved, pending, err := ResolveWithPending(g, cfg, "0001", config.EdgeSupersedes, testAsOf)
		if err != nil {
			t.Fatalf("ResolveWithPending(0001): %v", err)
		}
		testAssertIDs(t, "ResolveWithPending", resolved, testIDs("0001"))
		wantPending := []PendingSuccessor{{ID: "0002", Predecessor: "0001", Status: config.StatusSuperseded}}
		if !slices.Equal(pending, wantPending) {
			t.Fatalf("pending = %+v, want %+v", pending, wantPending)
		}
	})
}

func TestResolveWithPendingUsesConfiguredBindingProjection(t *testing.T) {
	day := func(y int, m time.Month, d int) time.Time {
		return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	}

	t.Run("custom binding projection excludes non-matching accepted successor", func(t *testing.T) {
		cfg := config.ADRPreset()
		cfg.Projections = []config.ProjectionSpec{{
			Name: "prod_binding",
			When: config.Condition{
				Attr: map[string]config.AttrCondition{
					config.DefaultStatusField: testAttrEq(config.StatusAccepted),
					"tier":                    testAttrEq("prod"),
				},
				Not: &config.Condition{
					ViaInbound: &config.ViaCondition{
						Edge: config.EdgeSupersedes.String(),
						Attr: map[string]config.AttrCondition{
							config.DefaultStatusField: testAttrEq(config.StatusAccepted),
							"tier":                    testAttrEq("prod"),
						},
					},
				},
			},
		}}
		cfg.Binding = "prod_binding"

		g := testGraph(
			[]*model.Node{
				testNodeAttrs("0001", config.StatusAccepted, map[string]any{"tier": "prod"}),
				testNodeAttrs("0002", config.StatusAccepted, map[string]any{"tier": "staging"}),
			},
			[]model.Edge{testEdge("0002", "0001", config.EdgeSupersedes)},
			nil,
		)

		testAssertIDs(t, "BindingSet", BindingSet(g, cfg, testAsOf), testIDs("0001"))

		got, pending, err := ResolveWithPending(g, cfg, "0001", config.EdgeSupersedes, testAsOf)
		if err != nil {
			t.Fatalf("ResolveWithPending: %v", err)
		}
		testAssertIDs(t, "ResolveWithPending", got, testIDs("0001"))
		wantPending := []PendingSuccessor{{ID: "0002", Predecessor: "0001", Status: config.StatusAccepted}}
		if !slices.Equal(pending, wantPending) {
			t.Fatalf("pending = %+v, want %+v", pending, wantPending)
		}
	})

	t.Run("custom binding projection with custom status walks superseded chain", func(t *testing.T) {
		cfg := config.ADRPreset()
		cfg.StatusValues = []string{"draft", "approved", "archived"}
		cfg.Projections = []config.ProjectionSpec{{
			Name: "approved_binding",
			When: config.Condition{
				Attr: map[string]config.AttrCondition{
					config.DefaultStatusField: testAttrEq("approved"),
				},
				Not: &config.Condition{
					ViaInbound: &config.ViaCondition{
						Edge: config.EdgeSupersedes.String(),
						Attr: map[string]config.AttrCondition{
							config.DefaultStatusField: testAttrEq("approved"),
						},
					},
				},
			},
		}}
		cfg.Binding = "approved_binding"

		g := testGraph(
			[]*model.Node{
				testNode("0001", "archived"),
				testNode("0002", "archived"),
				testNode("0003", "approved"),
				testNode("0004", "draft"),
			},
			[]model.Edge{
				testEdge("0002", "0001", config.EdgeSupersedes),
				testEdge("0003", "0002", config.EdgeSupersedes),
				testEdge("0004", "0003", config.EdgeSupersedes),
			},
			nil,
		)

		testAssertIDs(t, "BindingSet", BindingSet(g, cfg, testAsOf), testIDs("0003"))

		got, pending, err := ResolveWithPending(g, cfg, "0001", config.EdgeSupersedes, testAsOf)
		if err != nil {
			t.Fatalf("ResolveWithPending: %v", err)
		}
		testAssertIDs(t, "ResolveWithPending", got, testIDs("0003"))
		wantPending := []PendingSuccessor{{ID: "0004", Predecessor: "0003", Status: "draft"}}
		if !slices.Equal(pending, wantPending) {
			t.Fatalf("pending = %+v, want %+v", pending, wantPending)
		}
	})

	t.Run("spec preset binding effective_must stops at unenforced accepted successor", func(t *testing.T) {
		cfg := config.SpecPreset()
		cfg.Binding = config.ProjectionEffectiveMust

		g := Build([]*parse.Document{
			testTopicDoc(testTopic),
			testClause("UZ-V-001", config.ModalityMUST, []string{testTopic}, nil),
			testClause("UZ-V-002", config.ModalityMUST, []string{testTopic}, map[string]any{
				config.EdgeSupersedes.String(): testSupersedes("UZ-V-001"),
			}),
			testEnforcing("UZ-V-001"),
		}, cfg)

		if slices.Contains(BindingSet(g, cfg, testAsOf), model.ID("UZ-V-002")) {
			t.Fatalf("BindingSet unexpectedly contains unenforced UZ-V-002")
		}

		got, pending, err := ResolveWithPending(g, cfg, "UZ-V-001", config.EdgeSupersedes, testAsOf)
		if err != nil {
			t.Fatalf("ResolveWithPending: %v", err)
		}
		testAssertIDs(t, "ResolveWithPending", got, testIDs("UZ-V-001"))
		wantPending := []PendingSuccessor{{ID: "UZ-V-002", Predecessor: "UZ-V-001", Status: config.StatusAccepted}}
		if !slices.Equal(pending, wantPending) {
			t.Fatalf("pending = %+v, want %+v", pending, wantPending)
		}

		gEnforced := Build([]*parse.Document{
			testTopicDoc(testTopic),
			testClause("UZ-V-001", config.ModalityMUST, []string{testTopic}, map[string]any{
				config.DefaultStatusField: config.StatusSuperseded,
			}),
			testClause("UZ-V-002", config.ModalityMUST, []string{testTopic}, map[string]any{
				config.EdgeSupersedes.String(): testSupersedes("UZ-V-001"),
			}),
			testEnforcing("UZ-V-002"),
		}, cfg)

		testAssertIDs(t, "BindingSet(enforced)", BindingSet(gEnforced, cfg, testAsOf), testIDs("UZ-V-002"))
		got, pending, err = ResolveWithPending(gEnforced, cfg, "UZ-V-001", config.EdgeSupersedes, testAsOf)
		if err != nil {
			t.Fatalf("ResolveWithPending(enforced): %v", err)
		}
		testAssertIDs(t, "ResolveWithPending(enforced)", got, testIDs("UZ-V-002"))
		if len(pending) != 0 {
			t.Fatalf("pending = %+v, want empty", pending)
		}
	})

	t.Run("spec preset stops at accepted clause missing modality and walks superseded chain", func(t *testing.T) {
		cfg := config.SpecPreset()

		gMissingMod := Build([]*parse.Document{
			testTopicDoc(testTopic),
			testClause("UZ-V-001", config.ModalitySHOULD, []string{testTopic}, nil),
			testKindDoc(config.KindClause, "UZ-V-002", map[string]any{
				config.DefaultStatusField:      config.StatusAccepted,
				config.EdgeAbout.String():      []any{testTopic},
				config.EdgeSupersedes.String(): testSupersedes("UZ-V-001"),
			}),
		}, cfg)

		if slices.Contains(BindingSet(gMissingMod, cfg, testAsOf), model.ID("UZ-V-002")) {
			t.Fatalf("BindingSet unexpectedly contains UZ-V-002 without modality")
		}
		got, pending, err := ResolveWithPending(gMissingMod, cfg, "UZ-V-001", config.EdgeSupersedes, testAsOf)
		if err != nil {
			t.Fatalf("ResolveWithPending: %v", err)
		}
		testAssertIDs(t, "ResolveWithPending", got, testIDs("UZ-V-001"))
		wantPending := []PendingSuccessor{{ID: "UZ-V-002", Predecessor: "UZ-V-001", Status: config.StatusAccepted}}
		if !slices.Equal(pending, wantPending) {
			t.Fatalf("pending = %+v, want %+v", pending, wantPending)
		}

		// Multi-hop spec chain across dates, including an intermediate node
		// superseded by a later in-force successor while still status: accepted.
		gChain := Build([]*parse.Document{
			testTopicDoc(testTopic),
			testClause("UZ-V-001", config.ModalitySHOULD, []string{testTopic}, map[string]any{
				config.FieldInForceFrom: "2026-01-01",
			}),
			testClause("UZ-V-002", config.ModalitySHOULD, []string{testTopic}, map[string]any{
				config.FieldInForceFrom:        "2026-06-01",
				config.EdgeSupersedes.String(): testSupersedes("UZ-V-001"),
			}),
			testClause("UZ-V-003", config.ModalitySHOULD, []string{testTopic}, map[string]any{
				config.FieldInForceFrom:        "2026-09-01",
				config.EdgeSupersedes.String(): testSupersedes("UZ-V-002"),
			}),
		}, cfg)

		for _, tt := range []struct {
			name        string
			asOf        time.Time
			want        []model.ID
			wantPending []PendingSuccessor
		}{
			{
				name:        "before first replacement",
				asOf:        day(2026, time.May, 1),
				want:        testIDs("UZ-V-001"),
				wantPending: []PendingSuccessor{{ID: "UZ-V-002", Predecessor: "UZ-V-001", Status: "not in force"}},
			},
			{
				name:        "between first and second replacement",
				asOf:        day(2026, time.July, 1),
				want:        testIDs("UZ-V-002"),
				wantPending: []PendingSuccessor{{ID: "UZ-V-003", Predecessor: "UZ-V-002", Status: "not in force"}},
			},
			{
				name: "after second replacement walks through superseded intermediate",
				asOf: day(2026, time.October, 1),
				want: testIDs("UZ-V-003"),
			},
		} {
			t.Run(tt.name, func(t *testing.T) {
				testAssertIDs(t, "BindingSet", BindingSet(gChain, cfg, tt.asOf), tt.want)
				got, pending, err := ResolveWithPending(gChain, cfg, "UZ-V-001", config.EdgeSupersedes, tt.asOf)
				if err != nil {
					t.Fatalf("ResolveWithPending: %v", err)
				}
				testAssertIDs(t, "ResolveWithPending", got, tt.want)
				if !slices.Equal(pending, tt.wantPending) {
					t.Fatalf("pending = %+v, want %+v", pending, tt.wantPending)
				}
			})
		}
	})

	t.Run("out-of-force expired successor is reported as pending", func(t *testing.T) {
		cfg := config.ADRPreset()
		cfg.Period = &config.PeriodSpec{From: "date", Until: "expires"}

		g := testGraph(
			[]*model.Node{
				testNodeAttrs("0001", config.StatusAccepted, map[string]any{"date": "2025-01-01"}),
				testNodeAttrs("0002", config.StatusAccepted, map[string]any{"date": "2025-06-01", "expires": "2026-01-01"}),
			},
			[]model.Edge{testEdge("0002", "0001", config.EdgeSupersedes)},
			nil,
		)

		asOf := day(2026, time.June, 1)
		if got := BindingSet(g, cfg, asOf); len(got) != 0 {
			t.Fatalf("BindingSet = %v, want empty", got)
		}
		got, pending, err := ResolveWithPending(g, cfg, "0001", config.EdgeSupersedes, asOf)
		if err != nil {
			t.Fatalf("ResolveWithPending: %v", err)
		}
		testAssertIDs(t, "ResolveWithPending", got, testIDs("0001"))
		wantPending := []PendingSuccessor{{ID: "0002", Predecessor: "0001", Status: "not in force"}}
		if !slices.Equal(pending, wantPending) {
			t.Fatalf("pending = %+v, want %+v", pending, wantPending)
		}
	})

	t.Run("binding document does not step past proposed successor to deeper accepted node", func(t *testing.T) {
		cfg := config.ADRPreset()
		g := testGraph(
			[]*model.Node{
				testNode("0001", config.StatusAccepted),
				testNode("0002", config.StatusProposed),
				testNode("0003", config.StatusAccepted),
			},
			[]model.Edge{
				testEdge("0002", "0001", config.EdgeSupersedes),
				testEdge("0003", "0002", config.EdgeSupersedes),
			},
			nil,
		)

		testAssertIDs(t, "BindingSet", BindingSet(g, cfg, testAsOf), testIDs("0001", "0003"))
		got, pending, err := ResolveWithPending(g, cfg, "0001", config.EdgeSupersedes, testAsOf)
		if err != nil {
			t.Fatalf("ResolveWithPending: %v", err)
		}
		testAssertIDs(t, "ResolveWithPending", got, testIDs("0001"))
		wantPending := []PendingSuccessor{{ID: "0002", Predecessor: "0001", Status: config.StatusProposed}}
		if !slices.Equal(pending, wantPending) {
			t.Fatalf("pending = %+v, want %+v", pending, wantPending)
		}
	})
}
