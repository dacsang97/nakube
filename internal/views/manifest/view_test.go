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

func TestToolbarSavesEditableAndHidesSaveWhenReadOnly(t *testing.T) {
	saved := 0
	p := Page{
		Kind: "Pod", Name: "web", Namespace: "prod",
		State:  &editor.State{Buffer: editor.NewBuffer("a: b")},
		Dirty:  true,
		OnSave: func() { saved++ },
	}
	tt := ui.NewTester(func(c *ui.Context) { Draw(c, c.Theme(), p) }, 1000, 600)
	for _, want := range []string{"Save", "Find", UnsavedNotice, "Editing", "in namespace", "prod"} {
		if _, ok := tt.Find(want); !ok {
			t.Fatalf("no %q in %v", want, tt.Texts())
		}
	}
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyS)
	if saved != 2 {
		t.Fatalf("Save and ⌘S saved %d times, want 2", saved)
	}

	p.ReadOnly, p.ReadOnlyReason = true, "values are hidden"
	tt = ui.NewTester(func(c *ui.Context) { Draw(c, c.Theme(), p) }, 1000, 600)
	if _, ok := tt.Find("Save"); ok {
		t.Fatalf("read-only page offers Save: %v", tt.Texts())
	}
	if !tt.HasText("Read-only") || !p.State.ReadOnly {
		t.Fatalf("read-only not shown or editor editable: %v", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyS)
	if saved != 2 {
		t.Fatal("⌘S saved a read-only page")
	}
}

func TestStatusBarPlacesErrorsAndShowsSuccess(t *testing.T) {
	p := Page{
		State: &editor.State{Buffer: editor.NewBuffer("a: b\nc: [\n")}, Kind: "ConfigMap", Name: "x",
		Err: "Invalid YAML: did not find expected node content", ErrLine: 2, ErrColumn: 4,
	}
	tt := ui.NewTester(func(c *ui.Context) { Draw(c, c.Theme(), p) }, 1000, 600)
	if !tt.HasText("Line 2, column 4: Invalid YAML") {
		t.Fatalf("error without its place: %v", tt.Texts())
	}
	if err := tt.Click("Go to line 2"); err != nil {
		t.Fatal(err)
	}
	if got := p.State.CursorPos(); got.Line != 1 || got.Col != 3 {
		t.Fatalf("caret at %+v, want line 1 col 3", got)
	}
	p.Err, p.Notice = "", "Applied ConfigMap/x"
	tt = ui.NewTester(func(c *ui.Context) { Draw(c, c.Theme(), p) }, 1000, 600)
	if !tt.HasText("Applied ConfigMap/x") {
		t.Fatalf("no success notice: %v", tt.Texts())
	}
}
