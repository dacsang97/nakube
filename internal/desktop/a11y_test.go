package desktop

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/dacsang97/nakube/internal/cluster"
)

// Assistive technology reads every catalog item as a button with its
// label, and its press opens the item's screen as a click does.
func TestCatalogItemsAreButtonsThatOpenTheirScreen(t *testing.T) {
	a := isolatedApp(t)
	a.current = "dev"
	tt := ui.NewTester(a.view, 1100, 720)
	for _, section := range a.sections() {
		heading := readAX(t, tt).mustNodeIn(t, ui.RoleHeading, strings.ToUpper(section.Title), "Resource catalog")
		if heading.Actions&axPress != 0 {
			t.Fatalf("section title %q is pressable", section.Title)
		}
		for _, item := range section.Items {
			n := readAX(t, tt).mustNodeIn(t, ui.RoleButton, item.Label, "Resource catalog")
			if n.States&axFocusable == 0 {
				t.Fatalf("%q takes no focus", item.Label)
			}
			axActivate(t, tt, n)
			if got := screenID(a.router.Path()); got != item.ID {
				t.Fatalf("pressing %q showed %q, want %q", item.Label, got, item.ID)
			}
			if n := readAX(t, tt).mustNodeIn(t, ui.RoleButton, item.Label, "Resource catalog"); n.Description != "Current page" {
				t.Fatalf("%q, open, reads %q", item.Label, n.Description)
			}
		}
	}
}

// Each settings page is a button "Settings › Theme" whose press shows it.
func TestSettingsPagesAreButtonsThatShowThem(t *testing.T) {
	a := isolatedApp(t)
	a.togglePage("/settings")
	tt := ui.NewTester(a.view, 1100, 720)
	for i := range settingsNav {
		// From the second, so that each press changes the page.
		item := settingsNav[(i+1)%len(settingsNav)]
		name := "Settings › " + item.Label
		axActivate(t, tt, readAX(t, tt).mustNodeIn(t, ui.RoleButton, name, "Settings pages"))
		if got := a.selectedSettingsPage(); got != item.ID {
			t.Fatalf("pressing %q showed %q", name, got)
		}
		if n := readAX(t, tt).mustNodeIn(t, ui.RoleButton, name, "Settings pages"); n.Description != "Current page" {
			t.Fatalf("%q, shown, reads %q", name, n.Description)
		}
	}
}

// Every documented shortcut is listed in Settings › Keyboard Shortcuts.
func TestShortcutsPageListsTheKeyboard(t *testing.T) {
	a := isolatedApp(t)
	a.togglePage("/settings")
	a.settingsPage = "keys"
	tt := ui.NewTester(a.view, 1100, 2000)
	tr := readAX(t, tt)
	for _, s := range shortcutList() {
		if !tt.HasText(s.Action) || !tt.HasText(s.Keys) {
			t.Fatalf("shortcut %q (%s) missing: %v", s.Action, s.Keys, tt.Texts())
		}
		tr.mustNodeIn(t, ui.RoleGroup, s.Action+": "+s.Keys, "Keyboard shortcuts")
	}
}

// The tab strip is a tab list: "Tab: Pods", the front one selected, each
// pressed to the front; its close button is "Close tab Pods".
func TestTabTitlesAreTabsAndCloseButtons(t *testing.T) {
	a := isolatedApp(t)
	a.current = "dev"
	a.showScreen("pods", false)
	a.showScreen("nodes", false)
	tt := ui.NewTester(a.view, 1100, 720)
	tr := readAX(t, tt)
	tr.mustNode(t, ui.RoleTabList, "Tabs")
	var names, chosen []string
	for _, n := range tr.inside(ui.RoleTab, "Tabs") {
		names = append(names, n.Label)
		if n.States&axChecked != 0 {
			chosen = append(chosen, n.Label)
		}
	}
	if !slices.Equal(names, []string{"Tab: Overview", "Tab: Pods", "Tab: Nodes"}) || !slices.Equal(chosen, []string{"Tab: Nodes"}) {
		t.Fatalf("tabs %v, selected %v", names, chosen)
	}
	axActivate(t, tt, tr.mustNodeIn(t, ui.RoleTab, "Tab: Pods", "Tabs"))
	if got := a.tabs.SelectedScreen(); got != "pods" {
		t.Fatalf("pressing Tab: Pods selected %q", got)
	}
	if n := readAX(t, tt).mustNode(t, ui.RoleTab, "Tab: Pods"); n.States&axChecked == 0 {
		t.Fatal("Tab: Pods, in front, is not selected")
	}
	axActivate(t, tt, readAX(t, tt).mustNodeIn(t, ui.RoleButton, "Close tab Nodes", "Tabs"))
	if got := screens(a.tabs); slices.Contains(got, "nodes") {
		t.Fatalf("Close tab Nodes left %v", got)
	}
	if _, ok := readAX(t, tt).node(ui.RoleTab, "Tab: Nodes"); ok {
		t.Fatal("the closed tab is still read")
	}
}

