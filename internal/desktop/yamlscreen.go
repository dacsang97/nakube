package desktop

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/yaml"

	"github.com/dacsang97/nakube/internal/cluster"
	"github.com/dacsang97/nakube/internal/views/manifest"
)

// The cluster calls the YAML screen makes. Tests replace them to run the
// success paths without a cluster.
var (
	applyOne  = (*cluster.Session).Apply
	applyAll  = (*cluster.Session).ApplyAll
	dryRunOne = (*cluster.Session).DryRunApply
	dryRunAll = (*cluster.Session).DryRunApplyAll
)

const (
	discardedNotice = "Unsaved edits discarded."
	conflictMessage = "Conflict / ownership: the object changed on the server or another field manager owns these fields. Reload the YAML and apply again."
	identityMessage = "Conflict / ownership: the YAML now names a different object than the one this editor opened. Open that object's own editor, or create it as a new resource."
)

// yamlScreen is one YAML tab. Create marks a new object opened from a
// template (Template names it) rather than fetched from the cluster.
// Previews holds one dry-run preview per document of a multi-document or
// created body; Applying is true while an apply runs off the UI thread,
// and Done once an apply that closes the editor succeeded (the next frame
// closes it). Loaded is the text the editor loaded or last saved, which
// Revert puts back. Saved is the last save's success notice; ErrLine and
// ErrColumn, from 1, place Err in the text when known.
type yamlScreen struct {
	Identity  cluster.Identity
	State     *editor.State
	Diff      *editor.DiffState
	Confirm   YAMLConfirm
	Err       string
	ErrLine   int
	ErrColumn int
	Saved     string
	Notice    string
	Warnings  []string
	Pending   bool
	Create    bool
	Template  string
	Previews  []cluster.ApplyPreview
	Applying  bool
	Done      bool
	Loaded    string
}

// dirtyMark leads the title of a tab whose editor has unsaved edits.
const dirtyMark = "● "

func newYAMLState(body string) *editor.State {
	buf := editor.NewBuffer(body)
	buf.SetLanguage(editor.LanguageFor("resource.yaml"))
	return &editor.State{Buffer: buf}
}

// edited reports unsaved edits: text that differs from what the editor
// loaded or last saved.
func (s *yamlScreen) edited() bool {
	return s != nil && s.State != nil && s.State.Buffer != nil && s.State.Buffer.Modified()
}

// masked is a Secret shown with hidden values: it may not be dry-run or
// applied, or the placeholders would be written as the data.
func (a *App) masked(s *yamlScreen) bool {
	return s != nil && !s.Create && s.Identity.Kind == "Secret" && !a.secretReveal
}

// yamlReadOnly is why the editor may not save, "" when it may: a Secret
// whose values are hidden, or an object the user may not patch.
func (a *App) yamlReadOnly(s *yamlScreen) string {
	switch {
	case s == nil || s.Create:
		return ""
	case a.masked(s):
		return "values are hidden"
	case !a.actionAllowed(listRow{Namespace: s.Identity.Namespace, Name: s.Identity.Name, Identity: s.Identity}, "edit"):
		return "you may not change this " + s.Identity.Kind
	}
	return ""
}

