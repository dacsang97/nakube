package logs

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func draw(page Page) *ui.Tester {
	page.List = &ui.ListState{}
	return ui.NewTester(func(c *ui.Context) { Draw(c, c.Theme(), page) }, 1000, 500)
}

func numbered(n int) []Line {
	out := make([]Line, n)
	for i := range out {
		out[i] = Line{Pod: "p", Text: fmt.Sprintf("L%04d.", i)}
	}
	return out
}

// TestFollowKeepsNewestLineInView pins the auto-scroll: the table opens on
// the newest line, stays on it as lines come while Follow is on, stays put
// while it is off, and jumps back to the newest line when it is on again.
func TestFollowKeepsNewestLineInView(t *testing.T) {
	follow := true
	list := &ui.ListState{}
	lines := numbered(200)
	tt := ui.NewTester(func(c *ui.Context) {
		Draw(c, c.Theme(), Page{Pod: "p", Filter: new(string), Follow: &follow, List: list, Lines: lines})
	}, 1000, 500)
	if !tt.HasText("L0199.") || tt.HasText("L0000.") {
		t.Fatalf("did not open on the newest line: %v", tt.Texts())
	}
	lines = numbered(260)
	tt.Frame()
	if !tt.HasText("L0259.") {
		t.Fatalf("follow lost the newest line: %v", tt.Texts())
	}
	if err := tt.Click("Follow on"); err != nil {
		t.Fatal(err)
	}
	lines = numbered(300)
	tt.Frame()
	if follow || tt.HasText("L0299.") || !tt.HasText("L0259.") {
		t.Fatalf("follow off still moved to new lines (follow=%v): %v", follow, tt.Texts())
	}
	if err := tt.Click("Follow off"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !follow || !tt.HasText("L0299.") {
		t.Fatalf("follow on did not jump to the newest line: %v", tt.Texts())
	}
}

func TestNilCallbacksHideOptions(t *testing.T) {
	tt := draw(Page{Pod: "p", Filter: new(string), Follow: new(bool)})
	for _, hidden := range []string{"Previous", "Timestamps", "Copy all", "Save", "Since"} {
		if tt.HasText(hidden+" off") || tt.HasText(hidden) {
			t.Errorf("%q drawn without a callback: %v", hidden, tt.Texts())
		}
	}
	if !tt.HasText("Follow off") {
		t.Fatalf("follow toggle changed: %v", tt.Texts())
	}
}

func TestOptionTogglesFlipStateAndCallBack(t *testing.T) {
	prev, stamps := false, true
	var gotPrev, gotStamps []bool
	var gotSince []int64
	copied, saved := 0, 0
	page := Page{
		Filter: new(string), Previous: &prev, Timestamps: &stamps, Since: 300,
		OnPrevious:   func(v bool) { gotPrev = append(gotPrev, v) },
		OnTimestamps: func(v bool) { gotStamps = append(gotStamps, v) },
		OnSince:      func(v int64) { gotSince = append(gotSince, v) },
		OnCopyAll:    func() { copied++ },
		OnSave:       func() { saved++ },
	}
	tt := draw(page)
	for _, want := range []string{"Previous off", "Timestamps on", "Copy all", "Save"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in %v", want, tt.Texts())
		}
	}
	if err := tt.Click("1h"); err != nil {
		t.Fatal(err)
	}
	if len(gotSince) != 1 || gotSince[0] != 3600 {
		t.Fatalf("since callbacks = %v, want [3600]", gotSince)
	}
	for _, name := range []string{"Previous off", "Timestamps on", "Copy all", "Save"} {
		if err := tt.Click(name); err != nil {
			t.Fatal(err)
		}
	}
	if !prev || stamps || len(gotPrev) != 1 || !gotPrev[0] || len(gotStamps) != 1 || gotStamps[0] {
		t.Fatalf("toggle state prev=%v stamps=%v callbacks %v %v", prev, stamps, gotPrev, gotStamps)
	}
	if copied != 1 || saved != 1 {
		t.Fatalf("copy %d save %d", copied, saved)
	}
}

func TestContainerChooserSwitchesContainer(t *testing.T) {
	var chosen []string
	page := Page{
		Pod: "p", Filter: new(string), Follow: new(bool),
		Containers: []string{"app", "sidecar"}, Container: "app", OnContainer: func(n string) { chosen = append(chosen, n) },
		Lines: []Line{{Pod: "p", Text: "app-line"}},
	}
	tt := draw(page)
	if !tt.HasText("app-line") || !tt.HasText("sidecar") {
		t.Fatalf("lines or chooser missing: %v", tt.Texts())
	}
	if err := tt.Click("sidecar"); err != nil {
		t.Fatal(err)
	}
	if len(chosen) != 1 || chosen[0] != "sidecar" {
		t.Fatalf("chosen = %v", chosen)
	}
}

func TestChosenContainerShowsLinesAndSkipsReclick(t *testing.T) {
	var chosen []string
	page := Page{
		Pod: "p", Filter: new(string), Follow: new(bool),
		Containers: []string{"app", "sidecar"}, Container: "app", OnContainer: func(n string) { chosen = append(chosen, n) },
		Lines: []Line{{Pod: "p", Text: "hello-line"}},
	}
	tt := draw(page)
	if !tt.HasText("hello-line") || !tt.HasText("app") {
		t.Fatalf("texts = %v", tt.Texts())
	}
	if err := tt.Click("app"); err != nil {
		t.Fatal(err)
	}
	if len(chosen) != 0 {
		t.Fatalf("re-clicking the chosen container restarted the stream: %v", chosen)
	}
}

