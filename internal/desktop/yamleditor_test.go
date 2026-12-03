package desktop

import (
	"context"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/dacsang97/nakube/internal/cluster"
	"github.com/dacsang97/nakube/internal/views/manifest"
)

// editedEditor opens demoConfigMap in an editor tab under a list tab,
// edits it, and draws the whole window. applied counts applyOne calls.
func editedEditor(t *testing.T) (a *App, tt *ui.Tester, screen *yamlScreen, parent, editorTab string, applied *atomic.Int32) {
	t.Helper()
	swapYAMLCalls(t)
	applied = &atomic.Int32{}
	applyOne = func(_ *cluster.Session, _ context.Context, id cluster.Identity, body string) error {
		if id != demoID || !strings.Contains(body, "k: edited") {
			t.Errorf("applied %+v %q", id, body)
		}
		applied.Add(1)
		return nil
	}
	a = isolatedApp(t)
	screen = &yamlScreen{Identity: demoID, State: newYAMLState(demoConfigMap), Loaded: demoConfigMap}
	parent, editorTab = yamlEditor(t, a, screen)
	screen.State.Buffer.Set(strings.Replace(demoConfigMap, "k: v", "k: edited", 1))
	tt = ui.NewTester(a.view, 1280, 800)
	return a, tt, screen, parent, editorTab, applied
}

func hasTextPrefix(tt *ui.Tester, prefix string) bool {
	return slices.ContainsFunc(tt.Texts(), func(s string) bool { return strings.HasPrefix(s, prefix) })
}

func TestEditorToolbarDirtyMarkAndShortcutSave(t *testing.T) {
	a, tt, screen, _, editorTab, applied := editedEditor(t)
	for _, want := range []string{"Save", "Save & close", "Revert", "Find", "Editing", "ConfigMap", "demo", "in namespace", "ns", manifest.UnsavedNotice} {
		mustFind(t, tt, want)
	}
	if !slices.Contains(tt.Texts(), dirtyMark+"editor") {
		t.Fatalf("no dirty mark in the tab title: %v", tt.Texts())
	}

	tt.Key(ui.Cmd, ui.KeyS)
	waitFor(t, a, "save", func() bool { return !screen.Applying && screen.Saved != "" })
	tt.Frame()
	if applied.Load() != 1 {
		t.Fatalf("⌘S applied %d times", applied.Load())
	}
	if !tt.HasText("Applied ConfigMap/demo") {
		t.Fatalf("no success notice: %v", tt.Texts())
	}
	if hasTextPrefix(tt, dirtyMark) || tt.HasText(manifest.UnsavedNotice) || screen.edited() {
		t.Fatalf("still dirty after saving: %v", tt.Texts())
	}
	if a.active != editorTab || a.tabs.tab(editorTab) == nil {
		t.Fatal("Save closed the editor; only Save & close does")
	}
}

func TestEditorRevertRestoresLoadedText(t *testing.T) {
	_, tt, screen, _, _, applied := editedEditor(t)
	if err := tt.Click("Revert"); err != nil {
		t.Fatal(err)
	}
	if got := screen.State.Buffer.String(); got != demoConfigMap {
		t.Fatalf("revert left %q", got)
	}
	if screen.edited() || hasTextPrefix(tt, dirtyMark) {
		t.Fatalf("reverted editor still dirty: %v", tt.Texts())
	}
	if applied.Load() != 0 {
		t.Fatal("Revert applied")
	}
}

