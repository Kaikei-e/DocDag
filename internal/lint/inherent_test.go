package lint

import (
	"slices"
	"testing"
	"time"

	"github.com/Kaikei-e/DocDag/config"
	"github.com/Kaikei-e/DocDag/internal/graph"
	"github.com/Kaikei-e/DocDag/model"
)

// TestUnsatisfiableCondition walks the table of contradictions a conjunction can
// hold. Each configuration writes one rule, so the whole condition is dead and
// the finding is the unfirable rule; what is asserted is the reason it names.
func TestUnsatisfiableCondition(t *testing.T) {
	tests := []struct {
		name   string
		cfg    config.Config
		phrase string
	}{
		{
			name: "one attribute pinned to two values",
			cfg: testConfig(testRule("two_values", model.SeverityError, config.Condition{
				Attr: map[string]config.AttrCondition{config.DefaultStatusField: testEq(config.StatusAccepted)},
				Not:  &config.Condition{Attr: map[string]config.AttrCondition{config.DefaultStatusField: testNot(config.StatusProposed)}},
			})),
			phrase: `cannot be both "accepted" and "proposed"`,
		},
		{
			name: "an equality and its own denial",
			cfg: testConfig(testRule("eq_and_not", model.SeverityError, config.Condition{
				Attr: map[string]config.AttrCondition{config.DefaultStatusField: testEq(config.StatusAccepted)},
				Not:  &config.Condition{Attr: map[string]config.AttrCondition{config.DefaultStatusField: testEq(config.StatusAccepted)}},
			})),
			phrase: "cannot both hold",
		},
		{
			name:   "a value outside the status vocabulary",
			cfg:    testConfig(testRule("outside_status", model.SeverityError, testAttr(config.DefaultStatusField, testEq("retired")))),
			phrase: `attr status: "retired" is outside`,
		},
		{
			name: "a value outside a declared field vocabulary",
			cfg: func() config.Config {
				cfg := testConfig(testRule("outside_field", model.SeverityError, testAttr("level", testEq("MIGHT"))))
				cfg.Fields = map[string]config.FieldSpec{"level": {OneOf: []string{"MUST", "SHOULD"}}}
				return cfg
			}(),
			phrase: `attr level: "MIGHT" is outside MUST, SHOULD`,
		},
		{
			name: "a value outside the projection vocabulary",
			cfg: func() config.Config {
				cfg := testConfig(testRule("outside_projection", model.SeverityError, testAttr("current", testEq("yes"))))
				cfg.Projections = []config.ProjectionSpec{{
					Name: "current",
					When: config.Condition{NotInbound: "supersedes"},
				}}
				return cfg
			}(),
			phrase: `attr current: "yes" is outside true, false`,
		},
		{
			name: "a value outside the two words in_force answers with",
			cfg: testConfig(testRule("outside_in_force", model.SeverityError,
				testAttr(config.AttrInForce, testEq("yes")))),
			phrase: `attr in_force: "yes" is outside true, false`,
		},
		{
			name: "an edge required and forbidden",
			cfg: testConfig(testRule("both_ways", model.SeverityError, config.Condition{
				Inbound:    config.EdgeCondition{Edge: "supersedes"},
				NotInbound: "supersedes",
			})),
			phrase: "cannot both hold",
		},
		{
			name: "two degree windows that do not meet",
			cfg: testConfig(testRule("windows", model.SeverityError, config.Condition{
				Inbound: config.EdgeCondition{Edge: "supersedes", Min: testInt(5)},
				AnyOf: []config.Condition{{
					Inbound: config.EdgeCondition{Edge: "supersedes", Max: testInt(2)},
				}},
			})),
			phrase: "ask for at least 5 and at most 2 edges",
		},
		{
			name: "a threshold above the edge's own bound",
			cfg: testConfig(testRule("above_bound", model.SeverityError, config.Condition{
				Inbound: config.EdgeCondition{Edge: "depends-on", Min: testInt(3)},
			})),
			phrase: "above the edge's max_inbound 2",
		},
		{
			name: "a one-hop clause the edge itself forbids",
			cfg: testConfig(testRule("via_absent", model.SeverityError, config.Condition{
				NotOutbound: "supersedes",
				Via: &config.ViaCondition{
					Edge: "supersedes",
					Attr: map[string]config.AttrCondition{config.DefaultStatusField: testEq(config.StatusAccepted)},
				},
			})),
			phrase: "needs an edge that not_outbound supersedes forbids",
		},
		{
			name: "a subset that leaves the value out",
			cfg: testConfig(testRule("subset", model.SeverityError, config.Condition{
				Attr: map[string]config.AttrCondition{
					"tags": {Eq: strptr("a")},
				},
				AnyOf: []config.Condition{{
					Attr: map[string]config.AttrCondition{"tags": {SubsetOf: []string{"b", "c"}}},
				}},
			})),
			phrase: "a subset of b, c",
		},
		{
			name: "a value it must both hold and not contain",
			cfg: testConfig(testRule("contains", model.SeverityError, config.Condition{
				Attr: map[string]config.AttrCondition{"tags": testEq("a")},
				Not:  &config.Condition{Attr: map[string]config.AttrCondition{"tags": testContains("a")}},
			})),
			phrase: "cannot be \"a\" and not_contains \"a\"",
		},
		{
			name: "eq and contains with different values regardless of literal sort order",
			cfg: testConfig(testRule("eq_and_contains", model.SeverityError, config.Condition{
				Attr:  map[string]config.AttrCondition{"tags": testEq("a")},
				AnyOf: []config.Condition{{Attr: map[string]config.AttrCondition{"tags": testContains("b")}}},
			})),
			phrase: `cannot be "a" and contain "b"`,
		},
		{
			name: "case-folded eq and not contradiction",
			cfg: testConfig(testRule("case_eq_not", model.SeverityError, config.Condition{
				Attr: map[string]config.AttrCondition{config.DefaultStatusField: testEq("Accepted")},
				AnyOf: []config.Condition{{
					Attr: map[string]config.AttrCondition{config.DefaultStatusField: testNot("accepted")},
				}},
			})),
			phrase: "cannot both hold",
		},
		{
			name: "case-folded contains and not_contains contradiction",
			cfg: testConfig(testRule("case_contains_not_contains", model.SeverityError, config.Condition{
				Attr: map[string]config.AttrCondition{"tags": testContains("Foo")},
				Not:  &config.Condition{Attr: map[string]config.AttrCondition{"tags": testContains("foo")}},
			})),
			phrase: "cannot both hold",
		},
		{
			name: "contains outside subset_of on an open list key",
			cfg: testConfig(testRule("contains_outside_subset", model.SeverityError, config.Condition{
				Attr:  map[string]config.AttrCondition{"tags": testContains("a")},
				AnyOf: []config.Condition{{Attr: map[string]config.AttrCondition{"tags": {SubsetOf: []string{"b", "c"}}}}},
			})),
			phrase: `cannot contain "a" and be a subset of b, c`,
		},
		{
			name: "contains empty string with empty subset_of has no phantom element",
			cfg: testConfig(testRule("contains_empty_subset", model.SeverityError, config.Condition{
				Attr:  map[string]config.AttrCondition{"tags": testContains("")},
				AnyOf: []config.Condition{{Attr: map[string]config.AttrCondition{"tags": {SubsetOf: []string{}}}}},
			})),
			phrase: `cannot contain "" and be a subset of []`,
		},
		{
			name: "eq empty string with empty subset_of has no phantom element",
			cfg: testConfig(testRule("eq_empty_subset", model.SeverityError, config.Condition{
				Attr:  map[string]config.AttrCondition{"tags": testEq("")},
				AnyOf: []config.Condition{{Attr: map[string]config.AttrCondition{"tags": {SubsetOf: []string{}}}}},
			})),
			phrase: `cannot be "" and a subset of []`,
		},
		{
			name: "contains outside closed domain on a list field that may be empty",
			cfg: func() config.Config {
				cfg := testConfig(testRule("contains_outside_list_domain", model.SeverityError,
					testAttr("tags", testContains("MIGHT"))))
				cfg.Fields = map[string]config.FieldSpec{
					"tags": {Type: config.FieldTypeList, OneOf: []string{"MUST", "SHOULD"}},
				}
				return cfg
			}(),
			phrase: `attr tags: "MIGHT" is outside MUST, SHOULD`,
		},
		{
			name: "disjoint subset_of on status",
			cfg: testConfig(testRule("disjoint_subset_status", model.SeverityError, config.Condition{
				Attr: map[string]config.AttrCondition{config.DefaultStatusField: {SubsetOf: []string{"accepted"}}},
				AnyOf: []config.Condition{{
					Attr: map[string]config.AttrCondition{config.DefaultStatusField: {SubsetOf: []string{"proposed"}}},
				}},
			})),
			phrase: "cannot be a subset of both accepted and proposed",
		},
		{
			name: "empty subset_of on scalar field",
			cfg: func() config.Config {
				cfg := testConfig(testRule("empty_subset_scalar", model.SeverityError,
					testAttr("owner", config.AttrCondition{SubsetOf: []string{}})))
				cfg.Fields = map[string]config.FieldSpec{"owner": {Type: config.FieldTypeScalar}}
				return cfg
			}(),
			phrase: "attr owner cannot be a subset of []",
		},
		{
			name: "subset_of disjoint from closed domain on scalar field",
			cfg: func() config.Config {
				cfg := testConfig(testRule("subset_disjoint_domain_scalar", model.SeverityError,
					testAttr("level", config.AttrCondition{SubsetOf: []string{"MIGHT"}})))
				cfg.Fields = map[string]config.FieldSpec{"level": {OneOf: []string{"MUST", "SHOULD"}}}
				return cfg
			}(),
			phrase: "subset_of MIGHT is disjoint from MUST, SHOULD",
		},
		{
			name: "disjoint subset_of on list field with min_items >= 1",
			cfg: func() config.Config {
				cfg := testConfig(testRule("disjoint_subset_nonempty_list", model.SeverityError, config.Condition{
					Attr: map[string]config.AttrCondition{"tags": {SubsetOf: []string{"a"}}},
					AnyOf: []config.Condition{{
						Attr: map[string]config.AttrCondition{"tags": {SubsetOf: []string{"b"}}},
					}},
				}))
				cfg.Fields = map[string]config.FieldSpec{
					"tags": {Type: config.FieldTypeList, MinItems: 1},
				}
				return cfg
			}(),
			phrase: "cannot be a subset of both a and b",
		},
		{
			name: "subset_of disjoint from closed domain on list field with min_items >= 1",
			cfg: func() config.Config {
				cfg := testConfig(testRule("subset_domain_nonempty_list", model.SeverityError,
					testAttr("tags", config.AttrCondition{SubsetOf: []string{"c"}})))
				cfg.Fields = map[string]config.FieldSpec{
					"tags": {Type: config.FieldTypeList, MinItems: 1, OneOf: []string{"a", "b"}},
				}
				return cfg
			}(),
			phrase: "subset_of c is disjoint from a, b",
		},
		{
			name: "two distinct contains on scalar status",
			cfg: testConfig(testRule("two_contains_scalar", model.SeverityError, config.Condition{
				Attr: map[string]config.AttrCondition{config.DefaultStatusField: testContains("accepted")},
				AnyOf: []config.Condition{{
					Attr: map[string]config.AttrCondition{config.DefaultStatusField: testContains("proposed")},
				}},
			})),
			phrase: `cannot contain both "accepted" and "proposed"`,
		},
		{
			name: "contains and not of same value on scalar key",
			cfg: testConfig(testRule("contains_and_not_scalar", model.SeverityError, config.Condition{
				Attr: map[string]config.AttrCondition{config.DefaultStatusField: testContains("Accepted")},
				AnyOf: []config.Condition{{
					Attr: map[string]config.AttrCondition{config.DefaultStatusField: testNot("accepted")},
				}},
			})),
			phrase: `cannot contain "Accepted" and be not "accepted"`,
		},
		{
			name: "disjoint subset_of on in_force",
			cfg: testConfig(testRule("disjoint_in_force", model.SeverityError, config.Condition{
				Attr: map[string]config.AttrCondition{config.AttrInForce: {SubsetOf: []string{"true"}}},
				AnyOf: []config.Condition{{
					Attr: map[string]config.AttrCondition{config.AttrInForce: {SubsetOf: []string{"false"}}},
				}},
			})),
			phrase: "cannot be a subset of both true and false",
		},
		{
			name: "via contains outside closed domain",
			cfg: testConfig(testRule("via_contains_outside", model.SeverityError, config.Condition{
				Via: &config.ViaCondition{
					Edge: "supersedes",
					Attr: map[string]config.AttrCondition{config.DefaultStatusField: testContains("bogus")},
				},
			})),
			phrase: `no supersedes neighbour has status containing "bogus"`,
		},
		{
			name: "via subset_of disjoint from closed domain on scalar status",
			cfg: testConfig(testRule("via_subset_outside", model.SeverityError, config.Condition{
				Via: &config.ViaCondition{
					Edge: "supersedes",
					Attr: map[string]config.AttrCondition{config.DefaultStatusField: {SubsetOf: []string{"bogus"}}},
				},
			})),
			phrase: "no supersedes neighbour has status as a subset of bogus",
		},
		{
			name: "via empty subset_of on scalar status",
			cfg: testConfig(testRule("via_empty_subset", model.SeverityError, config.Condition{
				Via: &config.ViaCondition{
					Edge: "supersedes",
					Attr: map[string]config.AttrCondition{config.DefaultStatusField: {SubsetOf: []string{}}},
				},
			})),
			phrase: "no supersedes neighbour has status as a subset of []",
		},
		{
			name: "via subset_of disjoint on list field with min_items >= 1",
			cfg: func() config.Config {
				cfg := testConfig(testRule("via_nonempty_list_subset", model.SeverityError, config.Condition{
					Via: &config.ViaCondition{
						Edge: "supersedes",
						Attr: map[string]config.AttrCondition{"tags": {SubsetOf: []string{"c"}}},
					},
				}))
				cfg.Fields = map[string]config.FieldSpec{
					"tags": {Type: config.FieldTypeList, MinItems: 1, OneOf: []string{"a", "b"}},
				}
				return cfg
			}(),
			phrase: "no supersedes neighbour has tags as a subset of c",
		},
		{
			name: "projection atom inlined contradicts not_inbound",
			cfg: func() config.Config {
				cfg := testConfig(testRule("proj_contradicts_not_inbound", model.SeverityError, config.Condition{
					Attr:       map[string]config.AttrCondition{"enforced": testEq("true")},
					NotInbound: "depends-on",
				}))
				cfg.Projections = []config.ProjectionSpec{{
					Name: "enforced",
					When: config.Condition{Inbound: config.EdgeCondition{Edge: "depends-on"}},
				}}
				return cfg
			}(),
			phrase: "cannot both hold",
		},
		{
			name: "projection eq false contradicts inbound",
			cfg: func() config.Config {
				cfg := testConfig(testRule("proj_false_contradicts_inbound", model.SeverityError, config.Condition{
					Attr:    map[string]config.AttrCondition{"enforced": testEq("false")},
					Inbound: config.EdgeCondition{Edge: "depends-on"},
				}))
				cfg.Projections = []config.ProjectionSpec{{
					Name: "enforced",
					When: config.Condition{Inbound: config.EdgeCondition{Edge: "depends-on"}},
				}}
				return cfg
			}(),
			phrase: "cannot both hold",
		},
		{
			name: "projection not true contradicts inbound",
			cfg: func() config.Config {
				cfg := testConfig(testRule("proj_not_true_contradicts_inbound", model.SeverityError, config.Condition{
					Attr:    map[string]config.AttrCondition{"enforced": testNot("true")},
					Inbound: config.EdgeCondition{Edge: "depends-on"},
				}))
				cfg.Projections = []config.ProjectionSpec{{
					Name: "enforced",
					When: config.Condition{Inbound: config.EdgeCondition{Edge: "depends-on"}},
				}}
				return cfg
			}(),
			phrase: "cannot both hold",
		},
		{
			name: "projection not false contradicts not_inbound",
			cfg: func() config.Config {
				cfg := testConfig(testRule("proj_not_false_contradicts_not_inbound", model.SeverityError, config.Condition{
					Attr:       map[string]config.AttrCondition{"enforced": testNot("false")},
					NotInbound: "depends-on",
				}))
				cfg.Projections = []config.ProjectionSpec{{
					Name: "enforced",
					When: config.Condition{Inbound: config.EdgeCondition{Edge: "depends-on"}},
				}}
				return cfg
			}(),
			phrase: "cannot both hold",
		},
		{
			name: "contains before eq with different values regardless of order",
			cfg: testConfig(testRule("contains_then_eq", model.SeverityError, config.Condition{
				Attr:  map[string]config.AttrCondition{"tags": testContains("b")},
				AnyOf: []config.Condition{{Attr: map[string]config.AttrCondition{"tags": testEq("a")}}},
			})),
			phrase: `cannot be "a" and contain "b"`,
		},
		{
			name: "disjoint subset_of preserves declared clause order when reversed",
			cfg: testConfig(testRule("disjoint_in_force_reversed", model.SeverityError, config.Condition{
				Attr: map[string]config.AttrCondition{config.AttrInForce: {SubsetOf: []string{"false"}}},
				AnyOf: []config.Condition{{
					Attr: map[string]config.AttrCondition{config.AttrInForce: {SubsetOf: []string{"true"}}},
				}},
			})),
			phrase: "cannot be a subset of both false and true",
		},
		{
			name: "case-folded eq and not_contains contradiction",
			cfg: testConfig(testRule("case_eq_not_contains", model.SeverityError, config.Condition{
				Attr: map[string]config.AttrCondition{config.DefaultStatusField: testEq("Accepted")},
				Not:  &config.Condition{Attr: map[string]config.AttrCondition{config.DefaultStatusField: testContains("accepted")}},
			})),
			phrase: `cannot be "Accepted" and not_contains "accepted"`,
		},
		{
			name: "case-folded subset_of and negated subset_of contradiction",
			cfg: testConfig(testRule("case_subset_negated", model.SeverityError, config.Condition{
				Attr: map[string]config.AttrCondition{"tags": {SubsetOf: []string{"Alpha", "Beta"}}},
				Not:  &config.Condition{Attr: map[string]config.AttrCondition{"tags": {SubsetOf: []string{"beta", "alpha"}}}},
			})),
			phrase: "cannot both hold",
		},
		{
			name: "contains and negated subset_of containing value on scalar key",
			cfg: testConfig(testRule("contains_negated_subset_scalar", model.SeverityError, config.Condition{
				Attr: map[string]config.AttrCondition{config.DefaultStatusField: testContains("Accepted")},
				Not: &config.Condition{
					Attr: map[string]config.AttrCondition{config.DefaultStatusField: {SubsetOf: []string{"accepted", "proposed"}}},
				},
			})),
			phrase: `cannot contain "Accepted" and not be a subset of accepted, proposed`,
		},
		{
			name: "subset_of intersection disjoint from closed domain on scalar key",
			cfg: testConfig(testRule("subset_intersection_outside_domain", model.SeverityError, config.Condition{
				Attr: map[string]config.AttrCondition{config.DefaultStatusField: {SubsetOf: []string{"accepted", "ghost"}}},
				AnyOf: []config.Condition{{
					Attr: map[string]config.AttrCondition{config.DefaultStatusField: {SubsetOf: []string{"proposed", "ghost"}}},
				}},
			})),
			phrase: "share no value in",
		},
		{
			name: "disjoint subset_of on projection key",
			cfg: func() config.Config {
				cfg := testConfig(testRule("disjoint_subset_projection", model.SeverityError, config.Condition{
					Attr: map[string]config.AttrCondition{"enforced": {SubsetOf: []string{"true"}}},
					AnyOf: []config.Condition{{
						Attr: map[string]config.AttrCondition{"enforced": {SubsetOf: []string{"false"}}},
					}},
				}))
				cfg.Projections = []config.ProjectionSpec{{
					Name: "enforced",
					When: config.Condition{Inbound: config.EdgeCondition{Edge: "depends-on"}},
				}}
				return cfg
			}(),
			phrase: "cannot be a subset of both true and false",
		},
		{
			name: "empty subset_of on list field with min_items >= 1",
			cfg: func() config.Config {
				cfg := testConfig(testRule("empty_subset_nonempty_list", model.SeverityError,
					testAttr("tags", config.AttrCondition{SubsetOf: []string{}})))
				cfg.Fields = map[string]config.FieldSpec{"tags": {Type: config.FieldTypeList, MinItems: 1}}
				return cfg
			}(),
			phrase: "attr tags cannot be a subset of []",
		},
		{
			name: "via empty subset_of on list field with min_items >= 1",
			cfg: func() config.Config {
				cfg := testConfig(testRule("via_empty_subset_nonempty_list", model.SeverityError, config.Condition{
					Via: &config.ViaCondition{
						Edge: "supersedes",
						Attr: map[string]config.AttrCondition{"tags": {SubsetOf: []string{}}},
					},
				}))
				cfg.Fields = map[string]config.FieldSpec{"tags": {Type: config.FieldTypeList, MinItems: 1}}
				return cfg
			}(),
			phrase: "no supersedes neighbour has tags as a subset of []",
		},
		{
			name: "via contains outside closed domain on emptyable list field",
			cfg: func() config.Config {
				cfg := testConfig(testRule("via_contains_outside_emptyable_list", model.SeverityError, config.Condition{
					Via: &config.ViaCondition{
						Edge: "supersedes",
						Attr: map[string]config.AttrCondition{"tags": testContains("c")},
					},
				}))
				cfg.Fields = map[string]config.FieldSpec{"tags": {Type: config.FieldTypeList, OneOf: []string{"a", "b"}}}
				return cfg
			}(),
			phrase: `no supersedes neighbour has tags containing "c", which is outside a, b`,
		},
		{
			name: "via subset_of outside projection domain",
			cfg: func() config.Config {
				cfg := testConfig(testRule("via_proj_subset_outside", model.SeverityError, config.Condition{
					Via: &config.ViaCondition{
						Edge: "supersedes",
						Attr: map[string]config.AttrCondition{"enforced": {SubsetOf: []string{"yes"}}},
					},
				}))
				cfg.Projections = []config.ProjectionSpec{{
					Name: "enforced",
					When: config.Condition{Inbound: config.EdgeCondition{Edge: "depends-on"}},
				}}
				return cfg
			}(),
			phrase: "no supersedes neighbour has enforced as a subset of yes, which is outside true, false",
		},
		{
			name: "multi-clause projection eq false contradicts all clauses together",
			cfg: func() config.Config {
				cfg := testConfig(testRule("negated_multi_clause_proj", model.SeverityError, config.Condition{
					Inbound: config.EdgeCondition{Edge: "depends-on"},
					Attr: map[string]config.AttrCondition{
						config.DefaultStatusField: testEq(config.StatusAccepted),
						"active_enforced":         testEq("false"),
					},
				}))
				cfg.Projections = []config.ProjectionSpec{{
					Name: "active_enforced",
					When: config.Condition{
						Inbound: config.EdgeCondition{Edge: "depends-on"},
						Attr:    map[string]config.AttrCondition{config.DefaultStatusField: testEq(config.StatusAccepted)},
					},
				}}
				return cfg
			}(),
			phrase: "cannot both hold",
		},
		{
			name: "projection inlined inside not contradicts inbound",
			cfg: func() config.Config {
				cfg := testConfig(testRule("not_proj_contradicts_inbound", model.SeverityError, config.Condition{
					Inbound: config.EdgeCondition{Edge: "depends-on"},
					Not:     &config.Condition{Attr: map[string]config.AttrCondition{"enforced": testEq("true")}},
				}))
				cfg.Projections = []config.ProjectionSpec{{
					Name: "enforced",
					When: config.Condition{Inbound: config.EdgeCondition{Edge: "depends-on"}},
				}}
				return cfg
			}(),
			phrase: "cannot both hold",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.cfg.Validate(); err != nil {
				t.Fatalf("Validate: %v, want a configuration lint can read", err)
			}
			findings := testLint(tt.cfg)

			f := assertFinding(t, findings, FindingUnfirableRule, tt.cfg.Rules[0].Name, model.SeverityError, tt.phrase)
			if f.Fix == "" {
				t.Error("fix is empty, want a remedy on every lint finding that has one")
			}
		})
	}
}

