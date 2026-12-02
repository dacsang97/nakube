package workloads

import (
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"

	kit "github.com/dacsang97/nakube/internal/ui"
)

// OwnedPod is a pod owned by the workload. Empty fields are unknown.
type OwnedPod struct {
	Namespace string
	Name      string
	Phase     string
	Ready     string
}

// DrawOwnedPods paints the "Pods" section of a workload detail. No pods
// draws nothing.
func DrawOwnedPods(c *ui.Context, t *ui.Theme, pods []OwnedPod) {
	if len(pods) == 0 {
		return
	}
	facts := make([]kit.Fact, len(pods))
	for i, pod := range pods {
		phase := pod.Phase
		if phase == "" {
			phase = "—"
		}
		ready := pod.Ready
		if ready == "" {
			ready = "—"
		}
		facts[i] = kit.Fact{Label: ownedName(pod), Value: phase + " · " + ready, Tone: phaseTone(pod.Phase)}
	}
	detailSection(c, t, "Pods", facts)
}

func ownedName(p OwnedPod) string {
	switch {
	case p.Namespace != "" && p.Name != "":
		return p.Namespace + "/" + p.Name
	case p.Name != "":
		return p.Name
	default:
		return "—"
	}
}

func phaseTone(phase string) kit.Tone {
	switch phase {
	case "Running", "Succeeded":
		return kit.ToneOK
	case "Pending":
		return kit.ToneWarn
	case "Failed":
		return kit.ToneBad
	default:
		return kit.ToneNone
	}
}

// SpecFacts is the pod-template summary of a workload.
type SpecFacts struct {
	Selector   string   // "app=web,tier=api", sorted; see FormatSelector
	Images     []string // container images
	Conditions []string // "Available=True" style
}

func (f SpecFacts) empty() bool {
	return f.Selector == "" && len(f.Images) == 0 && len(f.Conditions) == 0
}

// FormatSelector renders match labels as "k=v,k=v" sorted by key.
func FormatSelector(labels map[string]string) string {
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = k + "=" + labels[k]
	}
	return strings.Join(parts, ",")
}

// specRows turns SpecFacts into fact rows. A missing selector is an em dash
// once anything else is present.
func specRows(f SpecFacts) []kit.Fact {
	if f.empty() {
		return nil
	}
	facts := []kit.Fact{{Label: "Selector", Value: f.Selector}}
	for _, image := range f.Images {
		facts = append(facts, kit.Fact{Label: "Image", Value: image})
	}
	for _, cond := range f.Conditions {
		label, value, ok := strings.Cut(cond, "=")
		if !ok {
			label, value = "Condition", cond
		}
		facts = append(facts, kit.Fact{Label: label, Value: value})
	}
	return facts
}

// DrawSpecFacts paints the "Spec" section: selector, images and conditions.
// All-empty facts draw nothing.
func DrawSpecFacts(c *ui.Context, t *ui.Theme, facts SpecFacts) {
	rows := specRows(facts)
	if rows == nil {
		return
	}
	detailSection(c, t, "Spec", rows)
}