// TestSourceLabelKeepsDistinguishingTail pins that two pods of one
// ReplicaSet, which differ only at the end, stay apart in the pod column.
func TestSourceLabelKeepsDistinguishingTail(t *testing.T) {
	a := SourceLabel("demo-web-5d46484d7c-hmhcm/logger")
	b := SourceLabel("demo-web-5d46484d7c-mdqt7/logger")
	if a == b || !strings.HasSuffix(a, "hmhcm/logger") || !strings.HasSuffix(b, "mdqt7/logger") || !strings.HasPrefix(a, "…") {
		t.Fatalf("labels %q and %q", a, b)
	}
	const longContainer = "long-shared-container-name-for-every-replica"
	a = SourceLabel("demo-web-5d46484d7c-hmhcm/" + longContainer)
	b = SourceLabel("demo-web-5d46484d7c-mdqt7/" + longContainer)
	if a == b || !strings.Contains(a, "hmhcm/") || !strings.Contains(b, "mdqt7/") || !strings.HasSuffix(a, "…") {
		t.Fatalf("a long container hid the pod suffix: %q and %q", a, b)
	}
	if got := SourceLabel("web-0/app"); got != "web-0/app" {
		t.Fatalf("short source cut: %q", got)
	}
}

// TestColumnsFollowThePage pins that one pod's stream has no pod column,
// a fan-out has one showing the source's distinguishing tail, and the time
// column shows only with timestamps.
func TestColumnsFollowThePage(t *testing.T) {
	line := Line{Pod: "demo-web-5d46484d7c-hmhcm/web", Color: ui.Hex("#059669"), Time: "09:26:54", Text: "ready"}
	single := draw(Page{Pod: "p", Filter: new(string), Follow: new(bool), Lines: []Line{line}})
	if texts := single.Texts(); slices.Contains(texts, "Pod") || slices.Contains(texts, "09:26:54") {
		t.Fatalf("single-pod view shows pod or time columns: %v", texts)
	}
	fan := draw(Page{Pod: "p", Filter: new(string), Follow: new(bool), Lines: []Line{line}, ShowPod: true, ShowTime: true})
	texts := fan.Texts()
	if !slices.Contains(texts, "Pod") || !slices.Contains(texts, "Time") || !slices.Contains(texts, "09:26:54") || !slices.Contains(texts, SourceLabel(line.Pod)) {
		t.Fatalf("fan-out columns missing: %v", texts)
	}
}

// TestStreamErrorAndNoticeDrawInTheView pins that the stream's failure and
// a passing notice draw inside the logs view.
func TestStreamErrorAndNoticeDrawInTheView(t *testing.T) {
	tt := draw(Page{Filter: new(string), Follow: new(bool), Err: "previous terminated container not found", Notice: "Copied 3 lines"})
	for _, want := range []string{"Stream error", "previous terminated container not found", "Copied 3 lines"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q: %v", want, tt.Texts())
		}
	}
}

// TestToolbarRows pins the toolbar's layout: every control on one row in a
// 900px panel, on no more than two at 600px, and reachable at 320px.
func TestToolbarRows(t *testing.T) {
	stamps, prev := false, false
	page := Page{
		Pod: "demo-web-5d46484d7c-hmhcm", Filter: new(string), Follow: new(bool), List: &ui.ListState{},
		Containers: []string{"web", "logger"}, Container: "web", OnContainer: func(string) {},
		Previous: &prev, Timestamps: &stamps,
		OnPrevious: func(bool) {}, OnTimestamps: func(bool) {}, OnSince: func(int64) {}, OnCopyAll: func() {}, OnSave: func() {},
		Lines: []Line{{Pod: "p", Text: "x"}},
	}
	controls := []string{"Back", "Container: web", "Follow off", "Previous off", "Timestamps off", "Since", "Filter", "Copy all", "Save"}
	rows := func(width int) int {
		p := page
		p.List = &ui.ListState{}
		tt := ui.NewTester(func(c *ui.Context) { Draw(c, c.Theme(), p) }, width, 400)
		var ys []float32
		for _, name := range controls {
			r, ok := tt.Find(name)
			if !ok {
				t.Fatalf("no %q at %dpx: %v", name, width, tt.Texts())
			}
			if r.X+r.W > float32(width)+0.5 {
				t.Fatalf("%q ends at %v past %dpx", name, r.X+r.W, width)
			}
			ys = append(ys, r.Y+r.H/2)
		}
		slices.Sort(ys)
		n := 1
		for i := 1; i < len(ys); i++ {
			if ys[i]-ys[i-1] > 14 {
				n++
			}
		}
		return n
	}
	if n := rows(900); n != 1 {
		t.Fatalf("toolbar takes %d rows at 900px, want 1", n)
	}
	if n := rows(600); n > 2 {
		t.Fatalf("toolbar takes %d rows at 600px, want at most 2", n)
	}
	rows(320)
}