// TestUnsatisfiableConditionInKinds covers the two contradictions only a
// multi-kind corpus can write: a kind an edge cannot join, and a value outside
// the vocabulary of the kind the rule pinned.
func TestUnsatisfiableConditionInKinds(t *testing.T) {
	base := func() config.Config {
		return config.Config{
			Preset:      config.PresetSpec,
			StatusField: config.DefaultStatusField,
			Kinds: map[string]config.KindSpec{
				"clause":  {Dir: "spec/clauses", StatusValues: []string{"proposed", "accepted"}},
				"conform": {Dir: "spec/conform", StatusValues: []string{"draft"}},
			},
			Edges: []config.EdgeSpec{{
				Name: "enforces", Key: "enforces", Direction: config.DirectionForward,
				From: []string{"conform"}, To: []string{"clause"},
			}},
		}
	}

	t.Run("a kind no edge endpoint admits", func(t *testing.T) {
		cfg := base()
		cfg.Rules = []config.Rule{testRule("wrong_kind", model.SeverityError, config.Condition{
			Inbound: config.EdgeCondition{Edge: "enforces"},
			Attr:    map[string]config.AttrCondition{config.KeyKind: testEq("conform")},
		})}

		findings := testLint(cfg)

		assertFinding(t, findings, FindingUnfirableRule, "wrong_kind", model.SeverityError, "no document kind satisfies")
	})

	t.Run("a status outside the pinned kind's vocabulary", func(t *testing.T) {
		cfg := base()
		cfg.Rules = []config.Rule{testRule("wrong_status", model.SeverityError, config.Condition{
			Attr: map[string]config.AttrCondition{
				config.KeyKind:            testEq("conform"),
				config.DefaultStatusField: testEq("accepted"),
			},
		})}

		findings := testLint(cfg)

		assertFinding(t, findings, FindingUnfirableRule, "wrong_status", model.SeverityError, `is outside draft`)
	})

	t.Run("a one-hop clause no neighbour could answer", func(t *testing.T) {
		cfg := base()
		cfg.Rules = []config.Rule{testRule("bad_neighbour", model.SeverityError, config.Condition{
			ViaInbound: &config.ViaCondition{
				Edge: "enforces",
				Attr: map[string]config.AttrCondition{config.DefaultStatusField: testEq("accepted")},
			},
		})}

		findings := testLint(cfg)

		assertFinding(t, findings, FindingUnfirableRule, "bad_neighbour", model.SeverityError,
			"no enforces neighbour has status \"accepted\"")
	})

	t.Run("one-hop clause checks kind contains/subset_of and case-folded kind", func(t *testing.T) {
		cfg := base()
		cfg.Rules = []config.Rule{
			testRule("via_kind_subset_bad", model.SeverityError, config.Condition{
				Via: &config.ViaCondition{
					Edge: "enforces",
					Attr: map[string]config.AttrCondition{config.KeyKind: {SubsetOf: []string{"conform"}}},
				},
			}),
			testRule("via_kind_contains_bad", model.SeverityError, config.Condition{
				Via: &config.ViaCondition{
					Edge: "enforces",
					Attr: map[string]config.AttrCondition{config.KeyKind: testContains("conform")},
				},
			}),
			testRule("via_kind_case_ok", model.SeverityWarn, config.Condition{
				Via: &config.ViaCondition{
					Edge: "enforces",
					Attr: map[string]config.AttrCondition{config.KeyKind: testEq("CLAUSE")},
				},
			}),
		}

		findings := testLint(cfg)

		assertFinding(t, findings, FindingUnfirableRule, "via_kind_subset_bad", model.SeverityError, "no enforces neighbour has kind in conform")
		assertFinding(t, findings, FindingUnfirableRule, "via_kind_contains_bad", model.SeverityError, `no enforces neighbour is of kind "conform"`)
		if f, ok := findingFor(findings, FindingUnfirableRule, "via_kind_case_ok"); ok {
			t.Errorf("via_kind_case_ok: unexpected unfirable_rule for case-folded kind: %+v", f)
		}
	})

	t.Run("multi-kind mixed scalar/list field respects kind narrowing", func(t *testing.T) {
		cfg := base()
		c := cfg.Kinds["clause"]
		c.Fields = map[string]config.FieldSpec{"tag": {Type: config.FieldTypeScalar}}
		cfg.Kinds["clause"] = c
		cf := cfg.Kinds["conform"]
		cf.Fields = map[string]config.FieldSpec{"tag": {Type: config.FieldTypeList}}
		cfg.Kinds["conform"] = cf
		cfg.Rules = []config.Rule{
			testRule("unnarrowed_mixed", model.SeverityWarn, config.Condition{
				Attr:  map[string]config.AttrCondition{"tag": {SubsetOf: []string{"a"}}},
				AnyOf: []config.Condition{{Attr: map[string]config.AttrCondition{"tag": {SubsetOf: []string{"b"}}}}},
			}),
			testRule("narrowed_scalar", model.SeverityError, config.Condition{
				Attr: map[string]config.AttrCondition{
					config.KeyKind: testEq("clause"),
					"tag":          {SubsetOf: []string{"a"}},
				},
				AnyOf: []config.Condition{{Attr: map[string]config.AttrCondition{"tag": {SubsetOf: []string{"b"}}}}},
			}),
		}

		findings := testLint(cfg)

		if f, ok := findingFor(findings, FindingUnfirableRule, "unnarrowed_mixed"); ok {
			t.Errorf("unnarrowed_mixed: unexpected unfirable_rule when conform allows empty list: %+v", f)
		}
		assertFinding(t, findings, FindingUnfirableRule, "narrowed_scalar", model.SeverityError, "cannot be a subset of both a and b")
	})
}

