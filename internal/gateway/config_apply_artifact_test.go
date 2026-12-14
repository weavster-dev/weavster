package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

func TestConfigApplyArtifactDispatch(t *testing.T) {
	alerts := &memAlerts{alerts: map[string]Alert{}}
	snippets := &memSnippets{
		snippets:  map[string]Snippet{},
		libraries: map[string]SnippetLibrary{},
	}
	items := memItems{}
	s := New(Config{Alerts: alerts, Snippets: snippets, Items: items})

	tests := []struct {
		kind, name string
		value      json.RawMessage
		exists     func() bool
	}{
		{"alert", "alert-a", json.RawMessage(`{"id":"alert-a"}`), func() bool { _, ok := alerts.alerts["alert-a"]; return ok }},
		{"snippet", "snippet-a", json.RawMessage(`{"name":"snippet-a"}`), func() bool { _, ok := snippets.snippets["snippet-a"]; return ok }},
		{"library", "library-a", json.RawMessage(`{"name":"library-a"}`), func() bool { _, ok := snippets.libraries["library-a"]; return ok }},
		{"script", "script-a", json.RawMessage(`"return true"`), func() bool { _, ok := items["scripts"]["script-a"]; return ok }},
		{"configmap", "config-a", json.RawMessage(`"value"`), func() bool { _, ok := items["configmap"]["config-a"]; return ok }},
		{"settings", "setting-a", json.RawMessage(`{"enabled":true}`), func() bool { _, ok := items["settings"]["setting-a"]; return ok }},
	}
	for _, tt := range tests {
		t.Run(tt.kind, func(t *testing.T) {
			if err := s.putArtifact(tt.kind, tt.name, tt.value)(context.Background()); err != nil {
				t.Fatalf("putArtifact: %v", err)
			}
			if !tt.exists() {
				t.Fatal("putArtifact did not write to the expected store")
			}
			if err := s.deleteArtifact(context.Background(), tt.kind, tt.name); err != nil {
				t.Fatalf("deleteArtifact: %v", err)
			}
			if tt.exists() {
				t.Fatal("deleteArtifact did not remove from the expected store")
			}
		})
	}
}

func TestConfigApplyArtifactRejectsMalformedJSON(t *testing.T) {
	s := New(Config{
		Alerts:   &memAlerts{alerts: map[string]Alert{}},
		Snippets: &memSnippets{snippets: map[string]Snippet{}, libraries: map[string]SnippetLibrary{}},
	})
	for _, kind := range []string{"alert", "snippet", "library", "flow"} {
		t.Run(kind, func(t *testing.T) {
			if err := s.putArtifact(kind, "name", json.RawMessage(`{`))(context.Background()); err == nil {
				t.Fatal("putArtifact accepted malformed JSON")
			}
		})
	}
}

// failingItems is an ItemStore whose writes and deletes always fail,
// recording the storage kind each call was routed to.
type failingItems struct {
	putKind, deleteKind string
}

func (*failingItems) ListItems(context.Context, string) (map[string]json.RawMessage, error) {
	return nil, nil
}

func (*failingItems) GetItem(context.Context, string, string) (json.RawMessage, error) {
	return nil, ErrItemNotFound
}

func (f *failingItems) PutItem(_ context.Context, kind, _ string, _ json.RawMessage) error {
	f.putKind = kind
	return errDisk
}

func (f *failingItems) DeleteItem(_ context.Context, kind, _ string) error {
	f.deleteKind = kind
	return errDisk
}

func (*failingItems) ReplaceItems(context.Context, string, map[string]json.RawMessage) error {
	return errDisk
}

// TestConfigApplyArtifactErrorPropagation checks that backend failures
// from putArtifact and deleteArtifact reach the caller unchanged, for
// every routed kind, and that item-backed kinds reach the ItemStore
// under their storage kind.
func TestConfigApplyArtifactErrorPropagation(t *testing.T) {
	ctx := context.Background()

	t.Run("put backend errors", func(t *testing.T) {
		tests := []struct {
			name  string
			cfg   Config
			kind  string
			value json.RawMessage
		}{
			{"alert", Config{Alerts: &memAlerts{alerts: map[string]Alert{}, fail: true}}, "alert", json.RawMessage(`{"id":"a"}`)},
			{"snippet", Config{Snippets: &memSnippets{snippets: map[string]Snippet{}, libraries: map[string]SnippetLibrary{}, fail: true}}, "snippet", json.RawMessage(`{"name":"s"}`)},
			{"library", Config{Snippets: &memSnippets{snippets: map[string]Snippet{}, libraries: map[string]SnippetLibrary{}, fail: true}}, "library", json.RawMessage(`{"name":"l"}`)},
			{"flow", Config{Transfer: fakeTransfer{err: errDisk}}, "flow", json.RawMessage(`{"id":"f"}`)},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				s := New(tt.cfg)
				if err := s.putArtifact(tt.kind, "name", tt.value)(ctx); !errors.Is(err, errDisk) {
					t.Fatalf("putArtifact(%s) error = %v, want %v", tt.kind, err, errDisk)
				}
			})
		}
	})

	// Item-backed kinds: script/configmap/settings must be routed to
	// their storage kind, and the store's error must propagate.
	for _, tt := range []struct{ kind, storageKind string }{
		{"script", "scripts"},
		{"configmap", "configmap"},
		{"settings", "settings"},
	} {
		t.Run("items/"+tt.kind, func(t *testing.T) {
			items := &failingItems{}
			s := New(Config{Items: items})
			if err := s.putArtifact(tt.kind, "name", json.RawMessage(`"v"`))(ctx); !errors.Is(err, errDisk) {
				t.Fatalf("putArtifact(%s) error = %v, want %v", tt.kind, err, errDisk)
			}
			if items.putKind != tt.storageKind {
				t.Errorf("putArtifact routed to item kind %q, want %q", items.putKind, tt.storageKind)
			}
			if err := s.deleteArtifact(ctx, tt.kind, "name"); !errors.Is(err, errDisk) {
				t.Fatalf("deleteArtifact(%s) error = %v, want %v", tt.kind, err, errDisk)
			}
			if items.deleteKind != tt.storageKind {
				t.Errorf("deleteArtifact routed to item kind %q, want %q", items.deleteKind, tt.storageKind)
			}
		})
	}

	t.Run("delete missing artifacts", func(t *testing.T) {
		s := New(Config{
			Alerts:   &memAlerts{alerts: map[string]Alert{}},
			Snippets: &memSnippets{snippets: map[string]Snippet{}, libraries: map[string]SnippetLibrary{}},
			Items:    memItems{},
		})
		for _, tt := range []struct {
			kind string
			want error
		}{
			{"alert", ErrAlertNotFound},
			{"snippet", ErrSnippetNotFound},
			{"library", ErrLibraryNotFound},
			{"settings", ErrItemNotFound},
		} {
			t.Run(tt.kind, func(t *testing.T) {
				if err := s.deleteArtifact(ctx, tt.kind, "missing"); !errors.Is(err, tt.want) {
					t.Fatalf("deleteArtifact(%s, missing) error = %v, want %v", tt.kind, err, tt.want)
				}
			})
		}
	})
}
