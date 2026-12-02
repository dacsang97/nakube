package cluster

import "testing"

func TestPodLogOptions(t *testing.T) {
	zero := podLogOptions(LogOptions{Container: "app"})
	if zero.Container != "app" || zero.TailLines != nil || zero.SinceSeconds != nil || zero.Follow || zero.Previous || zero.Timestamps {
		t.Fatalf("zero options = %+v", zero)
	}
	full := podLogOptions(LogOptions{Container: "app", Follow: true, Previous: true, Timestamps: true, TailLines: 200, SinceSeconds: 600})
	if !full.Follow || !full.Previous || !full.Timestamps {
		t.Fatalf("flags = %+v", full)
	}
	if full.TailLines == nil || *full.TailLines != 200 || full.SinceSeconds == nil || *full.SinceSeconds != 600 {
		t.Fatalf("tail/since = %v/%v", full.TailLines, full.SinceSeconds)
	}
	if neg := podLogOptions(LogOptions{TailLines: -1, SinceSeconds: -5}); neg.TailLines != nil || neg.SinceSeconds != nil {
		t.Fatalf("negative values were sent: %+v", neg)
	}
}