// TestUnsatisfiableAlternative reports the one dead alternative of a rule that
// still has a live one, which is a different finding from a dead rule.
func TestUnsatisfiableAlternative(t *testing.T) {
	cfg := testConfig(testRule("half_dead", model.SeverityWarn, config.Condition{
		AnyOf: []config.Condition{
			testAttr(config.DefaultStatusField, testEq(config.StatusAccepted)),
			testAttr(config.DefaultStatusField, testEq("retired")),
		},
	}))

	findings := testLint(cfg)

	assertFinding(t, findings, FindingUnsatisfiableCondition, "half_dead", model.SeverityError, "one alternative contradicts itself")
	assertNoFinding(t, findings, FindingUnfirableRule)
}

func TestTautologicalRule(t *testing.T) {
	t.Run("a rule that constrains nothing", func(t *testing.T) {
		cfg := testConfig(testRule("everything", model.SeverityWarn, config.Condition{}))

		findings := testLint(cfg)

		assertFinding(t, findings, FindingTautologicalRule, "everything", model.SeverityWarn, "constrains nothing")
	})

	t.Run("alternatives that exhaust a vocabulary", func(t *testing.T) {
		alternatives := make([]config.Condition, 0, len(testStatuses))
		for _, status := range testStatuses {
			alternatives = append(alternatives, testAttr(config.DefaultStatusField, testEq(status)))
		}
		cfg := testConfig(testRule("every_status", model.SeverityWarn, config.Condition{AnyOf: alternatives}))

		findings := testLint(cfg)

		assertFinding(t, findings, FindingTautologicalRule, "every_status", model.SeverityWarn,
			"cover the whole vocabulary of status")
	})

	t.Run("alternatives that leave one value out", func(t *testing.T) {
		alternatives := make([]config.Condition, 0, len(testStatuses))
		for _, status := range testStatuses[1:] {
			alternatives = append(alternatives, testAttr(config.DefaultStatusField, testEq(status)))
		}
		cfg := testConfig(testRule("most_statuses", model.SeverityWarn, config.Condition{AnyOf: alternatives}))

		assertNoFinding(t, testLint(cfg), FindingTautologicalRule)
	})
}

func TestSubsumedAndShadowedRules(t *testing.T) {
	narrow := config.Condition{
		NotInbound: "supersedes",
		Attr:       map[string]config.AttrCondition{config.DefaultStatusField: testEq(config.StatusAccepted)},
	}
	wide := testAttr(config.DefaultStatusField, testEq(config.StatusAccepted))

	t.Run("a rule that says what a weaker one already says", func(t *testing.T) {
		cfg := testConfig(
			testRule("wide_rule", model.SeverityWarn, wide),
			testRule("narrow_rule", model.SeverityWarn, narrow),
		)

		findings := testLint(cfg)

		f := assertFinding(t, findings, FindingSubsumedRule, "narrow_rule", model.SeverityWarn, "fires only where wide_rule fires")
		if len(f.Related) != 1 {
			t.Errorf("related = %v, want the rule that subsumes it", f.Related)
		}
		assertNoFinding(t, findings, FindingShadowedRule)
	})

	t.Run("a stronger rule inside a weaker one is shadowed", func(t *testing.T) {
		cfg := testConfig(
			testRule("wide_rule", model.SeverityWarn, wide),
			testRule("narrow_rule", model.SeverityError, narrow),
		)

		findings := testLint(cfg)

		assertFinding(t, findings, FindingShadowedRule, "narrow_rule", model.SeverityWarn, "already reports at warn")
	})

	t.Run("two rules that say the same thing are reported once", func(t *testing.T) {
		cfg := testConfig(
			testRule("first", model.SeverityWarn, wide),
			testRule("second", model.SeverityWarn, wide),
		)

		findings := testLint(cfg)

		if _, reported := findingFor(findings, FindingSubsumedRule, "first"); reported {
			t.Error("the earlier rule was reported, want the pair reported against the later one")
		}
		assertFinding(t, findings, FindingSubsumedRule, "second", model.SeverityWarn, "fires only where first fires")
	})

	t.Run("unrelated rules are left alone", func(t *testing.T) {
		cfg := testConfig(
			testRule("first", model.SeverityWarn, testAttr(config.DefaultStatusField, testEq(config.StatusAccepted))),
			testRule("second", model.SeverityWarn, testAttr(config.DefaultStatusField, testEq(config.StatusProposed))),
		)

		assertNoFinding(t, testLint(cfg), FindingSubsumedRule)
	})
}