func (a *App) drawYAML(c *ui.Context, t *ui.Theme) {
	page := manifest.Page{OnClose: a.closeYAML, OnDryRun: a.dryRunYAML}
	screen := a.yaml
	if screen != nil {
		a.mu.Lock()
		done := screen.Done
		page.Err, page.ErrLine, page.ErrColumn = screen.Err, screen.ErrLine, screen.ErrColumn
		page.Notice = screen.Saved
		page.Kind = screen.Identity.Kind
		page.Name = screen.Identity.Name
		page.Namespace = screen.Identity.Namespace
		page.State = screen.State
		page.Diff = screen.Diff
		page.Pending = screen.Pending
		page.Applying = screen.Applying
		page.Dirty = screen.edited()
		if screen.Notice != "" {
			page.Warnings = append(page.Warnings, screen.Notice)
		}
		page.Warnings = append(page.Warnings, screen.Warnings...)
		a.mu.Unlock()
		if done {
			a.finishApply()
			return
		}
		page.Masked = a.masked(screen)
		page.ReadOnlyReason = a.yamlReadOnly(screen)
		page.ReadOnly = page.ReadOnlyReason != ""
		if screen.Create {
			page.Templates = templateNames()
			page.Template = screen.Template
			page.OnTemplate = a.chooseTemplate
		} else {
			page.OnReveal = func() {
				notice := ""
				a.mu.Lock()
				if screen.edited() {
					notice = discardedNotice
				}
				a.mu.Unlock()
				a.secretReveal = !a.secretReveal
				a.openYAMLWith(screen.Identity, notice)
			}
			if ns := page.Namespace; ns != "" {
				page.OnNamespace = func() {
					a.showScreen("namespaces", false)
					a.openResource(mustIdentity("Namespace", "", ns))
				}
			}
		}
		page.OnSave = func() { a.saveYAML(false) }
		page.OnSaveClose = func() { a.saveYAML(true) }
		page.OnRevert = a.revertYAML
		page.OnCancel = func() {
			a.mu.Lock()
			screen.Diff = nil
			screen.Previews = nil
			a.mu.Unlock()
		}
		page.OnConfirm = a.applyYAMLAsync
	}
	manifest.Draw(c, t, page)
	a.drawClosePrompt(c, t)
}

// finishApply closes an applied editor and reloads the list it came from.
func (a *App) finishApply() {
	a.backFromYAML()
	a.mu.Lock()
	selected := a.selected
	a.mu.Unlock()
	if !isLive(selected) {
		a.loadList(selected)
	}
}

// yamlDirty reports a YAML editor with unsaved edits in tab id.
func (a *App) yamlDirty(id string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if id == a.active {
		return a.yaml.edited()
	}
	b := a.bodies[id]
	return b != nil && b.yaml.edited()
}

// requestClose closes tab id; a YAML editor with unsaved edits comes to
// the front and asks first: Save, Discard or Cancel.
func (a *App) requestClose(id string) {
	if !a.yamlDirty(id) {
		a.closeTab(id)
		return
	}
	if a.active != id {
		a.activate(id)
	}
	a.closePrompt = id
	a.invalidate()
}

// closeYAML is the editor's Close: it asks first when there are unsaved
// edits.
func (a *App) closeYAML() {
	if a.yamlDirty(a.active) {
		a.closePrompt = a.active
		a.invalidate()
		return
	}
	a.backFromYAML()
}

// ClosePromptText is the question a dirty editor asks before it closes.
const ClosePromptText = "This editor has changes that are not applied to the cluster."

// drawClosePrompt asks what to do with unsaved edits before the editor
// closes: Save applies them and closes once applied (a failure keeps the
// editor open with the reason), Discard closes without applying, and
// Cancel, Escape or a click outside keep editing.
func (a *App) drawClosePrompt(c *ui.Context, t *ui.Theme) {
	if a.closePrompt == "" || a.closePrompt != a.active {
		return
	}
	open := true
	ui.Modal(c, &open, func() {
		ui.Column(c).Padding(16).Gap(10).Width(420).Label("Unsaved changes").Children(func() {
			ui.Text(c, "Save changes before closing?").FontSize(16).Bold()
			ui.Text(c, ClosePromptText).TextColor(t.TextMuted)
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, "Cancel").Label("Keep editing").Clicked() {
					open = false
				}
				if ui.Button(c, "Discard").Label("Discard changes").Clicked() {
					a.closePrompt = ""
					a.backFromYAML()
				}
				if ui.PrimaryButton(c, "Save").Label("Save and close").Clicked() {
					a.closePrompt = ""
					a.saveYAML(true)
				}
			})
		})
	})
	if !open {
		a.closePrompt = ""
	}
}

// detailKey names a detail tab: its kind and the object it shows.
func detailKey(kind, objectKind, namespace, name string) string {
	return kind + "\x00" + objectKind + "/" + namespace + "/" + name
}

