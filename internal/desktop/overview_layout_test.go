package desktop

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// The Overview chooses its layout from the room the page has, which the
// sidebar and the rail take from the window.
func TestOverviewLayout(t *testing.T) {
	for _, tc := range []struct {
		width int
		wide  bool
	}{{800, false}, {1568, true}} {
		a := isolatedApp(t)
		a.current = "dev"
		a.router.Push("/overview")
		tt := ui.NewTester(a.view, tc.width, 900)
		tt.Frame()
		trend, ok1 := tt.Find("Usage panel")
		capacity, ok2 := tt.Find("Capacity panel")
		if !ok1 || !ok2 {
			t.Fatalf("%d: panels missing in %v", tc.width, tt.Texts())
		}
		side := trend.Y == capacity.Y && capacity.X >= trend.X+trend.W
		if side != tc.wide {
			t.Errorf("%d px window: side by side = %v (trend %v, capacity %v)", tc.width, side, trend, capacity)
		}
		if !tc.wide && capacity.Y < trend.Y+trend.H {
			t.Errorf("%d: capacity %v overlaps the chart %v", tc.width, capacity, trend)
		}
		if capacity.X+capacity.W > float32(tc.width) || trend.X < 0 {
			t.Errorf("%d: panels run outside the window: %v %v", tc.width, trend, capacity)
		}
	}
}
