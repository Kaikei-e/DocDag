package render

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/Kaikei-e/DocDag/config"
	"github.com/Kaikei-e/DocDag/internal/graph"
	"github.com/Kaikei-e/DocDag/model"
)

func testRecords() []Record {
	return []Record{
		{ID: "0001", Title: "Cache thumbnails", Status: "accepted", Path: "docs/adr/0001-cache.md"},
		{ID: "0002", Title: "Store on disk", Status: "superseded", Path: "docs/adr/0002-disk.md", Reference: true},
	}
}

func TestRecordsTextDefaultsToTheIdentifierAlone(t *testing.T) {
	var buf bytes.Buffer
	if err := RecordsText(&buf, testRecords(), nil); err != nil {
		t.Fatalf("RecordsText: %v", err)
	}

	want := "0001\n0002 (reference)\n"
	if buf.String() != want {
		t.Errorf("records = %q, want %q", buf.String(), want)
	}
}

func TestRecordsTextSeparatesTheChosenFieldsWithTabs(t *testing.T) {
	var buf bytes.Buffer
	if err := RecordsText(&buf, testRecords(), []string{FieldPath, FieldID, FieldStatus}); err != nil {
		t.Fatalf("RecordsText: %v", err)
	}

	want := "docs/adr/0001-cache.md\t0001\taccepted\ndocs/adr/0002-disk.md\t0002\tsuperseded (reference)\n"
	if buf.String() != want {
		t.Errorf("records = %q, want %q", buf.String(), want)
	}
}

func TestRecordsJSONOmitsTheReferenceMarkerOnTypedHits(t *testing.T) {
	var buf bytes.Buffer
	if err := RecordsJSON(&buf, testRecords()[:1]); err != nil {
		t.Fatalf("RecordsJSON: %v", err)
	}

	got := buf.String()
	for _, want := range []string{`"id": "0001"`, `"title": "Cache thumbnails"`, `"status": "accepted"`, `"path": "docs/adr/0001-cache.md"`} {
		if !strings.Contains(got, want) {
			t.Errorf("record = %s, want it to contain %s", got, want)
		}
	}
	if strings.Contains(got, "reference") {
		t.Errorf("record = %s, want no reference marker on a typed hit", got)
	}
}

func TestRecordsJSONWritesAnEmptyArray(t *testing.T) {
	var buf bytes.Buffer
	if err := RecordsJSON(&buf, nil); err != nil {
		t.Fatalf("RecordsJSON: %v", err)
	}

	if strings.TrimSpace(buf.String()) != "[]" {
		t.Errorf("records = %q, want an empty array", buf.String())
	}
}

func TestRecordsDescribeTheDocuments(t *testing.T) {
	g := testOKBasicGraph()

	got := Records(g, []model.ID{"0001"})

	if len(got) != 1 {
		t.Fatalf("records = %+v, want one", got)
	}
	if got[0].Title == "" || got[0].Path == "" || got[0].Status == "" {
		t.Errorf("record = %+v, want the document described", got[0])
	}
}

func TestQueryRecordsMarkTheReferenceLayer(t *testing.T) {
	g := testOKBasicGraph()

	got := QueryRecords(g, []graph.QueryResult{
		{ID: "0001", Layer: graph.LayerTyped},
		{ID: "0002", Layer: graph.LayerReference},
	})

	if len(got) != 2 {
		t.Fatalf("records = %+v, want two", got)
	}
	if got[0].Reference {
		t.Errorf("record = %+v, want a typed hit unmarked", got[0])
	}
	if !got[1].Reference {
		t.Errorf("record = %+v, want a reference-layer hit marked", got[1])
	}
}

func TestRecordRenderersPropagateWriterErrors(t *testing.T) {
	if err := RecordsText(failingWriter{}, testRecords(), nil); err == nil {
		t.Error("RecordsText err = nil, want the write failure surfaced")
	}
	if err := RecordsJSON(failingWriter{}, testRecords()); err == nil {
		t.Error("RecordsJSON err = nil, want the write failure surfaced")
	}
}

func TestWithProjectionsAddsTheDerivedColumns(t *testing.T) {
	g := testOKBasicGraph()
	cfg := config.ADRPreset()
	records := Records(g, []model.ID{"0002", "0003"})

	got := WithProjections(records, []string{config.ProjectionAcceptedUnsuperseded}, graph.EvalProjections(g, cfg, testAsOf))

	var buf bytes.Buffer
	if err := RecordsText(&buf, got, []string{FieldID, config.ProjectionAcceptedUnsuperseded}); err != nil {
		t.Fatalf("RecordsText: %v", err)
	}
	want := "0002\tfalse\n0003\ttrue\n"
	if buf.String() != want {
		t.Fatalf("records = %q, want %q", buf.String(), want)
	}
}

func TestWithProjectionsLeavesAListingThatAskedForNoneAlone(t *testing.T) {
	g := testOKBasicGraph()
	records := Records(g, []model.ID{"0002"})

	got := WithProjections(records, nil, graph.EvalProjections(g, config.ADRPreset(), testAsOf))

	if got[0].Projections != nil {
		t.Fatalf("projections = %v, want none", got[0].Projections)
	}
}

