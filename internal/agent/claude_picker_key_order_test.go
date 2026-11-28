package agent

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
)

// Claude Code writes settings.json back with each modelPicker row in its
// schema's order, { model, label, description } (2.1.332), and magpie wrote
// them in Go's map order, so every write by either one flipped the keys.
func TestClaudePickerRowsKeepClaudeCodesKeyOrder(t *testing.T) {
	home := syncHome(t)
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"glm-4.6", "glm-5"}}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".claude", "settings.json")
	writeFile(t, path, "{\n  \"theme\": \"dark\"\n}\n")
	if err := claude(home).Apply("model", "relay/glm-4.6"); err != nil {
		t.Fatal(err)
	}
	raw, has := edit.GetJSON(path, "modelPicker")
	if !has {
		t.Fatalf("no modelPicker:\n%s", readFile(path))
	}
	var p struct{ Options []json.RawMessage }
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		t.Fatal(err)
	}
	if len(p.Options) == 0 {
		t.Fatalf("no rows:\n%s", raw)
	}
	for _, row := range p.Options {
		keys := objectKeys(t, row)
		want := []string{"model", "label", "description"}
		if len(keys) != len(want) {
			t.Fatalf("row keys %v, want %v", keys, want)
		}
		for i := range want {
			if keys[i] != want[i] {
				t.Fatalf("row keys %v, want %v", keys, want)
			}
		}
	}
}

func objectKeys(t *testing.T, raw json.RawMessage) []string {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(raw))
	if _, err := dec.Token(); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			t.Fatal(err)
		}
		keys = append(keys, tok.(string))
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			t.Fatal(err)
		}
	}
	return keys
}