// openYAML opens the editor for id. An editor of id that is open with
// unsaved edits comes to the front as it is, not reloaded over them.
func (a *App) openYAML(id cluster.Identity) {
	a.ensureTabs()
	if tab, ok := a.tabs.byDetail(detailKey("yaml", id.Kind, id.Namespace, id.Name)); ok && a.yamlDirty(tab) {
		a.activate(tab)
		return
	}
	a.openYAMLWith(id, "")
}

// openYAMLWith opens (or reopens) the editor for id; notice is shown above
// it, for example after a Reveal threw away edits.
func (a *App) openYAMLWith(id cluster.Identity, notice string) {
	title := id.Name + ".yaml"
	if id.Name == "" {
		title = "YAML"
	}
	a.openDetail("yaml", id.Kind, id.Namespace, id.Name, title)
	a.ensureTabs()
	owner := a.active
	screen := &yamlScreen{Identity: id, Notice: notice}
	a.mode = "yaml"
	a.yaml = screen
	a.stash()
	reveal := a.secretReveal
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		body, err := a.session.GetYAML(ctx, id)
		a.mu.Lock()
		b := a.bodies[owner]
		if b == nil || b.yaml != screen {
			a.mu.Unlock()
			return
		}
		if err != nil {
			screen.Err = publicError(err)
			a.mu.Unlock()
			a.invalidate()
			return
		}
		if id.Kind == "Secret" && !reveal {
			body = maskSecretYAML(body)
		}
		screen.State = newYAMLState(body)
		screen.Loaded = body
		screen.Err = ""
		a.mu.Unlock()
		a.invalidate()
		if warning := a.hpaWarning(ctx, id); warning != "" {
			a.mu.Lock()
			if b := a.bodies[owner]; b != nil && b.yaml == screen {
				screen.Warnings = append(screen.Warnings, warning)
			}
			a.mu.Unlock()
			a.invalidate()
		}
	}()
}

// OpenCreate opens an editor for a new resource with the template picker.
// List headers and the tab bar call it. A new-resource editor with unsaved
// edits comes to the front as it is.
func (a *App) OpenCreate() {
	a.ensureTabs()
	if tab, ok := a.tabs.byDetail(detailKey("yaml", "", "", "new")); ok && a.yamlDirty(tab) {
		a.activate(tab)
		return
	}
	a.openDetail("yaml", "", "", "new", "New resource")
	a.ensureTabs()
	screen := &yamlScreen{Create: true, State: newYAMLState(blankCreateBody), Loaded: blankCreateBody}
	a.mode = "yaml"
	a.yaml = screen
	a.stash()
	a.invalidate()
}

// chooseTemplate fills a create editor with a template. With exactly one
// namespace selected, a namespaced template is written into it.
func (a *App) chooseTemplate(name string) {
	screen := a.yaml
	if screen == nil || !screen.Create {
		return
	}
	a.mu.Lock()
	ns := a.singleNamespaceLocked()
	a.mu.Unlock()
	body, ok := templateBody(name, ns)
	if !ok {
		return
	}
	a.mu.Lock()
	screen.Notice = ""
	if screen.edited() {
		screen.Notice = discardedNotice
	}
	screen.Template = name
	screen.State = newYAMLState(body)
	screen.Loaded = body
	screen.Diff = nil
	screen.Previews = nil
	screen.Err = ""
	a.mu.Unlock()
	a.invalidate()
}

// multiDocument reports a body with more than one object.
func multiDocument(body string) bool {
	docs, err := cluster.SplitDocuments(body)
	return err == nil && len(docs) > 1
}

