package manifest

import (
	"runtime"
	"strconv"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	lucide "github.com/opengoui/icons/name"

	kit "github.com/dacsang97/nakube/internal/ui"
)

// Page is the YAML editor tab, as Lens draws it: a toolbar that is always
// there (Save, Save & close, Revert, Find, Dry-run, Reveal, Close), the line
// naming the object, the editor with line numbers and YAML highlighting,
// and a status bar with the last save's result. Saving and dry runs stay
// with the shell.
type Page struct {
	// Kind, Name and Namespace name the object on the "Editing" line;
	// OnNamespace follows the namespace's link.
	Kind        string
	Name        string
	Namespace   string
	OnNamespace func()
	State       *editor.State
	Diff        *editor.DiffState
	// Dirty marks unsaved edits: Revert is enabled and the toolbar says so.
	Dirty bool
	// ReadOnly makes the editor read-only and hides Save; ReadOnlyReason
	// says why beside "Read-only".
	ReadOnly       bool
	ReadOnlyReason string
	// OnSave applies the text, as ⌘S / Ctrl+S does; OnSaveClose applies it
	// and closes the editor once applied. OnRevert puts the loaded text
	// back, and OnClose closes the editor (asking first when Dirty).
	OnSave      func()
	OnSaveClose func()
	OnRevert    func()
	OnClose     func()
	OnDryRun    func()
	OnReveal    func()
	OnCancel    func()
	OnConfirm   func()
	Pending     bool
	// Masked means the text shows hidden Secret values. Dry-run and Confirm
	// are disabled until the shell reveals them.
	Masked bool
	// Applying is true while an apply runs; Save and Confirm are disabled.
	Applying bool
	// Notice is the last save's success, as "Applied ConfigMap/demo".
	Notice string
	// Err is the last failure; ErrLine and ErrColumn, from 1, place it in
	// the text when known, and the status bar then offers to go there.
	Err       string
	ErrLine   int
	ErrColumn int
	// Warnings are drawn above the editor in the warning colour.
	Warnings []string
	// Templates, when set, shows a picker for a new resource; Template is
	// the chosen one and OnTemplate switches the editor to another.
	Templates  []string
	Template   string
	OnTemplate func(name string)
}

// MaskedNotice is shown while Masked is true.
const MaskedNotice = "Values are hidden. Reveal values before you edit or apply."

// ApplyingNotice is shown while Applying is true.
const ApplyingNotice = "Applying…"

// UnsavedNotice marks a Dirty editor in the toolbar.
const UnsavedNotice = "● Unsaved changes"

// SaveShortcut is the key that saves, as the Save button's tooltip shows.
func SaveShortcut() string {
	if runtime.GOOS == "darwin" {
		return "⌘S"
	}
	return "Ctrl+S"
}

// Draw paints the editor or the dry-run diff.
func Draw(c *ui.Context, t *ui.Theme, page Page) {
	canSave := !page.ReadOnly && !page.Masked && page.State != nil && page.Diff == nil && !page.Applying
	if page.State != nil {
		page.State.ReadOnly = page.ReadOnly
	}
	if canSave && page.OnSave != nil && c.Shortcut(ui.Cmd, ui.KeyS) {
		page.OnSave()
	}
	// Fixed slots: notices that come and go do not move the editor or its
	// buttons to another place among their siblings.
	ui.Column(c).Fill().Gap(8).MinWidth(0).Children(func() {
		toolbar(c, t, page, canSave)
		objectLine(c, t, page)
		ui.Column(c).Gap(4).MinWidth(0).Children(func() {
			notices(c, t, page)
		})
		ui.Column(c).Grow(1).FillWidth().MinHeight(0).Gap(8).Children(func() {
			body(c, t, page)
		})
		ui.Column(c).MinWidth(0).Children(func() {
			statusBar(c, t, page)
		})
	})
}