func TestRuleLintAllow(t *testing.T) {
	narrowCond := config.Condition{
		NotInbound: "supersedes",
		Attr:       map[string]config.AttrCondition{config.DefaultStatusField: testEq(config.StatusAccepted)},
	}
	wideCond := testAttr(config.DefaultStatusField, testEq(config.StatusAccepted))

	t.Run("allow: [subsumed] on the reported narrow rule suppresses subsumed_rule", func(t *testing.T) {
		for _, wideSev := range []model.Severity{model.SeverityWarn, model.SeverityError} {
			wide := testRule("wide_rule", wideSev, wideCond)
			narrow := testRule("narrow_rule", model.SeverityWarn, narrowCond)
			narrow.Lint = &config.RuleLint{Allow: []string{config.LintAllowSubsumed}}

			findings := testLint(testConfig(wide, narrow))

			assertNoFinding(t, findings, FindingSubsumedRule)
			assertNoFinding(t, findings, FindingShadowedRule)
		}
	})

	t.Run("allow: [subsumed] on the subsuming wide rule does not suppress subsumed_rule reported on the narrow rule", func(t *testing.T) {
		wide := testRule("wide_rule", model.SeverityWarn, wideCond)
		wide.Lint = &config.RuleLint{Allow: []string{config.LintAllowSubsumed}}
		narrow := testRule("narrow_rule", model.SeverityWarn, narrowCond)

		findings := testLint(testConfig(wide, narrow))

		assertFinding(t, findings, FindingSubsumedRule, "narrow_rule", model.SeverityWarn, "fires only where wide_rule fires")
	})

	t.Run("mutual implication reports the later rule so allow on the later rule suppresses it while on the earlier rule it does not", func(t *testing.T) {
		earlierAllow := testRule("first", model.SeverityWarn, wideCond)
		earlierAllow.Lint = &config.RuleLint{Allow: []string{config.LintAllowSubsumed}}
		secondPlain := testRule("second", model.SeverityWarn, wideCond)

		findings := testLint(testConfig(earlierAllow, secondPlain))
		assertFinding(t, findings, FindingSubsumedRule, "second", model.SeverityWarn, "fires only where first fires")

		earlierPlain := testRule("first", model.SeverityWarn, wideCond)
		secondAllow := testRule("second", model.SeverityWarn, wideCond)
		secondAllow.Lint = &config.RuleLint{Allow: []string{config.LintAllowSubsumed}}

		assertNoFinding(t, testLint(testConfig(earlierPlain, secondAllow)), FindingSubsumedRule)
	})

	t.Run("allow: [shadowed] on the reported narrow rule suppresses shadowed_rule", func(t *testing.T) {
		wide := testRule("wide_rule", model.SeverityWarn, wideCond)
		narrow := testRule("narrow_rule", model.SeverityError, narrowCond)
		narrow.Lint = &config.RuleLint{Allow: []string{config.LintAllowShadowed}}

		findings := testLint(testConfig(wide, narrow))

		assertNoFinding(t, findings, FindingShadowedRule)
		assertNoFinding(t, findings, FindingSubsumedRule)
	})

	t.Run("allow: [shadowed] on the subsuming wide rule does not suppress shadowed_rule reported on the narrow rule", func(t *testing.T) {
		wide := testRule("wide_rule", model.SeverityWarn, wideCond)
		wide.Lint = &config.RuleLint{Allow: []string{config.LintAllowShadowed}}
		narrow := testRule("narrow_rule", model.SeverityError, narrowCond)

		findings := testLint(testConfig(wide, narrow))

		assertFinding(t, findings, FindingShadowedRule, "narrow_rule", model.SeverityWarn, "already reports at warn")
	})

	t.Run("allow: [shadowed] on the reported narrow rule does not suppress subsumed_rule", func(t *testing.T) {
		wide := testRule("wide_rule", model.SeverityWarn, wideCond)
		narrow := testRule("narrow_rule", model.SeverityWarn, narrowCond)
		narrow.Lint = &config.RuleLint{Allow: []string{config.LintAllowShadowed}}

		findings := testLint(testConfig(wide, narrow))

		assertFinding(t, findings, FindingSubsumedRule, "narrow_rule", model.SeverityWarn, "fires only where wide_rule fires")
	})

	t.Run("allow: [subsumed] on the reported narrow rule does not suppress shadowed_rule", func(t *testing.T) {
		wide := testRule("wide_rule", model.SeverityWarn, wideCond)
		narrow := testRule("narrow_rule", model.SeverityError, narrowCond)
		narrow.Lint = &config.RuleLint{Allow: []string{config.LintAllowSubsumed}}

		findings := testLint(testConfig(wide, narrow))

		assertFinding(t, findings, FindingShadowedRule, "narrow_rule", model.SeverityWarn, "already reports at warn")
	})

	t.Run("allow: [subsumed, shadowed] on the reported narrow rules suppresses both overlap codes", func(t *testing.T) {
		both := []string{config.LintAllowSubsumed, config.LintAllowShadowed}
		wide := testRule("wide_rule", model.SeverityWarn, wideCond)
		subsumed := testRule("subsumed_narrow", model.SeverityWarn, narrowCond)
		subsumed.Lint = &config.RuleLint{Allow: both}
		shadowed := testRule("shadowed_narrow", model.SeverityError, narrowCond)
		shadowed.Lint = &config.RuleLint{Allow: both}

		findings := testLint(testConfig(wide, subsumed, shadowed))

		assertNoFinding(t, findings, FindingSubsumedRule)
		assertNoFinding(t, findings, FindingShadowedRule)
	})

	t.Run("absence of lint key or empty allow still reports subsumed_rule and shadowed_rule", func(t *testing.T) {
		cases := []struct {
			name string
			lint *config.RuleLint
		}{
			{name: "nil lint", lint: nil},
			{name: "nil allow", lint: &config.RuleLint{}},
			{name: "empty allow", lint: &config.RuleLint{Allow: []string{}}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				wide := testRule("wide_rule", model.SeverityWarn, wideCond)
				subsumed := testRule("subsumed_narrow", model.SeverityWarn, narrowCond)
				subsumed.Lint = tc.lint
				shadowed := testRule("shadowed_narrow", model.SeverityError, narrowCond)
				shadowed.Lint = tc.lint

				findings := testLint(testConfig(wide, subsumed, shadowed))

				assertFinding(t, findings, FindingSubsumedRule, "subsumed_narrow", model.SeverityWarn, "fires only where wide_rule fires")
				assertFinding(t, findings, FindingShadowedRule, "shadowed_narrow", model.SeverityWarn, "already reports at warn")
			})
		}
	})

	t.Run("allow: [subsumed, shadowed] never suppresses other layer 1 findings", func(t *testing.T) {
		both := &config.RuleLint{Allow: []string{config.LintAllowSubsumed, config.LintAllowShadowed}}

		unfirable := testRule("unfirable", model.SeverityError, config.Condition{
			Attr: map[string]config.AttrCondition{
				config.DefaultStatusField: testEq("nonexistent"),
			},
		})
		unfirable.Lint = both

		halfDead := testRule("half_dead", model.SeverityWarn, config.Condition{
			AnyOf: []config.Condition{
				testAttr(config.DefaultStatusField, testEq(config.StatusAccepted)),
				testAttr(config.DefaultStatusField, testEq("retired")),
			},
		})
		halfDead.Lint = both

		tautological := testRule("tautological", model.SeverityWarn, config.Condition{})
		tautological.Lint = both

		drift := testRule(model.RuleStatusDrift, model.SeverityError, wideCond)
		drift.Lint = both
		orphan := testRule(model.RuleSupersededOrphan, model.SeverityWarn, wideCond)
		orphan.Lint = both

		caseMismatch := testRule("case_mismatch", model.SeverityWarn, testAttr("tag", testEq("alpha")))
		caseMismatch.Lint = both

		wideBranches := make([]config.Condition, 0, maxConjuncts+1)
		for range maxConjuncts + 1 {
			wideBranches = append(wideBranches, testAttr(config.DefaultStatusField, testEq(config.StatusAccepted)))
		}
		tooWide := testRule("too_wide", model.SeverityWarn, config.Condition{AnyOf: wideBranches})
		tooWide.Lint = both

		cfg := testConfig(unfirable, halfDead, tautological, drift, orphan, caseMismatch, tooWide)
		cfg.Fields = map[string]config.FieldSpec{"tag": {OneOf: []string{"Alpha"}}}

		findings := testLint(cfg)

		assertFinding(t, findings, FindingUnfirableRule, "unfirable", model.SeverityError, "every alternative contradicts itself")
		assertFinding(t, findings, FindingUnsatisfiableCondition, "half_dead", model.SeverityError, "one alternative contradicts itself")
		assertFinding(t, findings, FindingTautologicalRule, "tautological", model.SeverityWarn, "constrains nothing")
		assertFinding(t, findings, FindingAmbivalentFix, model.RuleSupersededOrphan, model.SeverityError, "its fix sets status: withdrawn")
		assertFinding(t, findings, FindingFieldCaseMismatch, "case_mismatch", model.SeverityWarn, `matches one_of entry "Alpha"`)
		assertFinding(t, findings, FindingConditionTooWide, "too_wide", model.SeverityWarn, "expands past")
	})

	t.Run("allow: [subsumed, shadowed] never suppresses layer 2 or layer 3 findings", func(t *testing.T) {
		both := &config.RuleLint{Allow: []string{config.LintAllowSubsumed, config.LintAllowShadowed}}
		silent := testRule("never_fires", model.SeverityWarn, testAttr(config.DefaultStatusField, testEq(config.StatusWithdrawn)))
		silent.Lint = both
		always := testRule("always_fires", model.SeverityWarn, testAttr(config.KeyTitle, testNot("nothing")))
		always.Lint = both
		mismatched := testRule("bad_fixture", model.SeverityWarn, testAttr(config.DefaultStatusField, testEq(config.StatusAccepted)))
		mismatched.Lint = both

		corpusDir := testCorpus(t, map[string]string{
			"0001-a-decision.md": testDocument("A decision", config.StatusAccepted),
		})
		fixturesDir := testCorpus(t, map[string]string{
			"never_fires/ok/0001-a-decision.md":     testDocument("A decision", config.StatusAccepted),
			"bad_fixture/ruleid/0001-a-decision.md": testDocument("A decision", config.StatusProposed),
			"bad_fixture/ok/0001-a-decision.md":     testDocument("A decision", config.StatusProposed),
		})

		cfg := testConfig(silent, always, mismatched)
		g, err := corpusGraph(cfg.Reroot(map[string]string{"": corpusDir}))
		if err != nil {
			t.Fatalf("corpusGraph: %v", err)
		}
		findings, err := Run(Options{
			Config:   cfg,
			Locator:  NewLocator("", cfg.Preset),
			Corpus:   g,
			Fixtures: fixturesDir,
			Root:     corpusDir,
			Reported: corpusDir,
		})
		if err != nil {
			t.Fatalf("Run: %v", err)
		}

		assertFinding(t, findings, FindingNeverFired, "never_fires", model.SeverityWarn, "fired on 0 of 1 documents")
		assertFinding(t, findings, FindingAlwaysFired, "always_fires", model.SeverityWarn, "fired on 1 of 1 documents")
		assertFinding(t, findings, FindingMissingFixture, "never_fires", model.SeverityWarn, "has no ruleid fixture")
		assertFinding(t, findings, FindingFixtureMismatch, "bad_fixture", model.SeverityError, "did not fire in")
	})
}

// TestAmbivalentFix constructs the conflict the built-in remedies could have:
// two rules DocDag generates a `set status:` fix for, written so they can both
// fire on one document and demand two different values there.
func TestAmbivalentFix(t *testing.T) {
	t.Run("two remedies demanding different values", func(t *testing.T) {
		cfg := testConfig(
			testRule(model.RuleStatusDrift, model.SeverityError, testAttr(config.DefaultStatusField, testEq(config.StatusAccepted))),
			testRule(model.RuleSupersededOrphan, model.SeverityWarn, testAttr(config.DefaultStatusField, testEq(config.StatusAccepted))),
		)

		findings := testLint(cfg)

		assertFinding(t, findings, FindingAmbivalentFix, model.RuleSupersededOrphan, model.SeverityError,
			"its fix sets status: withdrawn where status_drift sets status: superseded")
	})

	t.Run("the preset's own pair cannot both fire", func(t *testing.T) {
		assertNoFinding(t, testLint(config.ADRPreset()), FindingAmbivalentFix)
	})
}