// The drawer's disclosures say whether they are open, its chips read their
// text (described as code), and each property row its value.
func TestDrawerDisclosuresChipsAndRowsReadTheirState(t *testing.T) {
	_, tt := podDetailApp(t, 0, 1568, 882)
	tr := readAX(t, tt)
	labels := tr.mustNodeIn(t, ui.RoleDisclosure, "Toggle Labels", "Resource details")
	if labels.States&axExpanded != 0 || labels.Description != "2 Labels" {
		t.Fatalf("closed Labels: states %b, description %q", labels.States, labels.Description)
	}
	if row := tr.mustNodeIn(t, ui.RoleGroup, "Status row", "Resource details"); row.Value != "Running" {
		t.Fatalf("Status row reads %q", row.Value)
	}
	axActivate(t, tt, labels)
	tr = readAX(t, tt)
	if n := tr.mustNode(t, ui.RoleDisclosure, "Toggle Labels"); n.States&axExpanded == 0 {
		t.Fatal("open Labels reads collapsed")
	}
	if chip := tr.mustNodeIn(t, ui.RoleText, "app=web", "Resource details"); chip.Description != "Code" {
		t.Fatalf("chip described %q", chip.Description)
	}
	for _, n := range tr.Nodes {
		if strings.HasPrefix(n.Label, "Code ") {
			t.Fatalf("a name keeps the Code prefix: %q", n.Label)
		}
	}
}

// The namespace filter is a pop-up button whose value is the selection;
// the contexts are radio buttons, the current one selected; the rail's
// toggle says whether it is expanded.
func TestFilterContextsAndRailReadTheirState(t *testing.T) {
	a := isolatedApp(t)
	a.current = "dev"
	a.contexts = []string{"dev", "prod"}
	a.namespaces["web"] = &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "web"}}
	a.pods["web/api-0"] = &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: "web", Name: "api-0"}}
	a.router.Push("/pods")
	tt := ui.NewTester(a.view, 1100, 720)
	tr := readAX(t, tt)

	filter := tr.mustNode(t, ui.RolePopUpButton, "Namespace filter")
	if filter.Value != "All namespaces" || filter.States&axExpanded != 0 {
		t.Fatalf("filter value %q, states %b", filter.Value, filter.States)
	}
	axActivate(t, tt, filter)
	if n := readAX(t, tt).mustNode(t, ui.RolePopUpButton, "Namespace filter"); n.States&axExpanded == 0 {
		t.Fatal("open filter reads collapsed")
	}
	tt.Key(0, ui.KeyEscape)

	tr = readAX(t, tt)
	if dev := tr.mustNodeIn(t, ui.RoleRadio, "dev", "Contexts"); dev.States&axChecked == 0 {
		t.Fatal("the current context is not selected")
	}
	if prod := tr.mustNodeIn(t, ui.RoleRadio, "prod", "Contexts"); prod.States&axChecked != 0 {
		t.Fatal("another context reads selected")
	}
	rail := tr.mustNode(t, ui.RoleButton, "Expand contexts")
	if rail.States&axExpanded != 0 {
		t.Fatal("the collapsed rail reads expanded")
	}
	axActivate(t, tt, rail)
	if n := readAX(t, tt).mustNode(t, ui.RoleButton, "Collapse contexts"); !a.railExpanded || n.States&axExpanded == 0 {
		t.Fatalf("rail expanded %v, reads %b", a.railExpanded, n.States)
	}
	a.contextSwitching = "prod"
	tr = readAX(t, tt)
	dev := tr.mustNodeIn(t, ui.RoleRadio, "dev", "Contexts")
	prod := tr.mustNodeIn(t, ui.RoleRadio, "prod", "Contexts")
	if dev.States&axChecked == 0 || prod.States&axChecked != 0 || !strings.Contains(prod.Description, "Connecting") {
		t.Fatalf("pending switch replaced the current context or hid its status: dev=%+v prod=%+v", dev, prod)
	}
}