func TestWithFieldsReadsTheDeclaredKeys(t *testing.T) {
	g := &model.Graph{Nodes: map[model.ID]*model.Node{
		"0001": {ID: "0001", Attrs: map[string]any{"modality": "MUST"}},
		"0002": {ID: "0002", Attrs: map[string]any{"modality": []any{"MUST", "MAY"}}},
		"0004": {ID: "0004", Attrs: map[string]any{"modality": map[string]any{"k": "v"}}},
		"0005": {ID: "0005", Attrs: map[string]any{"modality": []any{}}},
	}}
	records := WithFields([]Record{{ID: "0001"}, {ID: "0002"}, {ID: "0003"}, {ID: "0004"}, {ID: "0005"}}, []string{"modality"}, g)

	t.Run("text", func(t *testing.T) {
		var buf bytes.Buffer
		if err := RecordsText(&buf, records, []string{FieldID, "modality"}); err != nil {
			t.Fatalf("RecordsText: %v", err)
		}

		want := "0001\tMUST\n0002\tMUST,MAY\n0003\t-\n0004\t-\n0005\t-\n"
		if buf.String() != want {
			t.Errorf("records = %q, want %q", buf.String(), want)
		}
	})

	t.Run("json", func(t *testing.T) {
		var buf bytes.Buffer
		if err := RecordsJSON(&buf, records); err != nil {
			t.Fatalf("RecordsJSON: %v", err)
		}
		if strings.Contains(buf.String(), `"`+noField+`"`) {
			t.Errorf("json = %s, must not emit placeholder %q", buf.String(), noField)
		}
		var got []Record
		if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if len(got) != 5 {
			t.Fatalf("records = %+v, want 5", got)
		}
		if got[0].Fields["modality"] != "MUST" {
			t.Errorf("0001 modality = %#v, want MUST", got[0].Fields["modality"])
		}
		if !reflect.DeepEqual(got[1].Fields["modality"], []any{"MUST", "MAY"}) {
			t.Errorf("0002 modality = %#v, want [MUST MAY]", got[1].Fields["modality"])
		}
		if v, exists := got[2].Fields["modality"]; !exists || v != nil {
			t.Errorf("0003 modality = %#v (exists=%v), want explicit null", v, exists)
		}
		if v, exists := got[3].Fields["modality"]; !exists || v != nil {
			t.Errorf("0004 modality = %#v (exists=%v), want explicit null", v, exists)
		}
		if !reflect.DeepEqual(got[4].Fields["modality"], []any{}) {
			t.Errorf("0005 modality = %#v, want []", got[4].Fields["modality"])
		}
	})
}

func TestRecordsEnvelopeJSON(t *testing.T) {
	t.Run("wraps records with header metadata", func(t *testing.T) {
		var buf bytes.Buffer
		err := RecordsEnvelopeJSON(&buf, testRecords()[:1], Header{
			PresetVersion: 3,
			AsOf:          "2026-12-02",
			At:            "origin/main",
		})
		if err != nil {
			t.Fatalf("RecordsEnvelopeJSON: %v", err)
		}
		wantPrefix := "{\n  \"schema_version\": 1,\n  \"preset_version\": 3,\n  \"as_of\": \"2026-12-02\",\n  \"at\": \"origin/main\",\n  \"results\": ["
		if !strings.HasPrefix(strings.TrimSpace(buf.String()), wantPrefix) {
			t.Fatalf("envelope = %s, want prefix %q", buf.String(), wantPrefix)
		}
		var env RecordsEnvelope
		if err := json.Unmarshal(buf.Bytes(), &env); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if env.SchemaVersion != RecordsSchemaVersion || env.PresetVersion != 3 || env.AsOf != "2026-12-02" || env.At != "origin/main" {
			t.Errorf("envelope header = %+v", env)
		}
		if len(env.Results) != 1 || env.Results[0].ID != "0001" {
			t.Errorf("results = %+v, want [0001]", env.Results)
		}
	})

	t.Run("writes empty results array and omits empty optional header fields", func(t *testing.T) {
		var buf bytes.Buffer
		if err := RecordsEnvelopeJSON(&buf, nil, Header{}); err != nil {
			t.Fatalf("RecordsEnvelopeJSON: %v", err)
		}
		want := "{\n  \"schema_version\": 1,\n  \"results\": []\n}\n"
		if buf.String() != want {
			t.Errorf("envelope = %q, want %q", buf.String(), want)
		}
	})

	t.Run("propagates writer error", func(t *testing.T) {
		if err := RecordsEnvelopeJSON(failingWriter{}, testRecords(), Header{}); err == nil {
			t.Error("RecordsEnvelopeJSON err = nil, want write failure surfaced")
		}
	})
}

func TestWithPending(t *testing.T) {
	t.Run("attaches pending to single record", func(t *testing.T) {
		records := WithPending(
			[]Record{{ID: "0001"}},
			[]graph.PendingSuccessor{{ID: "0002", Predecessor: "0001", Status: "proposed"}},
		)
		if len(records[0].Pending) != 1 || records[0].Pending[0].ID != "0002" {
			t.Errorf("pending = %+v, want 0002", records[0].Pending)
		}
	})

	t.Run("matches pending to predecessor across multiple records and falls back when unmatched", func(t *testing.T) {
		records := WithPending(
			[]Record{{ID: "0001"}, {ID: "0002"}},
			[]graph.PendingSuccessor{
				{ID: "0003", Predecessor: "0002", Status: "proposed"},
				{ID: "0004", Predecessor: "0099", Status: "proposed"},
			},
		)
		if len(records[0].Pending) != 1 || records[0].Pending[0].ID != "0004" {
			t.Errorf("0001 pending = %+v, want [0004]", records[0].Pending)
		}
		if len(records[1].Pending) != 2 || records[1].Pending[0].ID != "0003" || records[1].Pending[1].ID != "0004" {
			t.Errorf("0002 pending = %+v, want [0003, 0004]", records[1].Pending)
		}
	})
}
