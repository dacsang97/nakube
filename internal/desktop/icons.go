package desktop

import (
	"github.com/egoist/mygo/ui"
	lucide "github.com/opengoui/icons/name"

	kit "github.com/dacsang97/nakube/internal/ui"
)

// IconFor is a sidebar screen's Lucide icon (kit.Icon), a box for a screen
// without one.
func IconFor(id string) *ui.SVG {
	if name, ok := iconByID[id]; ok {
		return kit.Icon(name)
	}
	return kit.Icon(lucide.Box)
}

// iconByID is each sidebar screen's Lucide icon.
var iconByID = map[string]string{
	"overview":      lucide.LayoutDashboard,
	"nodes":         lucide.Server,
	"namespaces":    lucide.Boxes,
	"events":        lucide.Bell,
	"leases":        lucide.Timer,
	"port-forwards": lucide.ArrowLeftRight,

	"workloads":    lucide.Layers,
	"pods":         lucide.Box,
	"deployments":  lucide.Rocket,
	"replicasets":  lucide.Copy,
	"daemonsets":   lucide.Cpu,
	"statefulsets": lucide.Database,
	"jobs":         lucide.Play,
	"cronjobs":     lucide.Clock,

	"services":        lucide.Network,
	"ingresses":       lucide.Globe,
	"endpointslices":  lucide.Locate,
	"networkpolicies": lucide.Shield,
	"ingressclasses":  lucide.List,

	"configmaps":               lucide.FileCog,
	"secrets":                  lucide.KeyRound,
	"horizontalpodautoscalers": lucide.Gauge,
	"limitranges":              lucide.Gauge,
	"resourcequotas":           lucide.ChartPie,
	"poddisruptionbudgets":     lucide.ShieldAlert,

	"persistentvolumes":      lucide.HardDrive,
	"persistentvolumeclaims": lucide.HardDrive,
	"volumeattachments":      lucide.Paperclip,
	"storageclasses":         lucide.Archive,
	"csidrivers":             lucide.Cpu,
	"csinodes":               lucide.Server,

	"serviceaccounts":     lucide.User,
	"roles":               lucide.Shield,
	"rolebindings":        lucide.Link,
	"clusterroles":        lucide.Shield,
	"clusterrolebindings": lucide.Link,

	"crds":                              lucide.Puzzle,
	"priorityclasses":                   lucide.ListOrdered,
	"runtimeclasses":                    lucide.Terminal,
	"mutatingwebhookconfigurations":     lucide.Webhook,
	"validatingwebhookconfigurations":   lucide.Webhook,
	"validatingadmissionpolicies":       lucide.Scale,
	"validatingadmissionpolicybindings": lucide.Scale,

	"helm": lucide.Package,

	"argo":                 lucide.Gauge,
	"argo-applications":    lucide.GitBranch,
	"argo-applicationsets": lucide.Layers,
	"argo-appprojects":     lucide.FolderSync,
	"argo-repositories":    lucide.Database,
	"argo-clusters":        lucide.Globe,

	"istio-virtualservices":        lucide.Route,
	"istio-destinationrules":       lucide.Split,
	"istio-gateways":               lucide.DoorOpen,
	"istio-serviceentries":         lucide.Globe,
	"istio-sidecars":               lucide.Box,
	"istio-peerauthentications":    lucide.Shield,
	"istio-authorizationpolicies":  lucide.ShieldAlert,
	"istio-requestauthentications": lucide.KeyRound,
	"settings":                     lucide.Settings,
	"catalog":                      lucide.Plus,
}
