package nodes

import (
	"github.com/egoist/mygo/ui"

	kit "github.com/dacsang97/nakube/internal/ui"
)

// PodOnNode is one pod scheduled on the node. Empty fields are unknown.
type PodOnNode struct {
	Namespace string
	Name      string
	Phase     string
	Ready     string
}

// DrawPods paints the node detail's "Pods" section. No pods draws nothing.
// Unknown values are em dashes; a Failed phase reads in the bad tone.
func DrawPods(c *ui.Context, t *ui.Theme, pods []PodOnNode) {
	if len(pods) == 0 {
		return
	}
	kit.Heading(c, t, "Pods")
	for _, pod := range pods {
		tone := kit.ToneNone
		if pod.Phase == "Failed" {
			tone = kit.ToneBad
		}
		ui.Row(c).Gap(8).AlignItems(ui.Start).Children(func() {
			ui.Text(c, podName(pod)).FontSize(12).Grow(1).MinWidth(0)
			phase := ui.Text(c, orDash(pod.Phase)).FontSize(12).Width(72).Shrink(0)
			if tone != kit.ToneNone {
				phase.TextColor(tone.Color(t))
			}
			ui.Text(c, orDash(pod.Ready)).FontSize(12).TextColor(t.TextMuted).Width(48).Shrink(0)
		})
	}
}

func podName(p PodOnNode) string {
	switch {
	case p.Namespace != "" && p.Name != "":
		return p.Namespace + "/" + p.Name
	case p.Name != "":
		return p.Name
	default:
		return "—"
	}
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}
