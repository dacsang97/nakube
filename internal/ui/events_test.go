package ui

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestEventListEmptySaysNoEventsFound(t *testing.T) {
	tt := ui.NewTester(func(c *ui.Context) {
		EventList(c, c.Theme(), nil, DensityNarrow)
	}, 600, 400)
	if !tt.HasText("Events") || !tt.HasText("No events found") {
		t.Fatalf("empty list = %v", tt.Texts())
	}
}

func TestEventListRowsAndFallbacks(t *testing.T) {
	rows := []EventRow{
		{Time: "5m", Type: "Warning", Reason: "BackOff", Object: "pod/a", Message: "restarting"},
		{Type: "Normal", Message: "pulled"},
	}
	tt := ui.NewTester(func(c *ui.Context) {
		EventList(c, c.Theme(), rows, DensityMedium)
	}, 800, 400)
	for _, want := range []string{"Events", "5m", "BackOff", "pod/a: restarting", "pulled", "—"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %v", want, tt.Texts())
		}
	}
}

func TestEventSummary(t *testing.T) {
	cases := []struct {
		row  EventRow
		want string
	}{
		{EventRow{Object: "o", Message: "m"}, "o: m"},
		{EventRow{Object: "o"}, "o"},
		{EventRow{Message: "m"}, "m"},
		{EventRow{}, ""},
	}
	for _, tc := range cases {
		if got := eventSummary(tc.row); got != tc.want {
			t.Errorf("%+v = %q, want %q", tc.row, got, tc.want)
		}
	}
}