func TestUnusedEdge(t *testing.T) {
	t.Run("an edge nothing reads", func(t *testing.T) {
		cfg := testConfig()
		cfg.Edges = append(cfg.Edges, config.EdgeSpec{Name: "mentions", Key: "mentions", Direction: config.DirectionForward})

		findings := testLint(cfg)

		assertFinding(t, findings, FindingUnusedEdge, "mentions", model.SeverityWarn, "no rule, projection, target")
	})

	readers := []struct {
		name string
		read func(cfg *config.Config)
	}{
		{name: "a rule that names it", read: func(cfg *config.Config) {
			cfg.Rules = append(cfg.Rules, testRule("reads", model.SeverityWarn, config.Condition{NotOutbound: "mentions"}))
		}},
		{name: "a projection that names it", read: func(cfg *config.Config) {
			cfg.Projections = append(cfg.Projections, config.ProjectionSpec{
				Name: "mentioned",
				When: config.Condition{Inbound: config.EdgeCondition{Edge: "mentions"}},
			})
		}},
		{name: "a path constraint that walks it", read: func(cfg *config.Config) {
			cfg.PathConstraints = []config.PathConstraint{{
				Name: "no_mentions", Path: []string{"mentions", "supersedes"}, Equals: config.PathEqualsNone,
			}}
		}},
		{name: "another edge's leaf_of", read: func(cfg *config.Config) {
			cfg.Edges[0].Target = &config.TargetCondition{LeafOf: "mentions"}
		}},
		{name: "a derived edge that produces it", read: func(cfg *config.Config) {
			cfg.DerivedEdges = []config.DerivedEdgeSpec{{
				Field: "note", Pattern: `mentions (\S+)`, Edge: "mentions", Direction: config.DirectionForward,
			}}
		}},
		{name: "an inverse key it mirrors", read: func(cfg *config.Config) {
			cfg.Edges[len(cfg.Edges)-1].Inverse = "mentioned-by"
		}},
		{name: "a degree bound a check reads", read: func(cfg *config.Config) {
			cfg.Edges[len(cfg.Edges)-1].MaxInbound = 1
		}},
	}
	for _, tt := range readers {
		t.Run(tt.name+" is a use", func(t *testing.T) {
			cfg := testConfig()
			cfg.Edges = append(cfg.Edges, config.EdgeSpec{Name: "mentions", Key: "mentions", Direction: config.DirectionForward})
			tt.read(&cfg)

			if err := cfg.Validate(); err != nil {
				t.Fatalf("Validate: %v", err)
			}
			assertNoFinding(t, testLint(cfg), FindingUnusedEdge)
		})
	}

	t.Run("the engine's own edges are never unused", func(t *testing.T) {
		cfg := testConfig()
		cfg.Edges = []config.EdgeSpec{
			{Name: "supersedes", Key: "supersedes", Direction: config.DirectionForward},
			{Name: "depends-on", Key: "depends-on", Direction: config.DirectionForward},
		}

		assertNoFinding(t, testLint(cfg), FindingUnusedEdge)
	})
}

func TestUnusedStatus(t *testing.T) {
	t.Run("a vocabulary no condition reads", func(t *testing.T) {
		cfg := testConfig(testRule("degree_only", model.SeverityWarn, config.Condition{NotInbound: "supersedes"}))

		findings := testLint(cfg)

		assertFinding(t, findings, FindingUnusedStatus, "status_values", model.SeverityWarn,
			"are read by no rule, projection or target condition")
	})

	t.Run("a vocabulary a rule reads", func(t *testing.T) {
		cfg := testConfig(testRule("reads_status", model.SeverityWarn, testAttr(config.DefaultStatusField, testEq(config.StatusAccepted))))

		assertNoFinding(t, testLint(cfg), FindingUnusedStatus)
	})

	t.Run("a kind's vocabulary nothing reads", func(t *testing.T) {
		cfg := config.Config{
			Preset:      config.PresetSpec,
			StatusField: config.DefaultStatusField,
			Kinds: map[string]config.KindSpec{
				"clause": {Dir: "spec/clauses", StatusValues: []string{"proposed", "accepted"}},
				"pm":     {Dir: "spec/pm", StatusValues: []string{"draft", "published"}},
			},
			Edges: []config.EdgeSpec{{Name: "about", Key: "about", Direction: config.DirectionForward, From: []string{"clause"}, To: []string{"pm"}}},
			Rules: []config.Rule{testRule("clause_status", model.SeverityWarn, config.Condition{
				Attr: map[string]config.AttrCondition{
					config.KeyKind:            testEq("clause"),
					config.DefaultStatusField: testEq("accepted"),
				},
			})},
		}

		findings := testLint(cfg)

		assertFinding(t, findings, FindingUnusedStatus, "pm", model.SeverityWarn, `the status_values of kind "pm"`)
		if _, reported := findingFor(findings, FindingUnusedStatus, "clause"); reported {
			t.Error("the clause vocabulary was reported, want the kind a rule reads left alone")
		}
	})
}

func TestProjectionFindings(t *testing.T) {
	t.Run("a projection no document can satisfy", func(t *testing.T) {
		cfg := testConfig()
		cfg.Projections = []config.ProjectionSpec{{
			Name: "impossible",
			When: config.Condition{
				Inbound:    config.EdgeCondition{Edge: "supersedes"},
				NotInbound: "supersedes",
			},
		}}

		findings := testLint(cfg)

		assertFinding(t, findings, FindingUnsatisfiableProjection, "impossible", model.SeverityError, "every alternative contradicts itself")
	})

	t.Run("a projection every document satisfies", func(t *testing.T) {
		alternatives := make([]config.ProjectionAlt, 0, len(testStatuses))
		for _, status := range testStatuses {
			alternatives = append(alternatives, config.ProjectionAlt{When: testAttr(config.DefaultStatusField, testEq(status))})
		}
		cfg := testConfig()
		cfg.Projections = []config.ProjectionSpec{{Name: "always", AnyOf: alternatives}}

		findings := testLint(cfg)

		assertFinding(t, findings, FindingTautologicalProjection, "always", model.SeverityWarn, "cover the whole vocabulary")
	})
}

func TestConditionTooWide(t *testing.T) {
	cfg := testConfig(testRule("wide", model.SeverityWarn, testWide(3, 5)))

	findings := testLint(cfg)

	assertFinding(t, findings, FindingConditionTooWide, "wide", model.SeverityWarn, "expands past 64 alternatives")
}

func TestPreferTarget(t *testing.T) {
	withPath := func(constraint config.PathConstraint) config.Config {
		cfg := testConfig()
		cfg.PathConstraints = []config.PathConstraint{constraint}
		return cfg
	}

	t.Run("a two-step path that must reach nothing", func(t *testing.T) {
		cfg := withPath(config.PathConstraint{
			Name: "no_replaced_dependencies",
			Path: []string{"depends-on", "supersedes"},
			// The walk is supersedes ∘ depends-on: what a document depends on
			// must have no outbound supersedes, which is what an edge's own
			// target condition says one hop shorter.
			Equals: config.PathEqualsNone,
		})

		findings := testLint(cfg)

		f := assertFinding(t, findings, FindingPreferTarget, "no_replaced_dependencies", model.SeverityWarn,
			"target: {not_outbound: supersedes} on edge depends-on")
		if len(f.Related) != 1 {
			t.Errorf("related = %v, want the edge that would carry the target", f.Related)
		}
	})

	t.Run("a reversed second step reads as not_inbound", func(t *testing.T) {
		cfg := withPath(config.PathConstraint{
			Name:   "leaves_only",
			Path:   []string{"depends-on", "^supersedes"},
			Equals: config.PathEqualsNone,
		})

		assertFinding(t, testLint(cfg), FindingPreferTarget, "leaves_only", model.SeverityWarn,
			"target: {not_inbound: supersedes} on edge depends-on")
	})

	misses := []struct {
		name       string
		constraint config.PathConstraint
	}{
		{
			name:       "a one-step path is about the documents an edge leaves",
			constraint: config.PathConstraint{Name: "one_step", Path: []string{"depends-on"}, Equals: config.PathEqualsNone},
		},
		{
			name:       "a path walked backwards starts where no target condition can",
			constraint: config.PathConstraint{Name: "reversed", Path: []string{"^depends-on", "supersedes"}, Equals: config.PathEqualsNone},
		},
		{
			name:       "a comparison against a second walk is not an empty set",
			constraint: config.PathConstraint{Name: "subset", Path: []string{"depends-on", "supersedes"}, SubsetOf: []string{"supersedes"}},
		},
	}
	for _, tt := range misses {
		t.Run(tt.name, func(t *testing.T) {
			cfg := withPath(tt.constraint)
			if err := cfg.Validate(); err != nil {
				t.Fatalf("Validate: %v", err)
			}

			assertNoFinding(t, testLint(cfg), FindingPreferTarget)
		})
	}
}

// TestPresetsLintClean is what keeps a preset edit honest: DocDag ships two
// configurations, and a check that reports on configurations has to answer for
// its own.
func TestPresetsLintClean(t *testing.T) {
	for _, name := range []string{config.PresetADR, config.PresetSpec} {
		t.Run(name+" lints clean", func(t *testing.T) {
			cfg, err := config.Preset(name)
			if err != nil {
				t.Fatalf("Preset(%q): %v", name, err)
			}

			findings := testLint(cfg)

			if len(findings) > 0 {
				t.Errorf("findings = %s, want the shipped preset to lint clean", formatFindings(findings))
			}
		})
	}
}

// TestFindingsAreSorted checks the order every report is read in.
func TestFindingsAreSorted(t *testing.T) {
	cfg := testConfig(
		testRule("b_rule", model.SeverityWarn, config.Condition{}),
		testRule("a_rule", model.SeverityError, config.Condition{
			Inbound:    config.EdgeCondition{Edge: "supersedes"},
			NotInbound: "supersedes",
		}),
	)

	findings := testLint(cfg)

	if len(findings) < 2 {
		t.Fatalf("findings = %s, want both rules reported", formatFindings(findings))
	}
	if !slices.IsSortedFunc(findings, func(a, b model.Finding) int { return a.Severity.Rank() - b.Severity.Rank() }) {
		t.Errorf("findings = %s, want errors before warnings", formatFindings(findings))
	}
}

func strptr(v string) *string { return &v }

