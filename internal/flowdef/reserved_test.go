package flowdef

import (
	"encoding/json"
	"slices"
	"testing"
)

// TestReservedPublicContract pins the exported Reserved predicate: every
// id the schema reserves is reserved, and lookalikes (other casing,
// surrounding whitespace, near misses, non-ASCII) are not. Reserved is an
// exact, case-sensitive map lookup over the schema's enum.
func TestReservedPublicContract(t *testing.T) {
	var s struct {
		Properties struct {
			ID struct {
				Not struct {
					Enum []string `json:"enum"`
				} `json:"not"`
			} `json:"id"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(Schema, &s); err != nil {
		t.Fatalf("parse schema reserved ids: %v", err)
	}
	enum := s.Properties.ID.Not.Enum

	// Every schema-reserved route name must be reported reserved, and the
	// set must not drift silently from the expected route names.
	want := []string{
		"connector-names", "deploy-all", "export", "halt-all", "import",
		"pause-all", "ports-in-use", "redeploy-all", "resume-all", "start-all",
		"stats", "stop-all", "undeploy-all",
	}
	got := slices.Clone(enum)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("schema reserved ids = %v, want %v", got, want)
	}
	for _, id := range enum {
		if !Reserved(id) {
			t.Errorf("Reserved(%q) = false, want true (schema-reserved)", id)
		}
	}

	negatives := []struct {
		name, id string
	}{
		{"empty", ""},
		{"uppercase", "EXPORT"},
		{"mixed case", "Export"},
		{"capitalised compound", "Redeploy-All"},
		{"leading space", " export"},
		{"trailing space", "export "},
		{"plural near miss", "exports"},
		{"prefix near miss", "redeploy"},
		{"underscore near miss", "redeploy_all"},
		{"allowed id", "patient-intake"},
		{"route word", "flows"},
		{"accented lookalike", "éxport"},
		{"accented suffix", "exporté"},
		{"emoji", "💥"},
		{"embedded newline", "export\nimport"},
	}
	for _, tt := range negatives {
		t.Run(tt.name, func(t *testing.T) {
			if Reserved(tt.id) {
				t.Errorf("Reserved(%q) = true, want false", tt.id)
			}
		})
	}
}
