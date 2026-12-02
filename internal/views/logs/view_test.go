package logs

import (
	"fmt"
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
	if !tt.HasText("hello-line") || !tt.HasText("● app") {
		t.Fatalf("texts = %v", tt.Texts())
	}
	if err := tt.Click("● app"); err != nil {
		t.Fatal(err)
	}
	if len(chosen) != 0 {
		t.Fatalf("re-clicking the chosen container restarted the stream: %v", chosen)
	}
}