func (a *App) dryRunYAML() {
	screen := a.yaml
	body, ok := a.screenText(screen)
	if !ok {
		return
	}
	owner := a.active
	all := screen.Create || multiDocument(body)
	a.mu.Lock()
	screen.Pending = true
	screen.Diff = nil
	screen.Previews = nil
	a.mu.Unlock()
	a.invalidate()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var previews []cluster.ApplyPreview
		var err error
		if all {
			previews, err = dryRunAll(a.session, ctx, body)
		} else {
			var p *cluster.ApplyPreview
			p, err = dryRunOne(a.session, ctx, body)
			if p != nil {
				previews = []cluster.ApplyPreview{*p}
			}
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		b := a.bodies[owner]
		if b == nil || b.yaml != screen {
			return
		}
		screen.Pending = false
		if err != nil {
			screen.Err = applyError(err)
			a.invalidate()
			return
		}
		if all {
			screen.Previews = previews
			screen.Confirm = YAMLConfirm{Open: true, Body: body}
		} else {
			screen.Confirm = OpenYAML(&previews[0], body)
		}
		old, newBuf := editor.NewBuffer(joinDocs(previews, true)), editor.NewBuffer(joinDocs(previews, false))
		lang := editor.LanguageFor("resource.yaml")
		old.SetLanguage(lang)
		newBuf.SetLanguage(lang)
		screen.Diff = &editor.DiffState{Old: old, New: newBuf}
		screen.Err = ""
		a.invalidate()
	}()
}

// joinDocs lays previews out as one YAML stream: the live side or the
// predicted side.
func joinDocs(previews []cluster.ApplyPreview, live bool) string {
	parts := make([]string, len(previews))
	for i, p := range previews {
		parts[i] = p.Predicted
		if live {
			parts[i] = p.Live
		}
	}
	return strings.Join(parts, "---\n")
}

// applyYAMLAsync applies what the dry run confirmed (Confirm under the
// diff) and closes the editor once applied.
func (a *App) applyYAMLAsync() {
	screen := a.yaml
	if screen == nil {
		return
	}
	a.mu.Lock()
	dialog := screen.Confirm
	previews := append([]cluster.ApplyPreview(nil), screen.Previews...)
	a.mu.Unlock()
	a.startApply(true, func(ctx context.Context, body string) (string, string) {
		if len(previews) > 0 {
			return a.applyDocs(ctx, previewIDs(previews), body)
		}
		dialog.Body = body
		if err := ConfirmYAML(dialog, true, func(id cluster.Identity, b string) error {
			return applyOne(a.session, ctx, id, b)
		}); err != nil {
			return "", applyError(err)
		}
		return appliedNotice([]cluster.Identity{dialog.Identity}), ""
	})
}

// saveYAML applies the editor's text as it stands: Save, ⌘S / Ctrl+S, and
// Save & close (closeAfter). One document goes to the object the editor
// opened; a new resource, or several documents, is dry-run first for the
// objects it names, which are then applied in order. Success says what
// was applied and marks the text saved, or closes the editor.
func (a *App) saveYAML(closeAfter bool) {
	screen := a.yaml
	if screen == nil || a.yamlReadOnly(screen) != "" {
		return
	}
	id, create := screen.Identity, screen.Create
	a.startApply(closeAfter, func(ctx context.Context, body string) (string, string) {
		if create || multiDocument(body) {
			previews, err := dryRunAll(a.session, ctx, body)
			if err != nil {
				return "", applyError(err)
			}
			return a.applyDocs(ctx, previewIDs(previews), body)
		}
		if err := applyOne(a.session, ctx, id, body); err != nil {
			return "", applyError(err)
		}
		return appliedNotice([]cluster.Identity{id}), ""
	})
}

// startApply runs apply on the editor's text off the UI thread. Text that
// is not YAML stops first, with the line it fails at marked. apply returns
// the success notice or the failure, which stays in the editor. Success
// closes the editor when closeAfter is set (the next frame does it and reloads
// the list); otherwise the applied text becomes the saved one.
func (a *App) startApply(closeAfter bool, apply func(ctx context.Context, body string) (notice, failure string)) {
	screen := a.yaml
	body, ok := a.screenText(screen)
	if !ok {
		return
	}
	owner := a.active
	a.mu.Lock()
	if screen.Applying {
		a.mu.Unlock()
		return
	}
	st := screen.State
	screen.Saved = ""
	if msg, line, col := yamlSyntaxError(body); msg != "" {
		screen.Err, screen.ErrLine, screen.ErrColumn = msg, line, col
		a.mu.Unlock()
		markErrorLine(st, line, msg)
		a.invalidate()
		return
	}
	screen.Applying = true
	screen.Err, screen.ErrLine, screen.ErrColumn = "", 0, 0
	a.mu.Unlock()
	markErrorLine(st, 0, "")
	a.invalidate()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		notice, failure := apply(ctx, body)
		a.mu.Lock()
		defer a.mu.Unlock()
		b := a.bodies[owner]
		if b == nil || b.yaml != screen {
			return
		}
		screen.Applying = false
		switch {
		case failure != "":
			screen.Err = failure
		case closeAfter:
			screen.Done = true
		default:
			screen.Saved = notice
			screen.Loaded = body
			screen.Diff, screen.Previews, screen.Confirm = nil, nil, YAMLConfirm{}
			if st.Buffer.String() == body {
				st.Buffer.MarkSaved()
			}
		}
		a.invalidate()
	}()
}