// TestEmptyListAndSoundnessBoundaries verifies that lint never reports UNSAT
// on conditions that a valid runtime document (such as one with an empty list)
// actually satisfies under graph.MatchCondition.
func TestEmptyListAndSoundnessBoundaries(t *testing.T) {
	runMatch := func(cfg config.Config, attrs map[string]any, cond config.Condition) bool {
		g := model.NewGraph()
		g.Nodes["0001"] = &model.Node{
			ID:     "0001",
			Status: config.StatusAccepted,
			Attrs:  attrs,
		}
		return graph.MatchCondition(g, cfg, cond, "0001", time.Time{})
	}

	t.Run("disjoint subset_of on an emptyable list field is SAT via empty list", func(t *testing.T) {
		cond := config.Condition{
			Attr:  map[string]config.AttrCondition{"tags": {SubsetOf: []string{"a"}}},
			AnyOf: []config.Condition{{Attr: map[string]config.AttrCondition{"tags": {SubsetOf: []string{"b"}}}}},
		}
		cfg := testConfig(testRule("empty_list_disjoint", model.SeverityWarn, cond))
		cfg.Fields = map[string]config.FieldSpec{
			"tags": {Type: config.FieldTypeList, OneOf: []string{"a", "b"}},
		}

		if !runMatch(cfg, map[string]any{"status": "accepted", "tags": []any{}}, cond) {
			t.Fatal("runtime MatchCondition = false on empty list [], want true")
		}
		findings := testLint(cfg)
		assertNoFinding(t, findings, FindingUnfirableRule)
		assertNoFinding(t, findings, FindingUnsatisfiableCondition)
	})

	t.Run("subset_of disjoint from closed domain on an emptyable list field is SAT", func(t *testing.T) {
		cond := testAttr("tags", config.AttrCondition{SubsetOf: []string{"c"}})
		cfg := testConfig(testRule("empty_list_outside", model.SeverityWarn, cond))
		cfg.Fields = map[string]config.FieldSpec{
			"tags": {Type: config.FieldTypeList, OneOf: []string{"a", "b"}},
		}

		if !runMatch(cfg, map[string]any{"status": "accepted", "tags": []any{}}, cond) {
			t.Fatal("runtime MatchCondition = false on empty list [], want true")
		}
		findings := testLint(cfg)
		assertNoFinding(t, findings, FindingUnfirableRule)
		assertNoFinding(t, findings, FindingUnsatisfiableCondition)
	})

	t.Run("empty subset_of on an undeclared key is SAT", func(t *testing.T) {
		cond := testAttr("tags", config.AttrCondition{SubsetOf: []string{}})
		cfg := testConfig(testRule("empty_subset_undeclared", model.SeverityWarn, cond))

		if !runMatch(cfg, map[string]any{"status": "accepted", "tags": []any{}}, cond) {
			t.Fatal("runtime MatchCondition = false on empty list [], want true")
		}
		findings := testLint(cfg)
		assertNoFinding(t, findings, FindingUnfirableRule)
		assertNoFinding(t, findings, FindingUnsatisfiableCondition)
	})

	t.Run("via empty subset_of and disjoint subset_of on emptyable list field are SAT", func(t *testing.T) {
		cfg := testConfig(
			testRule("via_empty_list_empty_subset", model.SeverityWarn, config.Condition{
				Via: &config.ViaCondition{
					Edge: "supersedes",
					Attr: map[string]config.AttrCondition{"tags": {SubsetOf: []string{}}},
				},
			}),
			testRule("via_empty_list_outside_subset", model.SeverityWarn, config.Condition{
				Via: &config.ViaCondition{
					Edge: "supersedes",
					Attr: map[string]config.AttrCondition{"tags": {SubsetOf: []string{"c"}}},
				},
			}),
		)
		cfg.Fields = map[string]config.FieldSpec{
			"tags": {Type: config.FieldTypeList, OneOf: []string{"a", "b"}},
		}
		findings := testLint(cfg)
		assertNoFinding(t, findings, FindingUnfirableRule)
		assertNoFinding(t, findings, FindingUnsatisfiableCondition)
	})

	t.Run("contains X with contains Y and contains X with not X are SAT on min_items >= 1 list", func(t *testing.T) {
		bothContains := config.Condition{
			Attr:  map[string]config.AttrCondition{"tags": testContains("a")},
			AnyOf: []config.Condition{{Attr: map[string]config.AttrCondition{"tags": testContains("b")}}},
		}
		containsAndNot := config.Condition{
			Attr:  map[string]config.AttrCondition{"tags": testContains("a")},
			AnyOf: []config.Condition{{Attr: map[string]config.AttrCondition{"tags": testNot("a")}}},
		}
		cfg := testConfig(
			testRule("list_two_contains", model.SeverityWarn, bothContains),
			testRule("list_contains_not", model.SeverityWarn, containsAndNot),
		)
		cfg.Fields = map[string]config.FieldSpec{
			"tags": {Type: config.FieldTypeList, MinItems: 1, OneOf: []string{"a", "b"}},
		}

		if !runMatch(cfg, map[string]any{"status": "accepted", "tags": []any{"a", "b"}}, bothContains) {
			t.Fatal("runtime MatchCondition = false for list [a, b] on two contains")
		}
		if !runMatch(cfg, map[string]any{"status": "accepted", "tags": []any{"a"}}, containsAndNot) {
			t.Fatal("runtime MatchCondition = false for list [a] on contains a + not a")
		}
		findings := testLint(cfg)
		assertNoFinding(t, findings, FindingUnfirableRule)
		assertNoFinding(t, findings, FindingUnsatisfiableCondition)
	})

	t.Run("deprecated field is not assumed scalar or non-empty", func(t *testing.T) {
		cond := config.Condition{
			Attr:  map[string]config.AttrCondition{"old": {SubsetOf: []string{"a"}}},
			AnyOf: []config.Condition{{Attr: map[string]config.AttrCondition{"old": {SubsetOf: []string{"b"}}}}},
		}
		cfg := testConfig(testRule("deprecated_disjoint", model.SeverityWarn, cond))
		cfg.Fields = map[string]config.FieldSpec{"old": {Deprecated: true}}

		findings := testLint(cfg)
		assertNoFinding(t, findings, FindingUnfirableRule)
		assertNoFinding(t, findings, FindingUnsatisfiableCondition)
	})

	t.Run("case-folded matching eq and contains or overlapping subset_of are SAT", func(t *testing.T) {
		cfg := testConfig(
			testRule("eq_contains_fold", model.SeverityWarn, config.Condition{
				Attr:  map[string]config.AttrCondition{config.DefaultStatusField: testEq("Accepted")},
				AnyOf: []config.Condition{{Attr: map[string]config.AttrCondition{config.DefaultStatusField: testContains("accepted")}}},
			}),
			testRule("subset_overlap_fold", model.SeverityWarn, config.Condition{
				Attr:  map[string]config.AttrCondition{config.DefaultStatusField: {SubsetOf: []string{"Accepted"}}},
				AnyOf: []config.Condition{{Attr: map[string]config.AttrCondition{config.DefaultStatusField: {SubsetOf: []string{"accepted"}}}}},
			}),
		)
		findings := testLint(cfg)
		assertNoFinding(t, findings, FindingUnfirableRule)
		assertNoFinding(t, findings, FindingUnsatisfiableCondition)
	})

	t.Run("negating an unsatisfiable via clause is not UNSAT", func(t *testing.T) {
		cfg := testConfig(testRule("not_unsat_via", model.SeverityWarn, config.Condition{
			Not: &config.Condition{
				Via: &config.ViaCondition{
					Edge: "supersedes",
					Attr: map[string]config.AttrCondition{config.DefaultStatusField: testEq("bogus")},
				},
			},
		}))
		findings := testLint(cfg)
		assertNoFinding(t, findings, FindingUnfirableRule)
		assertNoFinding(t, findings, FindingUnsatisfiableCondition)
	})

	t.Run("projection in via.Attr is never inlined into current node", func(t *testing.T) {
		cfg := testConfig(testRule("via_proj_not_inlined", model.SeverityWarn, config.Condition{
			NotInbound: "depends-on",
			Via: &config.ViaCondition{
				Edge: "supersedes",
				Attr: map[string]config.AttrCondition{"enforced": testEq("true")},
			},
		}))
		cfg.Projections = []config.ProjectionSpec{{
			Name: "enforced",
			When: config.Condition{Inbound: config.EdgeCondition{Edge: "depends-on"}},
		}}

		findings := testLint(cfg)
		assertNoFinding(t, findings, FindingUnfirableRule)
		assertNoFinding(t, findings, FindingUnsatisfiableCondition)
	})

	t.Run("narrowing a multi-branch projection produces no false dead-alternative error", func(t *testing.T) {
		cfg := config.SpecPreset()
		cfg.Rules = append(cfg.Rules,
			testRule("unenforced_effective", model.SeverityWarn, config.Condition{
				Attr:       map[string]config.AttrCondition{config.ProjectionEffective: testEq("true")},
				NotInbound: config.EdgeEnforces.String(),
			}),
			testRule("ineffective_must", model.SeverityWarn, config.Condition{
				Attr: map[string]config.AttrCondition{
					config.FieldModality:           testEq(config.ModalityMUST),
					config.ProjectionEffectiveMust: testEq("false"),
				},
			}),
		)

		findings := testLint(cfg)
		assertNoFinding(t, findings, FindingUnfirableRule)
		assertNoFinding(t, findings, FindingUnsatisfiableCondition)
	})

	t.Run("contains and negated subset_of is SAT on list field", func(t *testing.T) {
		cond := config.Condition{
			Attr: map[string]config.AttrCondition{"tags": testContains("a")},
			Not:  &config.Condition{Attr: map[string]config.AttrCondition{"tags": {SubsetOf: []string{"a"}}}},
		}
		cfg := testConfig(testRule("list_contains_not_subset", model.SeverityWarn, cond))
		cfg.Fields = map[string]config.FieldSpec{"tags": {Type: config.FieldTypeList, MinItems: 1, OneOf: []string{"a", "b"}}}

		if !runMatch(cfg, map[string]any{"status": "accepted", "tags": []any{"a", "b"}}, cond) {
			t.Fatal("runtime MatchCondition = false for list [a, b], want true")
		}
		findings := testLint(cfg)
		assertNoFinding(t, findings, FindingUnfirableRule)
		assertNoFinding(t, findings, FindingUnsatisfiableCondition)
	})

	t.Run("subset_of intersection outside domain is SAT on emptyable list field", func(t *testing.T) {
		cond := config.Condition{
			Attr:  map[string]config.AttrCondition{"tags": {SubsetOf: []string{"a", "ghost"}}},
			AnyOf: []config.Condition{{Attr: map[string]config.AttrCondition{"tags": {SubsetOf: []string{"b", "ghost"}}}}},
		}
		cfg := testConfig(testRule("emptyable_subset_intersection", model.SeverityWarn, cond))
		cfg.Fields = map[string]config.FieldSpec{"tags": {Type: config.FieldTypeList, OneOf: []string{"a", "b"}}}

		if !runMatch(cfg, map[string]any{"status": "accepted", "tags": []any{}}, cond) {
			t.Fatal("runtime MatchCondition = false on empty list [], want true")
		}
		findings := testLint(cfg)
		assertNoFinding(t, findings, FindingUnfirableRule)
		assertNoFinding(t, findings, FindingUnsatisfiableCondition)
	})

	t.Run("case-folded matching eq+eq, scalar contains+contains, and contains in subset_of are SAT", func(t *testing.T) {
		eqFold := config.Condition{
			Attr:  map[string]config.AttrCondition{config.DefaultStatusField: testEq("Accepted")},
			AnyOf: []config.Condition{{Attr: map[string]config.AttrCondition{config.DefaultStatusField: testEq("accepted")}}},
		}
		containsFold := config.Condition{
			Attr:  map[string]config.AttrCondition{config.DefaultStatusField: testContains("Accepted")},
			AnyOf: []config.Condition{{Attr: map[string]config.AttrCondition{config.DefaultStatusField: testContains("accepted")}}},
		}
		containsInSubset := config.Condition{
			Attr:  map[string]config.AttrCondition{"tags": testContains("Alpha")},
			AnyOf: []config.Condition{{Attr: map[string]config.AttrCondition{"tags": {SubsetOf: []string{"alpha", "beta"}}}}},
		}
		cfg := testConfig(
			testRule("eq_eq_fold", model.SeverityWarn, eqFold),
			testRule("contains_contains_fold", model.SeverityWarn, containsFold),
			testRule("contains_in_subset_fold", model.SeverityWarn, containsInSubset),
		)
		attrs := map[string]any{"status": "accepted", "tags": []any{"alpha"}}
		for name, cond := range map[string]config.Condition{"eq_eq_fold": eqFold, "contains_contains_fold": containsFold, "contains_in_subset_fold": containsInSubset} {
			if !runMatch(cfg, attrs, cond) {
				t.Fatalf("%s: runtime MatchCondition = false, want true", name)
			}
		}
		findings := testLint(cfg)
		assertNoFinding(t, findings, FindingUnfirableRule)
		assertNoFinding(t, findings, FindingUnsatisfiableCondition)
	})

	t.Run("projection inlined in target condition catches contradiction with leaf_of", func(t *testing.T) {
		cfg := testConfig()
		cfg.Projections = []config.ProjectionSpec{{
			Name: "has_successor",
			When: config.Condition{Inbound: config.EdgeCondition{Edge: "supersedes"}},
		}}
		cfg.Edges[1].Target = &config.TargetCondition{
			Condition: testAttr("has_successor", testEq("true")),
			LeafOf:    "supersedes",
		}

		findings := testLint(cfg)
		assertFinding(t, findings, FindingUnsatisfiableCondition, "depends-on", model.SeverityError, "target: every alternative contradicts itself")
	})
}

