package render

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestPrimeHintJSONCarriesSchemaVersionAndPreservesOrder(t *testing.T) {
	t.Run("hint without command omits command", func(t *testing.T) {
		var buf bytes.Buffer
		err := PrimeHintJSON(&buf, PrimeHint{
			Managed: true,
			Kind:    "file",
			Path:    "docs/adr/0001-first.md",
			Hint:    "run docdag context",
		})
		if err != nil {
			t.Fatalf("PrimeHintJSON: %v", err)
		}
		want := "{\n" +
			"  \"schema_version\": 1,\n" +
			"  \"managed\": true,\n" +
			"  \"kind\": \"file\",\n" +
			"  \"path\": \"docs/adr/0001-first.md\",\n" +
			"  \"hint\": \"run docdag context\"\n" +
			"}\n"
		if buf.String() != want {
			t.Fatalf("hint = %q, want %q", buf.String(), want)
		}
	})

	t.Run("hint-command includes command", func(t *testing.T) {
		var buf bytes.Buffer
		err := PrimeHintJSON(&buf, PrimeHint{
			Managed: true,
			Kind:    "dir",
			Path:    "docs/adr",
			Command: "grep",
			Hint:    "run docdag query",
		})
		if err != nil {
			t.Fatalf("PrimeHintJSON: %v", err)
		}
		var got PrimeHint
		if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if got.SchemaVersion != PrimeHintSchemaVersion || got.Command != "grep" || got.Path != "docs/adr" {
			t.Errorf("hint = %+v", got)
		}
		if !strings.HasPrefix(strings.TrimSpace(buf.String()), "{\n  \"schema_version\": 1,\n  \"managed\": true,") {
			t.Errorf("hint = %s, want schema_version first", buf.String())
		}
	})

	t.Run("propagates writer error", func(t *testing.T) {
		if err := PrimeHintJSON(failingWriter{}, PrimeHint{Hint: "x"}); !errors.Is(err, errWriterClosed) {
			t.Errorf("err = %v, want %v", err, errWriterClosed)
		}
	})
}

func TestPrimeJSONCarriesHeader(t *testing.T) {
	var buf bytes.Buffer
	err := PrimeJSON(&buf, PrimeReport{
		Preset:        "adr",
		PresetVersion: 3,
		AsOf:          "2026-12-02",
		At:            "main",
	})
	if err != nil {
		t.Fatalf("PrimeJSON: %v", err)
	}
	var got PrimeReport
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.SchemaVersion != PrimeSchemaVersion || got.PresetVersion != 3 || got.AsOf != "2026-12-02" || got.At != "main" {
		t.Errorf("prime = %+v", got)
	}
}