// applyDocs applies the documents of body to ids, in order. A body that
// fails part-way says how many documents were applied.
func (a *App) applyDocs(ctx context.Context, ids []cluster.Identity, body string) (notice, failure string) {
	n, err := applyAll(a.session, ctx, ids, body)
	if err != nil {
		msg := applyError(err)
		if n > 0 {
			msg = fmt.Sprintf("Applied %d of %d documents. %s", n, len(ids), msg)
		}
		return "", msg
	}
	return appliedNotice(ids), ""
}

func previewIDs(previews []cluster.ApplyPreview) []cluster.Identity {
	ids := make([]cluster.Identity, len(previews))
	for i, p := range previews {
		ids[i] = p.Identity
	}
	return ids
}

// appliedNotice says what a save applied: "Applied ConfigMap/demo", or
// how many objects for several.
func appliedNotice(ids []cluster.Identity) string {
	if len(ids) == 1 {
		return "Applied " + ids[0].Kind + "/" + ids[0].Name
	}
	return fmt.Sprintf("Applied %d objects", len(ids))
}

// revertYAML puts back the text the editor loaded or last saved, as one
// edit Undo takes back.
func (a *App) revertYAML() {
	screen := a.yaml
	if screen == nil {
		return
	}
	a.mu.Lock()
	st, loaded := screen.State, screen.Loaded
	screen.Err, screen.ErrLine, screen.ErrColumn, screen.Saved = "", 0, 0, ""
	a.mu.Unlock()
	if st == nil || st.Buffer == nil {
		return
	}
	st.Buffer.Set(loaded)
	markErrorLine(st, 0, "")
	a.invalidate()
}

// yamlErrorAt reads where a YAML parser's error is: "yaml: line 4: …" or
// "yaml: line 4, column 2: …".
var yamlErrorAt = regexp.MustCompile(`yaml: line (\d+)(?:, column (\d+))?: (.*)`)

// yamlSyntaxError is the first document of body that is not YAML: its
// reason, and its line and column in body (from 1, 0 when unknown).
func yamlSyntaxError(body string) (msg string, line, col int) {
	lines := strings.Split(body, "\n")
	from := 0
	for i := 0; i <= len(lines); i++ {
		if i < len(lines) && strings.TrimRight(lines[i], " \t\r") != "---" {
			continue
		}
		doc := strings.Join(lines[from:i], "\n")
		first := from
		from = i + 1
		if strings.TrimSpace(doc) == "" {
			continue
		}
		var v any
		err := yaml.Unmarshal([]byte(doc), &v)
		if err == nil {
			continue
		}
		m := yamlErrorAt.FindStringSubmatch(err.Error())
		if m == nil {
			return "Invalid YAML: " + err.Error(), 0, 0
		}
		line, _ = strconv.Atoi(m[1])
		if m[2] != "" {
			col, _ = strconv.Atoi(m[2])
		}
		return "Invalid YAML: " + m[3], first + line, col
	}
	return "", 0, 0
}

// markErrorLine underlines line (from 1) of the editor as an error with
// msg; 0 clears the mark.
func markErrorLine(st *editor.State, line int, msg string) {
	if st == nil || st.Buffer == nil {
		return
	}
	if line <= 0 || line > st.Buffer.LineCount() {
		st.SetDiagnostics(st.Buffer.Version(), nil)
		return
	}
	start := st.Buffer.Offset(editor.Pos{Line: line - 1})
	end := start + len(st.Buffer.Line(line-1))
	st.SetDiagnostics(st.Buffer.Version(), []editor.Diagnostic{{Start: start, End: end, Severity: editor.SeverityError, Message: msg}})
}

