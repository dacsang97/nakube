package desktop

import (
	"errors"
	"slices"
	"testing"

	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/dacsang97/nakube/internal/cluster"
	"github.com/dacsang97/nakube/internal/views/resource"
)

// actionKinds covers every kind with its own action list plus the default.
var actionKinds = []string{"Pod", "Deployment", "StatefulSet", "ReplicaSet", "DaemonSet", "CronJob", "Job", "Node", "Service", "Application", "Release", "Forward", "ConfigMap", "Event"}

func TestEveryActionHasALabelAndABranch(t *testing.T) {
	a := isolatedApp(t)
	for _, kind := range actionKinds {
		for _, action := range resource.Actions(kind) {
			if _, ok := resource.Label(action); !ok {
				t.Errorf("%s action %q has no label", kind, action)
			}
			if _, direct := directActions[action]; direct {
				continue
			}
			// No context is open, so every branch fails fast; only a
			// missing branch reports errUnknownAction.
			err := a.runConfirmed(Confirm{Kind: kind, Namespace: "ns", Name: "x", Action: action, GVR: schema.GroupVersionResource{Version: "v1", Resource: "pods"}})
			if errors.Is(err, errUnknownAction) {
				t.Errorf("%s action %q has no runConfirmed branch", kind, action)
			}
		}
	}
	if resource.Actions("") != nil {
		t.Fatal("summary rows offer actions")
	}
}

func TestKindsGetTheirLensActions(t *testing.T) {
	// One order for every kind: look, change in the cluster, edit, destroy.
	cases := map[string][]string{
		"Node":        {"cordon", "uncordon", "drain", "yaml"},
		"CronJob":     {"logs", "trigger", "suspend", "resume", "yaml", "delete"},
		"Job":         {"logs", "yaml", "delete"},
		"Pod":         {"logs", "exec", "forward", "yaml", "evict", "delete"},
		"Deployment":  {"logs", "scale", "restart", "yaml", "delete"},
		"Application": {"sync", "rollback", "yaml", "delete"},
		"ConfigMap":   {"yaml", "delete"},
		"Release":     {"upgrade", "uninstall"},
	}
	for kind, want := range cases {
		if got := resource.Actions(kind); !slices.Equal(got, want) {
			t.Errorf("%s actions = %v, want %v", kind, got, want)
		}
	}
	// Like Lens, no kind offers describe or force delete.
	for _, kind := range []string{"Pod", "Deployment", "StatefulSet", "DaemonSet", "ConfigMap", "Service", "Node", "CronJob", "Application"} {
		for _, gone := range []string{"describe", "force-delete"} {
			if slices.Contains(resource.Actions(kind), gone) {
				t.Errorf("%s still offers %s", kind, gone)
			}
		}
	}
}

func TestAskCapturesDrainOptions(t *testing.T) {
	a := isolatedApp(t)
	a.ask(listRow{Name: "n1", Identity: cluster.Identity{Kind: "Node", Name: "n1"}}, "drain")
	got, ok := a.ConfirmIdentity()
	if !ok || got.Drain != drainDefaults || !got.Drain.IgnoreDaemonSets {
		t.Fatalf("drain confirm = %+v", got)
	}
}

func TestDeniedActionsAreHidden(t *testing.T) {
	a := isolatedApp(t)
	row := listRow{Namespace: "web", Name: "api", Identity: cluster.Identity{GVR: workloadKind("deployments").GVR, Kind: "Deployment", Namespace: "web", Name: "api"}}
	del, _ := actionCheck(row, "delete")
	a.mu.Lock()
	a.verbAccess = map[cluster.AccessCheck]bool{del: false}
	a.mu.Unlock()
	if a.actionAllowed(row, "delete") {
		t.Fatal("a denied delete was drawn")
	}
	if !a.actionAllowed(row, "yaml") {
		t.Fatal("an ungated action was hidden")
	}
	// Unchecked: drawn now, checked in the background.
	if !a.actionAllowed(row, "scale") {
		t.Fatal("an unchecked action was hidden")
	}
	if _, onRemove := a.panelResourceActions(row); onRemove != nil {
		t.Fatal("the header offered a denied delete")
	}
	got := resource.Allowed(resource.BodyActions("Deployment"), func(action string) bool { return a.actionAllowed(row, action) })
	if slices.Contains(got, "delete") || !slices.Contains(got, "scale") {
		t.Fatalf("allowed body actions = %v", got)
	}
}

func TestSidebarMutesDeniedAndListsCRDs(t *testing.T) {
	a := isolatedApp(t)
	cms, _ := LookupKind("configmaps")
	a.mu.Lock()
	a.listAccess = map[schema.GroupVersionResource]bool{cms.GVR: false}
	a.crds = []cluster.CRDInfo{
		{Name: "widgets.example.com", Group: "example.com", Kind: "Widget", Plural: "widgets", Version: "v1", Namespaced: true, Established: true},
		{Name: "pending.example.com", Group: "example.com", Kind: "Pending", Plural: "pending", Version: "v1"},
	}
	a.mu.Unlock()
	if !a.sideMuted("configmaps") || a.sideMuted("secrets") {
		t.Fatal("muting does not follow the access answers")
	}
	sections := a.sections()
	last := sections[len(sections)-1]
	if last.Title != "Custom Resources" || len(last.Items) != 1 || last.Items[0].ID != "cr/widgets.example.com" {
		t.Fatalf("custom resources section = %+v", last)
	}
	if label := labelFor("cr/widgets.example.com"); label != "Widgets (example.com)" {
		t.Fatalf("label = %q", label)
	}
	a.mu.Lock()
	kind, ok := a.kindForScreenLocked("cr/widgets.example.com")
	a.mu.Unlock()
	if !ok || kind.GVR != (schema.GroupVersionResource{Group: "example.com", Version: "v1", Resource: "widgets"}) || kind.Cluster || kind.Kind != "Widget" {
		t.Fatalf("kind = %+v ok=%v", kind, ok)
	}
	if isLive("cr/widgets.example.com") {
		t.Fatal("a CRD screen claimed to be live")
	}
}