func TestClosingDirtyEditorAsksSaveDiscardCancel(t *testing.T) {
	t.Run("cancel keeps editing", func(t *testing.T) {
		a, tt, screen, _, editorTab, applied := editedEditor(t)
		if err := tt.Click("Close editor"); err != nil {
			t.Fatal(err)
		}
		mustFind(t, tt, "Save changes before closing?")
		if err := tt.Click("Keep editing"); err != nil {
			t.Fatal(err)
		}
		if tt.HasText("Save changes before closing?") || a.tabs.tab(editorTab) == nil || !screen.edited() || applied.Load() != 0 {
			t.Fatalf("cancel: tab=%v edited=%v applied=%d texts=%v", a.tabs.tab(editorTab) != nil, screen.edited(), applied.Load(), tt.Texts())
		}
	})
	t.Run("discard closes without applying", func(t *testing.T) {
		a, tt, _, parent, editorTab, applied := editedEditor(t)
		// Closing from the tab strip (×, its menu, ⌘W) asks too.
		a.requestClose(editorTab)
		tt.Frame()
		if err := tt.Click("Discard changes"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.tabs.tab(editorTab) != nil || a.active != parent || applied.Load() != 0 {
			t.Fatalf("discard: tab open=%v active=%s applied=%d", a.tabs.tab(editorTab) != nil, a.active, applied.Load())
		}
	})
	t.Run("save applies then closes", func(t *testing.T) {
		a, tt, screen, parent, editorTab, applied := editedEditor(t)
		// The tab strip's × asks as well.
		if err := tt.Click("×"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if err := tt.Click("Save and close"); err != nil {
			t.Fatalf("%v: %v", err, tt.Texts())
		}
		waitFor(t, a, "save and close", func() bool { return screen.Done })
		tt.Frame()
		if applied.Load() != 1 || a.tabs.tab(editorTab) != nil || a.active != parent {
			t.Fatalf("save: applied=%d tab open=%v active=%s", applied.Load(), a.tabs.tab(editorTab) != nil, a.active)
		}
	})
}

func TestCleanEditorClosesWithoutAsking(t *testing.T) {
	a, tt, screen, parent, editorTab, _ := editedEditor(t)
	screen.State.Buffer.Set(demoConfigMap)
	tt.Frame()
	if err := tt.Click("Close editor"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("Save changes before closing?") || a.tabs.tab(editorTab) != nil || a.active != parent {
		t.Fatalf("a clean editor asked or stayed: %v", tt.Texts())
	}
}

func TestSaveStopsAtYAMLSyntaxErrorWithItsLine(t *testing.T) {
	a, tt, screen, _, _, applied := editedEditor(t)
	screen.State.Buffer.Set("apiVersion: v1\nkind: ConfigMap\n---\nmetadata:\n  name: demo\n bad: [\n")
	a.saveYAML(false)
	tt.Frame()
	if applied.Load() != 0 || screen.Applying {
		t.Fatal("invalid YAML reached the cluster")
	}
	if screen.ErrLine < 4 || !strings.HasPrefix(screen.Err, "Invalid YAML") {
		t.Fatalf("err %q at line %d", screen.Err, screen.ErrLine)
	}
	if !hasTextPrefix(tt, "Line ") {
		t.Fatalf("status bar does not say where: %v", tt.Texts())
	}
	mustFind(t, tt, "Go to line "+itoa(screen.ErrLine))
}

func TestReadOnlyEditorHidesSave(t *testing.T) {
	swapYAMLCalls(t)
	var applied atomic.Int32
	applyOne = func(*cluster.Session, context.Context, cluster.Identity, string) error {
		applied.Add(1)
		return nil
	}
	a := isolatedApp(t)
	id := demoID
	id.GVR = schema.GroupVersionResource{Version: "v1", Resource: "configmaps"}
	check, _ := actionCheck(listRow{Identity: id}, "edit")
	a.verbAccess = map[cluster.AccessCheck]bool{check: false}
	screen := &yamlScreen{Identity: id, State: newYAMLState(demoConfigMap), Loaded: demoConfigMap}
	yamlEditor(t, a, screen)
	tt := ui.NewTester(a.view, 1280, 800)
	mustFind(t, tt, "Read-only")
	for _, gone := range []string{"Save", "Save & close", "Dry-run"} {
		if _, ok := tt.Find(gone); ok {
			t.Fatalf("read-only editor offers %q", gone)
		}
	}
	if !screen.State.ReadOnly {
		t.Fatal("the editor itself is editable")
	}
	tt.Key(ui.Cmd, ui.KeyS)
	a.saveYAML(false)
	if applied.Load() != 0 || screen.Applying {
		t.Fatal("a read-only editor applied")
	}
}

func TestReopeningDirtyEditorKeepsEdits(t *testing.T) {
	a, _, screen, parent, editorTab, _ := editedEditor(t)
	a.activate(parent)
	a.openYAML(demoID)
	if a.active != editorTab || a.yaml != screen || !screen.edited() {
		t.Fatalf("reopen replaced the edits: active=%s editor=%s", a.active, editorTab)
	}
}

func TestCreateEditorUsesTheSameToolbar(t *testing.T) {
	a := isolatedApp(t)
	a.showScreen("configmaps", false)
	a.OpenCreate()
	tt := ui.NewTester(a.view, 1280, 800)
	for _, want := range []string{"Save", "Save & close", "Revert", "Find", "Dry-run", "New resource", "Template"} {
		mustFind(t, tt, want)
	}
}

// Closing an editor tab shows the list it came from, not the editor.
func TestClosedEditorLeavesTheListInFront(t *testing.T) {
	a, tt, screen, parent, _, _ := editedEditor(t)
	screen.State.Buffer.Set(demoConfigMap)
	if err := tt.Click("Close editor"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.active != parent || a.mode != "" || a.yaml != nil {
		t.Fatalf("after close: active=%s mode=%q yaml=%v", a.active, a.mode, a.yaml != nil)
	}
	if _, ok := tt.Find("Save"); ok {
		t.Fatalf("the list tab still shows the editor: %v", tt.Texts())
	}
}