func drawerOpen(tt *ui.Tester) bool {
	_, ok := tt.Find("Resource details")
	return ok
}

// A click on a row that opens the drawer narrows the pane, and the pinned
// Name column moves: the arrows still choose rows and Enter opens them.
func TestArrowsAndEnterAfterClickOpensDrawer(t *testing.T) {
	a, tt := podDetailApp(t, 0, 1100, 720)
	tt.Key(0, ui.KeyEscape)
	if drawerOpen(tt) {
		t.Fatal("Escape left the drawer open")
	}
	if err := tt.Click("db-0"); err != nil {
		t.Fatal(err)
	}
	if got := navIDs(a); !slices.Equal(got, []string{"Pod: db-0"}) || !drawerOpen(tt) {
		t.Fatalf("click: %v", got)
	}
	tt.Key(0, ui.KeyDown)
	if got := navIDs(a); !slices.Equal(got, []string{"Pod: web-abc-1"}) || a.listKey != "prod/web-abc-1" {
		t.Fatalf("Down: drawer %v, row %q", got, a.listKey)
	}
	tt.Key(0, ui.KeyEscape)
	if drawerOpen(tt) {
		t.Fatal("Escape left the drawer open")
	}
	tt.Key(0, ui.KeyEnter)
	if got := navIDs(a); !slices.Equal(got, []string{"Pod: web-abc-1"}) || !drawerOpen(tt) {
		t.Fatalf("Enter: drawer %v open %v", got, drawerOpen(tt))
	}
	tt.Key(0, ui.KeyUp)
	if got := navIDs(a); !slices.Equal(got, []string{"Pod: db-0"}) {
		t.Fatalf("Up: drawer %v", got)
	}
}

// Back (Alt+← or the button) and Close leave the keyboard on the list:
// Enter opens the chosen row again. Alt+← goes back from the drawer and
// from the list, around which, outside macOS, the router takes the key for
// its own Back too (drawerBackKeys).
func TestBackAndCloseKeepTheKeyboardOnTheList(t *testing.T) {
	a, tt := podDetailApp(t, 0, 1568, 882)
	if err := tt.Click("web-abc"); err != nil {
		t.Fatal(err)
	}
	if got := navIDs(a); len(got) != 2 {
		t.Fatalf("link: %v", got)
	}
	tt.Key(ui.Alt, ui.KeyLeft)
	if got := navIDs(a); !slices.Equal(got, []string{"Pod: web-abc-1"}) {
		t.Fatalf("Alt+Left: %v", got)
	}
	for _, from := range []string{"the drawer", "the list"} {
		tt.Key(ui.Alt, ui.KeyLeft)
		if drawerOpen(tt) || len(navIDs(a)) != 0 || a.router.Path() != "/pods" {
			t.Fatalf("Alt+Left from %s: drawer open %v, history %v, page %q", from, drawerOpen(tt), navIDs(a), a.router.Path())
		}
		// The keyboard is on the list, where Enter opens the row again.
		tt.Key(0, ui.KeyEnter)
		if got := navIDs(a); !slices.Equal(got, []string{"Pod: web-abc-1"}) || !drawerOpen(tt) {
			t.Fatalf("Enter after Alt+Left from %s: %v", from, got)
		}
	}
	if err := tt.Click("web-abc"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Back"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Close details"); err != nil {
		t.Fatal(err)
	}
	if drawerOpen(tt) || len(navIDs(a)) != 0 {
		t.Fatalf("Close left %v", navIDs(a))
	}
	tt.Key(0, ui.KeyEnter)
	if got := navIDs(a); !slices.Equal(got, []string{"Pod: web-abc-1"}) || !drawerOpen(tt) {
		t.Fatalf("Enter after Back and Close: %v", got)
	}
}