func TestTruncatedExpansionNeverReportsDeadUnit(t *testing.T) {
	// 64 contradictory alternatives followed by 1 satisfiable alternative:
	// expansion truncates at maxConjuncts = 64, so the rule can still fire.
	alts := make([]config.Condition, 0, maxConjuncts+1)
	for i := range maxConjuncts {
		alts = append(alts, config.Condition{
			Attr: map[string]config.AttrCondition{
				config.DefaultStatusField: testEq(config.StatusAccepted),
				"tag":                     testEq(string(rune('a'+(i%26))) + string(rune('0'+(i/26)))),
			},
			Not: &config.Condition{
				Attr: map[string]config.AttrCondition{config.DefaultStatusField: testEq(config.StatusAccepted)},
			},
		})
	}
	alts = append(alts, testAttr(config.DefaultStatusField, testEq(config.StatusAccepted)))

	t.Run("truncated rule never reports unfirable_rule", func(t *testing.T) {
		cfg := testConfig(testRule("truncated_rule", model.SeverityError, config.Condition{AnyOf: alts}))

		findings := testLint(cfg)

		assertFinding(t, findings, FindingConditionTooWide, "truncated_rule", model.SeverityWarn, "expands past 64 alternatives")
		assertNoFinding(t, findings, FindingUnfirableRule)
	})

	t.Run("truncated projection never reports unsatisfiable_projection", func(t *testing.T) {
		projAlts := make([]config.ProjectionAlt, 0, len(alts))
		for _, alt := range alts {
			projAlts = append(projAlts, config.ProjectionAlt{When: alt})
		}
		cfg := testConfig()
		cfg.Projections = []config.ProjectionSpec{{Name: "truncated_proj", AnyOf: projAlts}}

		findings := testLint(cfg)

		assertFinding(t, findings, FindingConditionTooWide, "truncated_proj", model.SeverityWarn, "expands past 64 alternatives")
		assertNoFinding(t, findings, FindingUnsatisfiableProjection)
	})

	t.Run("truncated rule via inlined projection without explicit any_of reports neither unfirable_rule nor unsatisfiable_condition", func(t *testing.T) {
		projAlts := make([]config.ProjectionAlt, 0, len(alts))
		for _, alt := range alts {
			projAlts = append(projAlts, config.ProjectionAlt{When: alt})
		}
		cfg := testConfig(testRule("via_wide_proj", model.SeverityError, testAttr("wide_proj", testEq("true"))))
		cfg.Projections = []config.ProjectionSpec{{Name: "wide_proj", AnyOf: projAlts}}

		findings := testLint(cfg)

		assertFinding(t, findings, FindingConditionTooWide, "via_wide_proj", model.SeverityWarn, "expands past 64 alternatives")
		if f, ok := findingFor(findings, FindingUnfirableRule, "via_wide_proj"); ok {
			t.Errorf("via_wide_proj: unexpected unfirable_rule on truncated expansion: %+v", f)
		}
		if f, ok := findingFor(findings, FindingUnsatisfiableCondition, "via_wide_proj"); ok {
			t.Errorf("via_wide_proj: unexpected unsatisfiable_condition on truncated single-branch expansion: %+v", f)
		}
	})

	t.Run("truncated target condition never reports dead target", func(t *testing.T) {
		cfg := testConfig()
		cfg.Edges[0].Target = &config.TargetCondition{Condition: config.Condition{AnyOf: alts}}

		findings := testLint(cfg)

		assertFinding(t, findings, FindingConditionTooWide, "supersedes", model.SeverityWarn, "expands past 64 alternatives")
		for _, f := range findings {
			if f.Rule == FindingUnsatisfiableCondition && f.ID == "supersedes" && f.Detail != "" {
				if f.Detail == "target: every alternative contradicts itself" || f.Fix == "drop the target condition, or the clause that contradicts the rest" {
					t.Errorf("supersedes: unexpected dead-unit target finding on truncated expansion: %+v", f)
				}
			}
		}
	})

	t.Run("depth-truncated projection chain never reports unfirable_rule", func(t *testing.T) {
		cfg := testConfig()
		cfg.Projections = []config.ProjectionSpec{
			{Name: "p0", When: config.Condition{Inbound: config.EdgeCondition{Edge: "supersedes"}}},
		}
		for i := 1; i <= maxDepth+2; i++ {
			cfg.Projections = append(cfg.Projections, config.ProjectionSpec{
				Name: "p" + string(rune('a'+i)),
				When: testAttr(cfg.Projections[i-1].Name, testEq("true")),
			})
		}
		top := cfg.Projections[len(cfg.Projections)-1].Name
		cfg.Rules = []config.Rule{testRule("deep_rule", model.SeverityError, config.Condition{
			NotInbound: "supersedes",
			Attr:       map[string]config.AttrCondition{top: testEq("true")},
		})}

		findings := testLint(cfg)

		assertFinding(t, findings, FindingConditionTooWide, "deep_rule", model.SeverityWarn, "expands past 64 alternatives")
		assertNoFinding(t, findings, FindingUnfirableRule)
	})
}

func TestSectionFindingsAndStatusReaders(t *testing.T) {
	t.Run("single-kind unknown sections.when.status reports unsatisfiable_condition", func(t *testing.T) {
		cfg := testConfig(testRule("reads_status", model.SeverityWarn,
			testAttr(config.DefaultStatusField, testEq(config.StatusAccepted))))
		cfg.Sections = &config.SectionsSpec{
			Required: []string{"Context"},
			When:     &config.SectionsWhen{Status: []string{"accepted", "bogus"}},
		}

		findings := testLint(cfg)

		assertFinding(t, findings, FindingUnsatisfiableCondition, SectionSections, model.SeverityError,
			`sections when.status "bogus" is outside`)
	})

	t.Run("single-kind sections.when.status counts as a status reader", func(t *testing.T) {
		cfg := testConfig(testRule("degree_only", model.SeverityWarn, config.Condition{NotInbound: "supersedes"}))
		cfg.Sections = &config.SectionsSpec{
			Required: []string{"Context"},
			When:     &config.SectionsWhen{Status: []string{"Accepted"}},
		}

		findings := testLint(cfg)

		assertNoFinding(t, findings, FindingUnsatisfiableCondition)
		assertNoFinding(t, findings, FindingUnusedStatus)
	})

	t.Run("multi-kind per-kind and inherited sections.when.status", func(t *testing.T) {
		cfg := config.Config{
			Preset:      config.PresetSpec,
			StatusField: config.DefaultStatusField,
			Kinds: map[string]config.KindSpec{
				"clause": {
					Dir:          "spec/clauses",
					StatusValues: []string{"proposed", "accepted"},
					Sections: &config.SectionsSpec{
						Required: []string{"Decision"},
						When:     &config.SectionsWhen{Status: []string{"draft"}},
					},
				},
				"pm": {
					Dir:          "spec/pm",
					StatusValues: []string{"draft", "published"},
				},
			},
			Sections: &config.SectionsSpec{
				Required: []string{"Summary"},
				When:     &config.SectionsWhen{Status: []string{"published", "ghost"}},
			},
		}

		findings := testLint(cfg)

		assertFinding(t, findings, FindingUnsatisfiableCondition, "clause", model.SeverityError,
			`kind "clause" sections when.status "draft" is outside proposed, accepted`)
		assertFinding(t, findings, FindingUnsatisfiableCondition, SectionSections, model.SeverityError,
			`sections when.status "ghost" is outside draft, published`)
		assertNoFinding(t, findings, FindingUnusedStatus)
	})

	t.Run("open status domain never reports unsatisfiable_condition for sections.when.status", func(t *testing.T) {
		single := testConfig()
		single.StatusValues = nil
		single.Sections = &config.SectionsSpec{
			Required: []string{"Context"},
			When:     &config.SectionsWhen{Status: []string{"anything"}},
		}
		assertNoFinding(t, testLint(single), FindingUnsatisfiableCondition)

		multi := config.Config{
			Preset:      config.PresetSpec,
			StatusField: config.DefaultStatusField,
			Kinds: map[string]config.KindSpec{
				"clause": {Dir: "spec/clauses", StatusValues: []string{"accepted"}},
				"topic":  {Dir: "spec/topics"},
			},
			Sections: &config.SectionsSpec{
				Required: []string{"Context"},
				When:     &config.SectionsWhen{Status: []string{"custom"}},
			},
		}
		assertNoFinding(t, testLint(multi), FindingUnsatisfiableCondition)
	})

	t.Run("multi-kind kind overriding sections without when.status keeps unused_status and skips shadowed top-level sections", func(t *testing.T) {
		cfg := config.Config{
			Preset:      config.PresetSpec,
			StatusField: config.DefaultStatusField,
			Kinds: map[string]config.KindSpec{
				"clause": {
					Dir:          "spec/clauses",
					StatusValues: []string{"proposed", "accepted"},
					Sections:     &config.SectionsSpec{Required: []string{"Decision"}},
				},
				"pm": {
					Dir:          "spec/pm",
					StatusValues: []string{"draft", "published"},
					Sections: &config.SectionsSpec{
						Required: []string{"Summary"},
						When:     &config.SectionsWhen{Status: []string{"published"}},
					},
				},
			},
			Sections: &config.SectionsSpec{
				Required: []string{"Body"},
				When:     &config.SectionsWhen{Status: []string{"shadowed_only"}},
			},
		}

		findings := testLint(cfg)

		assertNoFinding(t, findings, FindingUnsatisfiableCondition)
		assertFinding(t, findings, FindingUnusedStatus, "clause", model.SeverityWarn, `the status_values of kind "clause"`)
		if f, ok := findingFor(findings, FindingUnusedStatus, "pm"); ok {
			t.Errorf("pm: unexpected unused_status when pm sections.when.status reads status: %+v", f)
		}
	})

	t.Run("sections finding reports at the sections or kind location in docdag.yaml", func(t *testing.T) {
		path := testConfigFile(t, `preset: adr
status_values:
  - accepted
sections:
  required: ["Context"]
  when:
    status: [bogus]
`)
		cfg := testConfig()
		cfg.StatusValues = []string{"accepted"}
		cfg.Sections = &config.SectionsSpec{
			Required: []string{"Context"},
			When:     &config.SectionsWhen{Status: []string{"bogus"}},
		}

		findings := Inherent(cfg, NewLocator(path, cfg.Preset))

		f := assertFinding(t, findings, FindingUnsatisfiableCondition, SectionSections, model.SeverityError, `sections when.status "bogus"`)
		if f.Location.Path != path || f.Location.Line != 4 {
			t.Errorf("location = %+v, want %s:4", f.Location, path)
		}
	})
}

