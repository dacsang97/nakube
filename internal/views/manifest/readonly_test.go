package manifest

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// TestReadOnlySecretSaysViewing pins the object line of a read-only
// editor: it views, not edits, and says why it is read-only.
func TestReadOnlySecretSaysViewing(t *testing.T) {
	p := Page{
		Kind: "Secret", Name: "k3s-serving", Namespace: "kube-system",
		State:    &editor.State{Buffer: editor.NewBuffer("a: b")},
		ReadOnly: true, ReadOnlyReason: "values are hidden",
	}
	tt := ui.NewTester(func(c *ui.Context) { Draw(c, c.Theme(), p) }, 1000, 600)
	texts := tt.Texts()
	for _, want := range []string{"Viewing", "Secret", "k3s-serving", "in namespace", "· Read-only (values are hidden)"} {
		if !slices.Contains(texts, want) {
			t.Fatalf("no %q in %v", want, texts)
		}
	}
	if slices.Contains(texts, "Editing") {
		t.Fatalf("read-only editor says Editing: %v", texts)
	}
}