// screenText is the editor text of a screen that may be dry-run or
// applied: loaded, and not a masked Secret.
func (a *App) screenText(screen *yamlScreen) (string, bool) {
	if screen == nil || a.masked(screen) {
		return "", false
	}
	a.mu.Lock()
	st := screen.State
	a.mu.Unlock()
	if st == nil || st.Buffer == nil {
		return "", false
	}
	return st.Buffer.String(), true
}

// applyError explains a failed dry run or apply. A conflict or a body that
// names another object reads as "Conflict / ownership"; anything else goes
// through publicError.
func applyError(err error) string {
	switch {
	case err == nil:
		return ""
	case apierrors.IsConflict(err):
		return conflictMessage
	case identityMismatch(err):
		return identityMessage
	default:
		return publicError(err)
	}
}

func identityMismatch(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "does not match") || strings.Contains(msg, "were confirmed")
}

var hpaGVR = schema.GroupVersionResource{Group: "autoscaling", Version: "v2", Resource: "horizontalpodautoscalers"}

// hpaWarning warns when an autoscaler targets the object: applying
// spec.replicas takes the field from it. A failed lookup warns nothing.
func (a *App) hpaWarning(ctx context.Context, id cluster.Identity) string {
	switch id.Kind {
	case "Deployment", "StatefulSet", "ReplicaSet":
	default:
		return ""
	}
	table, err := a.session.ListTable(ctx, hpaGVR, id.Namespace)
	if err != nil {
		return ""
	}
	if name := hpaTarget(table, id.Kind, id.Name); name != "" {
		return "HorizontalPodAutoscaler " + name + " scales this " + id.Kind + "; applying spec.replicas takes that field from it."
	}
	return ""
}

// hpaTarget is the autoscaler whose Reference column names kind/name.
func hpaTarget(table *cluster.ResourceTable, kind, name string) string {
	col := -1
	for i, c := range table.Columns {
		if c.Name == "Reference" {
			col = i
		}
	}
	if col < 0 {
		return ""
	}
	want := kind + "/" + name
	for _, row := range table.Rows {
		if col < len(row.Cells) && row.Cells[col] == want {
			return row.Name
		}
	}
	return ""
}

func maskSecretYAML(body string) string {
	var b strings.Builder
	mask := false
	for _, line := range strings.Split(body, "\n") {
		trim := strings.TrimSpace(line)
		if trim == "data:" || trim == "stringData:" {
			mask = true
			b.WriteString(line)
			b.WriteByte('\n')
			continue
		}
		if mask && strings.HasPrefix(line, " ") && strings.Contains(line, ":") {
			key, _, _ := strings.Cut(line, ":")
			b.WriteString(key)
			b.WriteString(": \"***\"\n")
			continue
		}
		if mask && !strings.HasPrefix(line, " ") && trim != "" {
			mask = false
		}
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return b.String()
}

// YAMLConfirm is the apply dialog. Cancel does not call Apply. Confirm uses
// the identity captured when the dialog opened.
type YAMLConfirm struct {
	Open      bool
	Identity  cluster.Identity
	Body      string
	Live      string
	Predicted string
}

// OpenYAML captures the dry-run preview. Later selection changes do not retarget it.
func OpenYAML(preview *cluster.ApplyPreview, body string) YAMLConfirm {
	if preview == nil {
		return YAMLConfirm{Open: true, Body: body}
	}
	return YAMLConfirm{
		Open:      true,
		Identity:  preview.Identity,
		Body:      body,
		Live:      preview.Live,
		Predicted: preview.Predicted,
	}
}

// ConfirmYAML calls apply only when the dialog is confirmed.
func ConfirmYAML(dialog YAMLConfirm, confirmed bool, apply func(cluster.Identity, string) error) error {
	if !confirmed || !dialog.Open {
		return nil
	}
	return apply(dialog.Identity, dialog.Body)
}