func TestPathConstraintKindIntersection(t *testing.T) {
	base := func(constraints ...config.PathConstraint) config.Config {
		return config.Config{
			Preset:      config.PresetSpec,
			StatusField: config.DefaultStatusField,
			Kinds: map[string]config.KindSpec{
				"clause":    {Dir: "spec/clauses"},
				"conform":   {Dir: "spec/conform"},
				"deviation": {Dir: "spec/deviations"},
				"premise":   {Dir: "spec/premises"},
			},
			Edges: []config.EdgeSpec{
				{Name: "enforces", Key: "enforces", Direction: config.DirectionForward, From: []string{"conform"}, To: []string{"clause"}},
				{Name: "deviates-from", Key: "deviates-from", Direction: config.DirectionForward, From: []string{"deviation"}, To: []string{"clause"}},
				{Name: "premise", Key: "premise", Direction: config.DirectionForward, From: []string{"clause"}, To: []string{"premise"}},
				{Name: "notes", Key: "notes", Direction: config.DirectionForward},
			},
			PathConstraints: constraints,
		}
	}

	t.Run("disjoint forward-forward path reports unsatisfiable_condition", func(t *testing.T) {
		cfg := base(config.PathConstraint{
			Name:   "broken_forward",
			Path:   []string{"enforces", "deviates-from"},
			Equals: config.PathEqualsNone,
		})

		findings := testLint(cfg)

		assertFinding(t, findings, FindingUnsatisfiableCondition, "broken_forward", model.SeverityError,
			"enforces ends at clause, which does not intersect deviates-from entry kinds deviation")
	})

	t.Run("disjoint backward-forward path reports unsatisfiable_condition", func(t *testing.T) {
		cfg := base(config.PathConstraint{
			Name:   "broken_backward",
			Path:   []string{"^enforces", "premise"},
			Equals: config.PathEqualsNone,
		})

		findings := testLint(cfg)

		assertFinding(t, findings, FindingUnsatisfiableCondition, "broken_backward", model.SeverityError,
			"^enforces ends at conform, which does not intersect premise entry kinds clause")
	})

	t.Run("disjoint subset_of two-step path reports unsatisfiable_condition", func(t *testing.T) {
		cfg := base(config.PathConstraint{
			Name:     "broken_subset",
			Path:     []string{"enforces"},
			SubsetOf: []string{"^enforces", "^deviates-from"},
		})

		findings := testLint(cfg)

		assertFinding(t, findings, FindingUnsatisfiableCondition, "broken_subset", model.SeverityError,
			"subset_of ^enforces -> ^deviates-from")
	})

	t.Run("connecting and unconstrained paths are accepted", func(t *testing.T) {
		cfg := base(
			config.PathConstraint{Name: "valid_fwd", Path: []string{"enforces", "premise"}, Equals: config.PathEqualsNone},
			config.PathConstraint{Name: "valid_rev", Path: []string{"enforces", "^deviates-from"}, Equals: config.PathEqualsNone},
			config.PathConstraint{Name: "open_end", Path: []string{"enforces", "notes"}, Equals: config.PathEqualsNone},
		)

		assertNoFinding(t, testLint(cfg), FindingUnsatisfiableCondition)
	})

	t.Run("disjoint forward-backward path reports unsatisfiable_condition", func(t *testing.T) {
		cfg := base(config.PathConstraint{
			Name:   "broken_fwd_rev",
			Path:   []string{"enforces", "^premise"},
			Equals: config.PathEqualsNone,
		})

		findings := testLint(cfg)

		assertFinding(t, findings, FindingUnsatisfiableCondition, "broken_fwd_rev", model.SeverityError,
			"enforces ends at clause, which does not intersect ^premise entry kinds premise")
	})

	t.Run("single-kind two-step path reports no unsatisfiable_condition", func(t *testing.T) {
		cfg := testConfig()
		cfg.PathConstraints = []config.PathConstraint{{
			Name:   "single_kind_path",
			Path:   []string{"depends-on", "supersedes"},
			Equals: config.PathEqualsNone,
		}}

		assertNoFinding(t, testLint(cfg), FindingUnsatisfiableCondition)
	})

	t.Run("path constraint finding locates at the constraint in docdag.yaml", func(t *testing.T) {
		path := testConfigFile(t, `preset: spec
kinds:
  clause:
    dir: spec/clauses
  conform:
    dir: spec/conform
  deviation:
    dir: spec/deviations
path_constraints:
  - name: broken_forward
    path: [enforces, deviates-from]
    equals: none
`)
		cfg := base(config.PathConstraint{
			Name:   "broken_forward",
			Path:   []string{"enforces", "deviates-from"},
			Equals: config.PathEqualsNone,
		})

		findings := Inherent(cfg, NewLocator(path, cfg.Preset))

		f := assertFinding(t, findings, FindingUnsatisfiableCondition, "broken_forward", model.SeverityError,
			"enforces ends at clause, which does not intersect deviates-from entry kinds deviation")
		if f.Location.Path != path || f.Location.Line != 10 {
			t.Errorf("location = %+v, want %s:10", f.Location, path)
		}
	})
}

func TestFieldCaseMismatch(t *testing.T) {
	t.Run("reports case-only matches across all attr operands on FieldSpec.OneOf", func(t *testing.T) {
		notContains := func(v string) config.AttrCondition { return config.AttrCondition{NotContains: &v} }
		cfg := testConfig(
			testRule("eq_case", model.SeverityWarn, testAttr("level", testEq("must"))),
			testRule("not_case", model.SeverityWarn, testAttr("level", testNot("should"))),
			testRule("contains_case", model.SeverityWarn, testAttr("tags", testContains("beta"))),
			testRule("not_contains_case", model.SeverityWarn, testAttr("tags", notContains("alpha"))),
			testRule("subset_case", model.SeverityWarn, testAttr("tags", config.AttrCondition{SubsetOf: []string{"Alpha", "beta"}})),
			testRule("exact_case", model.SeverityWarn, testAttr("level", testEq("MUST"))),
			testRule("outside_value", model.SeverityError, testAttr("level", testEq("MIGHT"))),
			testRule("status_case", model.SeverityWarn, testAttr(config.DefaultStatusField, testEq("Accepted"))),
		)
		cfg.Fields = map[string]config.FieldSpec{
			"level": {OneOf: []string{"MUST", "SHOULD"}},
			"tags":  {Type: config.FieldTypeList, OneOf: []string{"Alpha", "Beta"}},
		}

		findings := testLint(cfg)

		assertFinding(t, findings, FindingFieldCaseMismatch, "eq_case", model.SeverityWarn, `attr level: "must" matches one_of entry "MUST"`)
		assertFinding(t, findings, FindingFieldCaseMismatch, "not_case", model.SeverityWarn, `attr level: "should" matches one_of entry "SHOULD"`)
		assertFinding(t, findings, FindingFieldCaseMismatch, "contains_case", model.SeverityWarn, `attr tags: "beta" matches one_of entry "Beta"`)
		assertFinding(t, findings, FindingFieldCaseMismatch, "not_contains_case", model.SeverityWarn, `attr tags: "alpha" matches one_of entry "Alpha"`)
		assertFinding(t, findings, FindingFieldCaseMismatch, "subset_case", model.SeverityWarn, `attr tags: "beta" matches one_of entry "Beta"`)

		for _, clean := range []string{"exact_case", "outside_value", "status_case"} {
			if f, ok := findingFor(findings, FindingFieldCaseMismatch, clean); ok {
				t.Errorf("%s: unexpected field_case_mismatch: %+v", clean, f)
			}
		}
	})

	t.Run("reports in multi-kind rules, via, targets, and once on projections", func(t *testing.T) {
		cfg := config.Config{
			Preset:      config.PresetSpec,
			StatusField: config.DefaultStatusField,
			Kinds: map[string]config.KindSpec{
				"clause": {
					Dir:    "spec/clauses",
					Fields: map[string]config.FieldSpec{"modality": {OneOf: []string{"MUST", "SHOULD"}}},
				},
				"conform": {Dir: "spec/conform"},
			},
			Edges: []config.EdgeSpec{{
				Name: "enforces", Key: "enforces", Direction: config.DirectionForward,
				From: []string{"conform"}, To: []string{"clause"},
				Target: &config.TargetCondition{
					Condition: testAttr("modality", testEq("should")),
				},
			}},
			Projections: []config.ProjectionSpec{{
				Name: "is_must",
				When: testAttr("modality", testEq("must")),
			}},
			Rules: []config.Rule{
				testRule("uses_proj", model.SeverityWarn, testAttr("is_must", testEq("true"))),
				testRule("via_case", model.SeverityWarn, config.Condition{
					Via: &config.ViaCondition{
						Edge: "enforces",
						Attr: map[string]config.AttrCondition{"modality": testNot("must")},
					},
				}),
			},
		}

		findings := testLint(cfg)

		assertFinding(t, findings, FindingFieldCaseMismatch, "is_must", model.SeverityWarn, `"must" matches one_of entry "MUST"`)
		assertFinding(t, findings, FindingFieldCaseMismatch, "enforces", model.SeverityWarn, `target: attr modality: "should" matches one_of entry "SHOULD"`)
		assertFinding(t, findings, FindingFieldCaseMismatch, "via_case", model.SeverityWarn, `via enforces attr modality: "must" matches one_of entry "MUST"`)
		if f, ok := findingFor(findings, FindingFieldCaseMismatch, "uses_proj"); ok {
			t.Errorf("uses_proj: unexpected duplicate field_case_mismatch from inlined projection: %+v", f)
		}
	})

	t.Run("multi-kind with distinct exact casings respects kind narrowing", func(t *testing.T) {
		cfg := config.Config{
			Preset:      config.PresetSpec,
			StatusField: config.DefaultStatusField,
			Kinds: map[string]config.KindSpec{
				"a": {Dir: "spec/a", Fields: map[string]config.FieldSpec{"tag": {OneOf: []string{"Alpha"}}}},
				"b": {Dir: "spec/b", Fields: map[string]config.FieldSpec{"tag": {OneOf: []string{"alpha"}}}},
			},
			Rules: []config.Rule{
				testRule("unnarrowed", model.SeverityWarn, testAttr("tag", testEq("alpha"))),
				testRule("narrowed_a", model.SeverityWarn, config.Condition{
					Attr: map[string]config.AttrCondition{
						config.KeyKind: testEq("a"),
						"tag":          testEq("alpha"),
					},
				}),
			},
		}

		findings := testLint(cfg)

		if f, ok := findingFor(findings, FindingFieldCaseMismatch, "unnarrowed"); ok {
			t.Errorf("unnarrowed: unexpected field_case_mismatch when kind b matches exact case: %+v", f)
		}
		assertFinding(t, findings, FindingFieldCaseMismatch, "narrowed_a", model.SeverityWarn, `attr tag: "alpha" matches one_of entry "Alpha"`)
	})

	t.Run("reports via_inbound and not-block mismatches, and skips shadowed projections and deprecated fields", func(t *testing.T) {
		cfg := config.Config{
			Preset:      config.PresetSpec,
			StatusField: config.DefaultStatusField,
			Kinds: map[string]config.KindSpec{
				"clause": {
					Dir: "spec/clauses",
					Fields: map[string]config.FieldSpec{
						"modality": {OneOf: []string{"MUST", "SHOULD"}},
						"legacy":   {Deprecated: true},
					},
				},
				"conform": {
					Dir:    "spec/conform",
					Fields: map[string]config.FieldSpec{"runner": {OneOf: []string{"CI", "LOCAL"}}},
				},
			},
			Edges: []config.EdgeSpec{{
				Name: "enforces", Key: "enforces", Direction: config.DirectionForward,
				From: []string{"conform"}, To: []string{"clause"},
			}},
			Projections: []config.ProjectionSpec{{
				Name: "modality",
				When: config.Condition{Inbound: config.EdgeCondition{Edge: "enforces"}},
			}},
			Rules: []config.Rule{
				testRule("via_in_case", model.SeverityWarn, config.Condition{
					ViaInbound: &config.ViaCondition{
						Edge: "enforces",
						Attr: map[string]config.AttrCondition{"runner": testEq("ci")},
					},
				}),
				testRule("not_block_case", model.SeverityWarn, config.Condition{
					Attr: map[string]config.AttrCondition{config.KeyKind: testEq("conform")},
					Not:  &config.Condition{Attr: map[string]config.AttrCondition{"runner": testEq("local")}},
				}),
				testRule("shadowed_proj", model.SeverityWarn, testAttr("modality", testEq("true"))),
				testRule("deprecated_key", model.SeverityWarn, testAttr("legacy", testEq("old"))),
			},
		}

		findings := testLint(cfg)

		assertFinding(t, findings, FindingFieldCaseMismatch, "via_in_case", model.SeverityWarn, `via_inbound enforces attr runner: "ci" matches one_of entry "CI"`)
		assertFinding(t, findings, FindingFieldCaseMismatch, "not_block_case", model.SeverityWarn, `attr runner: "local" matches one_of entry "LOCAL"`)
		for _, clean := range []string{"shadowed_proj", "deprecated_key"} {
			if f, ok := findingFor(findings, FindingFieldCaseMismatch, clean); ok {
				t.Errorf("%s: unexpected field_case_mismatch: %+v", clean, f)
			}
		}
	})
}