// The tab shortcuts work wherever the focus is, none too, as at launch.
func TestTabShortcuts(t *testing.T) {
	a := isolatedApp(t)
	a.current = "dev"
	a.showScreen("pods", false)
	a.showScreen("nodes", false)
	tt := ui.NewTester(a.view, 1100, 720)
	for _, step := range []struct {
		key  ui.Key
		want string
	}{{ui.Key1, "overview"}, {ui.Key2, "pods"}, {ui.Key9, "nodes"}, {ui.Key3, "nodes"}} {
		tt.Key(ui.Cmd, step.key)
		if got := a.tabs.SelectedScreen(); got != step.want {
			t.Fatalf("Cmd+%v: %q, want %q", step.key, got, step.want)
		}
	}
	tt.Key(ui.Cmd, ui.KeyW)
	if got := screens(a.tabs); !slices.Equal(got, []string{"overview", "pods"}) {
		t.Fatalf("Cmd+W left %v", got)
	}
	mods := ui.Ctrl | ui.Shift
	if ui.Cmd != ui.Ctrl {
		mods = ui.Cmd | ui.Shift
	}
	tt.Key(mods, ui.KeyE)
	if !a.railExpanded {
		t.Fatal("Cmd+Shift+E left the rail collapsed")
	}
}

// Cmd+W on a YAML editor with changes asks first; Escape keeps editing.
func TestCmdWAsksForDirtyEditorAndEscapeKeepsIt(t *testing.T) {
	a, tt, _, _, editorTab, applied := editedEditor(t)
	tt.Key(ui.Cmd, ui.KeyW)
	mustFind(t, tt, "Save changes before closing?")
	tt.Key(0, ui.KeyEscape)
	if tt.HasText("Save changes before closing?") || a.tabs.tab(editorTab) == nil || applied.Load() != 0 {
		t.Fatalf("Escape: prompt %v, tab open %v", tt.HasText("Save changes before closing?"), a.tabs.tab(editorTab) != nil)
	}
}

// Cmd+P opens the namespace palette, its search focused; Escape closes it.
func TestCmdPOpensNamespacePalette(t *testing.T) {
	a, tt := podsScreen(t, 0)
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Frame()
	if !a.nsPaletteOpen || !tt.Focused("Namespace search") {
		t.Fatalf("palette open %v, focused %v", a.nsPaletteOpen, tt.Focused("Namespace search"))
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.nsPaletteOpen {
		t.Fatal("Escape left the palette open")
	}
}

// Cmd+F, anywhere, and "/" in the table move the keyboard to the list's
// search field.
func TestSearchShortcutsFocusTheListSearch(t *testing.T) {
	a, tt := podsScreen(t, 0)
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("api")
	if a.listQuery != "api" {
		t.Fatalf("typed after Cmd+F: query %q", a.listQuery)
	}
	if err := tt.Click("api-0"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Key(0, ui.KeySlash)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("pg")
	if a.listQuery != "pg" {
		t.Fatalf("typed after /: query %q", a.listQuery)
	}
}

func TestWorkloadInventorySearchShortcuts(t *testing.T) {
	a := isolatedApp(t)
	pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: "shop", Name: "api-0"}}
	a.workloadObjects = map[string]runtime.Object{"Pod/shop/api-0": pod}
	a.pods["shop/api-0"] = pod
	a.showScreen("workloads", false)
	tt := ui.NewTester(a.view, 1440, 900)
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("api")
	if a.listQuery != "api" {
		t.Fatalf("typed after Cmd+F: query %q", a.listQuery)
	}
	if err := tt.Click("api-0"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEscape)
	if drawerOpen(tt) {
		t.Fatal("Escape did not close workload details")
	}
	tt.Key(0, ui.KeySlash)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("shop")
	if a.listQuery != "shop" {
		t.Fatalf("typed after /: query %q", a.listQuery)
	}
}

