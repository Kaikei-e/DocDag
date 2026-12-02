package render

import (
	"fmt"
	"io"
	"strings"

	"github.com/Kaikei-e/DocDag/internal/graph"
	"github.com/Kaikei-e/DocDag/model"
)

// Fields a listing can be printed with.
const (
	FieldID     = "id"
	FieldTitle  = "title"
	FieldStatus = "status"
	FieldPath   = "path"
)

// FieldNames lists every field a listing answers in, in the order a record
// carries them.
var FieldNames = []string{FieldID, FieldTitle, FieldStatus, FieldPath}

// RecordsSchemaVersion is the version of the JSON envelope `docdag query` and
// `docdag resolve` write when --envelope is requested.
const RecordsSchemaVersion = 1

// Record is one document in a listing. Reference marks a hit reached through
// the reference layer rather than a typed edge. Projections carries the
// configured derived columns ("true"/"false") and Fields carries the declared
// frontmatter columns (string for a scalar, []string for a list, or nil when
// unwritten or a mapping). Pending carries non-binding successors blocking full
// resolution in `docdag resolve`. In text listings Projections and Fields hold
// the requested columns; in JSON listings both carry every configured
// projection and declared field, and each is omitted when the configuration
// declares none.
type Record struct {
	ID          model.ID                 `json:"id"`
	Title       string                   `json:"title"`
	Status      string                   `json:"status"`
	Path        string                   `json:"path"`
	Reference   bool                     `json:"reference,omitempty"`
	Projections map[string]string        `json:"projections,omitempty"`
	Fields      map[string]any           `json:"fields,omitempty"`
	Pending     []graph.PendingSuccessor `json:"pending,omitempty"`
}

// RecordsEnvelope wraps a record listing in a versioned JSON object when
// `docdag query --envelope` or `docdag resolve --envelope` is requested.
type RecordsEnvelope struct {
	SchemaVersion int      `json:"schema_version"`
	PresetVersion int      `json:"preset_version,omitempty"`
	AsOf          string   `json:"as_of,omitempty"`
	At            string   `json:"at,omitempty"`
	Results       []Record `json:"results"`
}

// noField is what a column stands in with where the document writes nothing: a
// row has to keep its shape, and an empty cell in a tab-separated line is a
// column a reader has to count to find.
const noField = "-"

func (r Record) field(name string) string {
	switch name {
	case FieldTitle:
		return r.Title
	case FieldStatus:
		return r.Status
	case FieldPath:
		return r.Path
	case FieldID:
		return r.ID.String()
	}
	if value, ok := r.Projections[name]; ok {
		return value
	}
	if value, ok := r.Fields[name]; ok {
		return formatField(value)
	}
	return r.ID.String()
}

func formatField(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case []string:
		if len(v) == 0 {
			return noField
		}
		return strings.Join(v, ",")
	default:
		return noField
	}
}

// Records describes documents by identifier.
func Records(g *model.Graph, ids []model.ID) []Record {
	out := make([]Record, 0, len(ids))
	for _, id := range ids {
		out = append(out, newRecord(g, id))
	}
	return out
}

// QueryRecords describes query results, marking the reference-layer hits.
func QueryRecords(g *model.Graph, results []graph.QueryResult) []Record {
	out := make([]Record, 0, len(results))
	for _, r := range results {
		record := newRecord(g, r.ID)
		record.Reference = r.Layer == graph.LayerReference
		out = append(out, record)
	}
	return out
}

func newRecord(g *model.Graph, id model.ID) Record {
	n, ok := g.Node(id)
	if !ok {
		return Record{ID: id}
	}
	return Record{ID: n.ID, Title: n.Title, Status: n.Status, Path: n.Path}
}

// WithProjections fills the named projection columns into a listing, in place,
// and returns it. A projection is derived rather than written down, so a record
// carries it as the text an attribute clause reads it as.
func WithProjections(records []Record, names []string, projections graph.Projections) []Record {
	if len(names) == 0 {
		return records
	}
	for i := range records {
		values := make(map[string]string, len(names))
		for _, name := range names {
			values[name] = graph.ProjectionValue(projections.Holds(name, records[i].ID))
		}
		records[i].Projections = values
	}
	return records
}

// WithFields fills the named frontmatter columns into a listing, in place, and
// returns it. A scalar is stored as a string, a list as its scalar items
// ([]string, rendered comma-joined without spaces in text or "-" when empty),
// and a key that is not written or is written as a mapping as nil (rendered as
// "-" in text and null in JSON).
func WithFields(records []Record, names []string, g *model.Graph) []Record {
	if len(names) == 0 {
		return records
	}
	for i := range records {
		values := make(map[string]any, len(names))
		for _, name := range names {
			values[name] = nil
			if n, ok := g.Node(records[i].ID); ok {
				if value, written := n.AttrValue(name); written {
					values[name] = value
				}
			}
		}
		records[i].Fields = values
	}
	return records
}

// WithPending attaches non-binding successor notices to the resolved records
// they block, matching each pending successor to its predecessor record or
// falling back to every record when none matches by ID.
func WithPending(records []Record, pending []graph.PendingSuccessor) []Record {
	if len(records) == 0 || len(pending) == 0 {
		return records
	}
	if len(records) == 1 {
		records[0].Pending = append(records[0].Pending, pending...)
		return records
	}
	for _, p := range pending {
		matched := false
		for i := range records {
			if p.Predecessor == records[i].ID {
				records[i].Pending = append(records[i].Pending, p)
				matched = true
			}
		}
		if !matched {
			for i := range records {
				records[i].Pending = append(records[i].Pending, p)
			}
		}
	}
	return records
}

// RecordsText writes one record per line, the named fields separated by tabs.
// With no fields it writes identifiers alone.
func RecordsText(w io.Writer, records []Record, fields []string) error {
	if len(fields) == 0 {
		fields = []string{FieldID}
	}
	out := &errWriter{w: w}
	values := make([]string, 0, len(fields))
	for _, r := range records {
		values = values[:0]
		for _, name := range fields {
			values = append(values, r.field(name))
		}
		line := strings.Join(values, "\t")
		if r.Reference {
			line += " (reference)"
		}
		out.printf("%s\n", line)
	}
	if out.err != nil {
		return fmt.Errorf("write records: %w", out.err)
	}
	return nil
}

// RecordsJSON writes records as a JSON array of objects.
func RecordsJSON(w io.Writer, records []Record) error {
	if records == nil {
		records = []Record{}
	}
	if err := writeJSON(w, records); err != nil {
		return fmt.Errorf("write records: %w", err)
	}
	return nil
}

// RecordsEnvelopeJSON writes records wrapped in a versioned RecordsEnvelope.
func RecordsEnvelopeJSON(w io.Writer, records []Record, header Header) error {
	if records == nil {
		records = []Record{}
	}
	env := RecordsEnvelope{
		SchemaVersion: RecordsSchemaVersion,
		PresetVersion: header.PresetVersion,
		AsOf:          header.AsOf,
		At:            header.At,
		Results:       records,
	}
	if err := writeJSON(w, env); err != nil {
		return fmt.Errorf("write records: %w", err)
	}
	return nil
}
