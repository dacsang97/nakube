package desktop

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"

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
// created body; Applying is true while a confirmed apply runs off the UI
// thread, and Done once it succeeded (the next frame closes the editor).
// Loaded is the text the editor started from, to tell unsaved edits.
type yamlScreen struct {
	Identity cluster.Identity
	State    *editor.State
	Diff     *editor.DiffState
	Confirm  YAMLConfirm
	Err      string
	Notice   string
	Warnings []string
	Pending  bool
	Create   bool
	Template string
	Previews []cluster.ApplyPreview
	Applying bool
	Done     bool
	Loaded   string
}

func newYAMLState(body string) *editor.State {
	buf := editor.NewBuffer(body)
	buf.SetLanguage(editor.LanguageFor("resource.yaml"))
	return &editor.State{Buffer: buf}
}

// edited reports whether the editor text differs from what it loaded.
func (s *yamlScreen) edited() bool {
	return s.State != nil && s.State.Buffer != nil && s.State.Buffer.String() != s.Loaded
}

// masked is a Secret shown with hidden values: it may not be dry-run or
// applied, or the placeholders would be written as the data.
func (a *App) masked(s *yamlScreen) bool {
	return s != nil && !s.Create && s.Identity.Kind == "Secret" && !a.secretReveal
}

func (a *App) drawYAML(c *ui.Context, t *ui.Theme) {
	page := manifest.Page{OnBack: a.backFromYAML, OnDryRun: a.dryRunYAML}
	screen := a.yaml
	if screen != nil {
		a.mu.Lock()
		done := screen.Done
		page.Err = screen.Err
		page.Kind = screen.Identity.Kind
		page.State = screen.State
		page.Diff = screen.Diff
		page.Pending = screen.Pending
		page.Applying = screen.Applying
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
		}
		page.OnCancel = func() {
			a.mu.Lock()
			screen.Diff = nil
			screen.Previews = nil
			a.mu.Unlock()
		}
		page.OnConfirm = a.applyYAMLAsync
	}
	manifest.Draw(c, t, page)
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

func (a *App) openYAML(id cluster.Identity) {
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
// List headers and the tab bar call it.
func (a *App) OpenCreate() {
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

// applyYAMLAsync writes the confirmed body off the UI thread. A failure
// keeps the editor open with the reason; success marks the screen Done, and
// the next frame closes it and reloads the list. A multi-document body
// that fails part-way says how many documents were applied.
func (a *App) applyYAMLAsync() {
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
	screen.Applying = true
	screen.Err = ""
	dialog := screen.Confirm
	previews := append([]cluster.ApplyPreview(nil), screen.Previews...)
	a.mu.Unlock()
	dialog.Body = body
	a.invalidate()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		var msg string
		if len(previews) > 0 {
			ids := make([]cluster.Identity, len(previews))
			for i, p := range previews {
				ids[i] = p.Identity
			}
			n, err := applyAll(a.session, ctx, ids, body)
			if err != nil {
				msg = applyError(err)
				if n > 0 {
					msg = fmt.Sprintf("Applied %d of %d documents. %s", n, len(ids), msg)
				}
			}
		} else if err := ConfirmYAML(dialog, true, func(id cluster.Identity, b string) error {
			return applyOne(a.session, ctx, id, b)
		}); err != nil {
			msg = applyError(err)
		}
		a.mu.Lock()
		b := a.bodies[owner]
		if b == nil || b.yaml != screen {
			a.mu.Unlock()
			return
		}
		screen.Applying = false
		if msg != "" {
			screen.Err = msg
		} else {
			screen.Done = true
		}
		a.mu.Unlock()
		a.invalidate()
	}()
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