// notices are the template picker of a new resource, the masked-values
// notice and the warnings.
func notices(c *ui.Context, t *ui.Theme, page Page) {
	if len(page.Templates) > 0 {
		ui.Row(c).Gap(4).Wrap().AlignItems(ui.Center).Children(func() {
			ui.Text(c, "Template").FontSize(12).TextColor(t.TextMuted)
			for _, name := range page.Templates {
				b := ui.Button(c, name).Shrink(0).FontSize(12)
				if name == page.Template {
					b.Background(t.Accent).TextColor(t.AccentText)
				}
				if b.Clicked() && page.OnTemplate != nil {
					page.OnTemplate(name)
				}
			}
		})
	}
	if page.Masked {
		ui.Text(c, MaskedNotice).TextColor(t.Warning)
	}
	for _, w := range page.Warnings {
		ui.Text(c, w).TextColor(t.Warning)
	}
}

// body is the editor, a skeleton while it loads, or the dry run's diff
// with Cancel and Confirm.
func body(c *ui.Context, t *ui.Theme, page Page) {
	switch {
	case page.State == nil:
		if page.Err == "" {
			editorSkeleton(c, t)
		}
	case page.Pending && page.Diff == nil:
		editor.View(c, page.State).Height(160)
		editorSkeleton(c, t)
	case page.Diff != nil:
		editor.DiffView(c, page.Diff).Fill()
		blocked := page.Masked || page.Applying
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if ui.Button(c, "Cancel").Disabled(page.Applying).Clicked() && !page.Applying && page.OnCancel != nil {
				page.OnCancel()
			}
			if ui.PrimaryButton(c, "Confirm").Disabled(blocked).Clicked() && !blocked && page.OnConfirm != nil {
				page.OnConfirm()
			}
		})
	default:
		editor.View(c, page.State).Fill()
	}
}

// toolbar is the row of editor actions, with the editor's state at its
// right: read-only, unsaved changes, or an apply under way.
func toolbar(c *ui.Context, t *ui.Theme, page Page, canSave bool) {
	// The actions, the status and Close sit in fixed slots, so a status
	// that comes or goes does not change which button is which.
	ui.Row(c).Gap(6).AlignItems(ui.Center).MinWidth(0).Label("Editor toolbar").Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).MinWidth(0).Children(func() {
			editorActions(c, t, page, canSave)
		})
		ui.Box(c).Grow(1)
		ui.Row(c).Gap(4).AlignItems(ui.Center).Shrink(0).Children(func() {
			switch {
			case page.Applying:
				ui.Text(c, ApplyingNotice).FontSize(12).TextColor(t.TextMuted).SingleLine()
			case page.ReadOnly:
				ui.Icon(c, kit.Icon(lucide.Lock)).Size(14, 14).TextColor(t.TextMuted)
				ui.Text(c, "Read-only").FontSize(12).TextColor(t.TextMuted).SingleLine()
				if page.ReadOnlyReason != "" {
					ui.Text(c, "· "+page.ReadOnlyReason).FontSize(12).TextColor(t.TextMuted).SingleLine()
				}
			case page.Dirty:
				ui.Text(c, UnsavedNotice).FontSize(12).TextColor(t.Warning).SingleLine()
			}
		})
		if page.OnClose != nil && kit.ActionButton(c, t, kit.Icon(lucide.X), "Close editor", false, false).Clicked() {
			page.OnClose()
		}
	})
}

// editorActions are the toolbar's buttons: Save and Save & close unless
// read-only, Revert, Find, Dry-run, and Reveal for a Secret.
func editorActions(c *ui.Context, t *ui.Theme, page Page, canSave bool) {
	if !page.ReadOnly {
		save := ui.PrimaryButton(c, "").Height(kit.IconCell).Padding(0, 12).Gap(6).Radius(6).Shrink(0).
			Label("Save").Tooltip("Save (" + SaveShortcut() + ")").Disabled(!canSave)
		save.Children(func() {
			ui.Icon(c, kit.Icon(lucide.Save)).Size(16, 16).Shrink(0)
			ui.Text(c, "Save").FontSize(13).SingleLine()
		})
		if save.Clicked() && canSave && page.OnSave != nil {
			page.OnSave()
		}
		if page.OnSaveClose != nil {
			if b := kit.ActionButton(c, t, kit.Icon(lucide.SaveAll), "Save & close", false, true).Disabled(!canSave); b.Clicked() && canSave {
				page.OnSaveClose()
			}
		}
	}
	if page.OnRevert != nil {
		revertable := page.Dirty && !page.Applying && page.Diff == nil
		if b := kit.ActionButton(c, t, kit.Icon(lucide.Undo2), "Revert", false, true).Disabled(!revertable); b.Clicked() && revertable {
			page.OnRevert()
		}
	}
	if page.State != nil && page.Diff == nil && kit.ActionButton(c, t, kit.Icon(lucide.Search), "Find", false, true).Tooltip("Find in YAML").Clicked() {
		page.State.Run(editor.Find)
	}
	if page.OnDryRun != nil && !page.ReadOnly {
		blocked := page.Masked || page.Applying
		if b := kit.ActionButton(c, t, kit.Icon(lucide.FileDiff), "Dry-run", false, true).Disabled(blocked); b.Clicked() && !blocked {
			page.OnDryRun()
		}
	}
	if page.Kind == "Secret" && page.OnReveal != nil && kit.ActionButton(c, t, kit.Icon(lucide.Eye), "Reveal", false, true).Clicked() {
		page.OnReveal()
	}
}