func TestArgoEscapeRestoresTableFocus(t *testing.T) {
	a := isolatedApp(t)
	a.showScreen("argo-applications", false)
	a.mu.Lock()
	b := a.bodies[a.active]
	b.listGen++ // Ignore the real reload; this test controls the list data.
	b.listLoading = false
	b.argoErr = ""
	b.argoApps = []cluster.ArgoApp{{Namespace: "shop", Name: "demo-app"}}
	a.projectListLocked(b)
	a.row = -1
	a.mu.Unlock()
	tt := ui.NewTester(a.view, 1440, 900)
	if err := tt.Click("demo-app"); err != nil {
		t.Fatal(err)
	}
	for i := 0; ; i++ {
		tr := readAX(t, tt)
		if tr.within(tr.Focus, "Sync revision") {
			break
		}
		if i == 60 {
			t.Fatal("could not focus the Argo details panel")
		}
		tt.Key(0, ui.KeyTab)
	}
	tt.Key(0, ui.KeyEscape)
	if tt.HasText("Close details") {
		t.Fatalf("Escape did not close Argo details (open=%v, row=%d, focusList=%v): %v", a.detailPanelOpen, a.row, a.focusList, tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	if !tt.HasText("Close details") {
		t.Fatal("Enter after Escape did not reopen the selected application")
	}
}

func TestShortcutReferenceIsReachableFromTheRail(t *testing.T) {
	a := isolatedApp(t)
	tt := ui.NewTester(a.view, 1100, 720)
	if err := tt.Click("Keyboard shortcuts"); err != nil {
		t.Fatal(err)
	}
	if a.settingsPage != "keys" || !tt.HasText("Search the list") {
		t.Fatalf("rail shortcut did not open the keyboard reference: %v", tt.Texts())
	}
}

// Tab moves the focus from the sidebar to the list and on to the drawer,
// ringed; the catalog is one stop, whose items ↑ and ↓ move among and
// Enter opens.
func TestTabOrderSidebarListDrawer(t *testing.T) {
	a, tt := podDetailApp(t, 0, 1568, 882)
	region := func() string {
		tr := readAX(t, tt)
		for _, r := range []string{"Resource catalog", "Main content panel", "Resource details"} {
			if tr.within(tr.Focus, r) {
				return r
			}
		}
		return ""
	}
	toCatalog := func() {
		t.Helper()
		for range 100 {
			if region() == "Resource catalog" {
				return
			}
			tt.Key(ui.Shift, ui.KeyTab)
		}
		t.Fatal("Shift+Tab never reached the catalog")
	}
	toCatalog()
	if !focusVisible(t, tt) {
		t.Fatal("the focus from the keyboard shows no ring")
	}
	var seen []string
	for range 60 {
		tt.Key(0, ui.KeyTab)
		r := region()
		if len(seen) == 0 || seen[len(seen)-1] != r {
			seen = append(seen, r)
		}
		if r == "Resource details" {
			break
		}
	}
	if !slices.Equal(seen, []string{"Main content panel", "Resource details"}) {
		t.Fatalf("Tab from the catalog went through %q", seen)
	}

	toCatalog()
	first := readAX(t, tt).Focus
	tt.Key(0, ui.KeyDown)
	if readAX(t, tt).Focus == first || region() != "Resource catalog" {
		t.Fatal("Down did not move to another catalog item")
	}
	tt.Key(0, ui.KeyEnter)
	if got := screenID(a.router.Path()); got == "pods" {
		t.Fatal("Enter on a catalog item left the Pods screen")
	}
}

// Data from a watch reaches assistive technology with the frame its
// invalidation asks for, input or none: mygo describes every frame it
// builds. (A window nothing of which shows builds none until it shows,
// or assistive technology asks, mygo's holdFrame.) The row reads its
// cells in order, the pinned Name first.
func TestWatchedDataReachesTheTreeWithItsFrame(t *testing.T) {
	a := isolatedApp(t)
	a.current = "dev"
	asked := 0
	a.redraw = func() { asked++ }
	a.router.Push("/pods")
	tt := ui.NewTester(a.view, 1100, 720)
	readAX(t, tt)
	a.onWatch(cluster.WatchEvent{Type: "add", Kind: "Pod", Object: &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: "web", Name: "late-0"}}})
	if asked == 0 {
		t.Fatal("a watched pod asked for no frame")
	}
	tr := readAX(t, tt)
	for _, n := range tr.Nodes {
		if (n.Role == ui.RoleRow || n.Role == ui.RoleListItem) && strings.HasPrefix(n.Label, "late-0 ") {
			return
		}
	}
	t.Fatalf("the new pod's row is not read:\n%s", tr)
}
