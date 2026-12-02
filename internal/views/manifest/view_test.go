package manifest

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func page(masked bool, dry, confirm *int) Page {
	return Page{
		Kind:      "Secret",
		Masked:    masked,
		State:     &editor.State{Buffer: editor.NewBuffer("a: b")},
		Diff:      &editor.DiffState{Old: editor.NewBuffer("a: b"), New: editor.NewBuffer("a: c")},
		OnDryRun:  func() { *dry++ },
		OnConfirm: func() { *confirm++ },
	}
}

func TestMaskedShowsNoticeAndBlocksApply(t *testing.T) {
	dry, confirm := 0, 0
	p := page(true, &dry, &confirm)
	tt := ui.NewTester(func(c *ui.Context) { Draw(c, c.Theme(), p) }, 1000, 600)
	if !tt.HasText(MaskedNotice) {
		t.Fatalf("notice missing: %v", tt.Texts())
	}
	for _, name := range []string{"Dry-run", "Confirm"} {
		_ = tt.Click(name)
	}
	if dry != 0 || confirm != 0 {
		t.Fatalf("masked page fired callbacks: dry=%d confirm=%d", dry, confirm)
	}
}

func TestUnmaskedBehavesAsBefore(t *testing.T) {
	dry, confirm := 0, 0
	p := page(false, &dry, &confirm)
	tt := ui.NewTester(func(c *ui.Context) { Draw(c, c.Theme(), p) }, 1000, 600)
	if tt.HasText(MaskedNotice) {
		t.Fatal("notice drawn while unmasked")
	}
	for _, name := range []string{"Dry-run", "Confirm"} {
		if err := tt.Click(name); err != nil {
			t.Fatal(err)
		}
	}
	if dry != 1 || confirm != 1 {
		t.Fatalf("callbacks dry=%d confirm=%d", dry, confirm)
	}
}

func TestApplyingBlocksConfirmAndCancel(t *testing.T) {
	dry, confirm := 0, 0
	p := page(false, &dry, &confirm)
	cancelled := 0
	p.OnCancel = func() { cancelled++ }
	p.Applying = true
	tt := ui.NewTester(func(c *ui.Context) { Draw(c, c.Theme(), p) }, 1000, 600)
	if !tt.HasText(ApplyingNotice) {
		t.Fatalf("applying notice missing: %v", tt.Texts())
	}
	for _, name := range []string{"Confirm", "Cancel"} {
		_ = tt.Click(name)
	}
	if confirm != 0 || cancelled != 0 {
		t.Fatalf("applying page fired callbacks: confirm=%d cancel=%d", confirm, cancelled)
	}
}

func TestTemplatePickerAndWarnings(t *testing.T) {
	var picked string
	p := Page{
		State:      &editor.State{Buffer: editor.NewBuffer("# new")},
		Templates:  []string{"ConfigMap", "Secret"},
		Template:   "ConfigMap",
		OnTemplate: func(name string) { picked = name },
		Warnings:   []string{"Unsaved edits discarded."},
	}
	tt := ui.NewTester(func(c *ui.Context) { Draw(c, c.Theme(), p) }, 1000, 600)
	if !tt.HasText("New resource") || !tt.HasText("Unsaved edits discarded.") {
		t.Fatalf("create page texts = %v", tt.Texts())
	}
	if err := tt.Click("Secret"); err != nil {
		t.Fatal(err)
	}
	if picked != "Secret" {
		t.Fatalf("picked %q", picked)
	}
}