// objectLine names what the editor shows, as Lens's "Editing Pod web in
// namespace prod" with the namespace a link; a read-only editor views
// rather than edits, and says so; a new resource says so.
func objectLine(c *ui.Context, t *ui.Theme, page Page) {
	if len(page.Templates) > 0 || page.Kind == "" {
		ui.Text(c, "New resource").FontSize(15).FontWeight(600)
		return
	}
	verb := "Editing"
	if page.ReadOnly {
		verb = "Viewing"
	}
	ui.Row(c).Gap(4).AlignItems(ui.Center).Wrap().MinWidth(0).Children(func() {
		ui.Text(c, verb).TextColor(t.TextMuted).FontSize(12)
		ui.Text(c, page.Kind).FontSize(12)
		ui.Text(c, page.Name).FontSize(12).Bold().MinWidth(0)
		if page.Namespace != "" {
			ui.Text(c, "in namespace").TextColor(t.TextMuted).FontSize(12)
			kit.Link(c, t, page.Namespace, page.OnNamespace)
		}
		if page.ReadOnly {
			note := "· Read-only"
			if page.ReadOnlyReason != "" {
				note += " (" + page.ReadOnlyReason + ")"
			}
			ui.Text(c, note).TextColor(t.TextMuted).FontSize(12)
		}
	})
}

// statusBar is the last save's result under the editor: the error, with
// where it is in the text when known, or the success notice.
func statusBar(c *ui.Context, t *ui.Theme, page Page) {
	switch {
	case page.Err != "":
		ui.Row(c).Gap(8).AlignItems(ui.Center).MinWidth(0).Label("Editor status").Children(func() {
			ui.Icon(c, kit.Icon(lucide.CircleAlert)).Size(14, 14).Shrink(0).TextColor(t.Danger)
			ui.Text(c, errorText(page)).TextColor(t.Danger).Grow(1).MinWidth(0)
			if page.ErrLine > 0 && page.State != nil && ui.Button(c, "Go to line "+strconv.Itoa(page.ErrLine)).Shrink(0).Clicked() {
				page.State.GoTo(editor.Pos{Line: page.ErrLine - 1, Col: max(page.ErrColumn-1, 0)})
			}
		})
	case page.Notice != "":
		ui.Row(c).Gap(8).AlignItems(ui.Center).MinWidth(0).Label("Editor status").Children(func() {
			ui.Icon(c, kit.Icon(lucide.CircleCheck)).Size(14, 14).Shrink(0).TextColor(t.Success)
			ui.Text(c, page.Notice).TextColor(t.Success).MinWidth(0)
		})
	}
}

// errorText is Err with where it is: "Line 4, column 3: …" when known.
func errorText(page Page) string {
	if page.ErrLine <= 0 {
		return page.Err
	}
	at := "Line " + strconv.Itoa(page.ErrLine)
	if page.ErrColumn > 0 {
		at += ", column " + strconv.Itoa(page.ErrColumn)
	}
	return at + ": " + page.Err
}

func editorSkeleton(c *ui.Context, t *ui.Theme) {
	widths := []float32{280, 160, 320, 220, 120, 260, 180, 300}
	kit.Status(c, "Loading").Children(func() {
		for _, width := range widths {
			kit.Bar(c, t, width, 10)
		}
	})
}
