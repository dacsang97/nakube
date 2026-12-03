package desktop

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"

	"github.com/dacsang97/nakube/internal/cluster"
	kit "github.com/dacsang97/nakube/internal/ui"
	views "github.com/dacsang97/nakube/internal/views/resource"
)

// podFor returns the watched pod, or nil when the watch has not folded it
// yet. Stored copies are never mutated, so the pointer behind the map entry
// is safe to read after the lookup.
func (a *App) podFor(namespace, name string) *corev1.Pod {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.pods[namespace+"/"+name]
}

// drawPodContainers is a pod's Containers section, as Lens draws it: one
// block per container, then the init containers. A pod the watch has not
// folded yet draws nothing.
func (a *App) drawPodContainers(c *ui.Context, t *ui.Theme, namespace, name string) {
	pod := a.podFor(namespace, name)
	if pod == nil {
		return
	}
	a.mu.Lock()
	usage := a.podUsage
	a.mu.Unlock()
	d := a.panelDensity(c)
	id := cluster.Identity{Kind: "Pod", Namespace: namespace, Name: name}
	edit := a.podEnvEdit(pod)
	kit.Heading(c, t, "Containers")
	for i := range pod.Spec.Containers {
		ctr := pod.Spec.Containers[i]
		a.drawContainerBlock(c, t, d, id, ctr, containerStatus(pod.Status.ContainerStatuses, ctr.Name), usage, false, edit)
	}
	if len(pod.Spec.InitContainers) > 0 {
		kit.Heading(c, t, "Init Containers")
		for i := range pod.Spec.InitContainers {
			ctr := pod.Spec.InitContainers[i]
			a.drawContainerBlock(c, t, d, id, ctr, containerStatus(pod.Status.InitContainerStatuses, ctr.Name), nil, true, edit)
		}
	}
}

// drawContainerBlock is one container: a status dot and its name, which
// wraps and is never cut, with Logs and Shell; its usage; then its
// properties: Status, Image, Ports with Forward…, Environment and Mounts as
// disclosures, Requests and Limits. Environment's pencil opens the
// container's editor under the block (edit), which changes the variables
// through the pod's rollout owner; init marks an init container.
func (a *App) drawContainerBlock(c *ui.Context, t *ui.Theme, d kit.Density, pod cluster.Identity, spec corev1.Container, status *corev1.ContainerStatus, usage map[string]cluster.PodUsage, init bool, edit envEdit) {
	ready := status != nil && status.Ready
	state, tone := containerState(status)
	ui.Column(c).Gap(4).MinWidth(0).Label("Container " + spec.Name).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).MinWidth(0).Children(func() {
			ui.Box(c).Size(8, 8).Radius(2).Shrink(0).Background(containerDot(t, ready, state))
			ui.Text(c, spec.Name).FontWeight(600).Grow(1).MinWidth(96).Tooltip(spec.Image)
			ui.Row(c).Gap(4).Shrink(0).Children(func() {
				if kit.ActionButton(c, t, kit.Icon(views.ActionIcon("logs")), "Logs", false, false).Clicked() {
					a.openLogs(pod.Namespace, pod.Name, spec.Name)
				}
				if kit.ActionButton(c, t, kit.Icon(views.ActionIcon("exec")), "Shell", false, false).Clicked() {
					a.openExec(pod.Namespace, pod.Name, spec.Name)
				}
			})
		})
		if usage != nil {
			cpu, mem := containerUsageCells(usage, pod.Namespace, pod.Name, spec.Name)
			ui.Row(c).Wrap().GapX(12).GapY(2).MinWidth(0).Label("Usage of " + spec.Name).Children(func() {
				ui.Text(c, "CPU "+cpu).FontSize(12).TextColor(t.TextMuted)
				ui.Text(c, "Memory "+mem).FontSize(12).TextColor(t.TextMuted)
			})
		}
		statusText := state
		if ready {
			statusText += ", ready"
		}
		if status != nil && status.RestartCount > 0 {
			statusText += ", " + strconv.Itoa(int(status.RestartCount)) + " restarts"
		}
		ctrID := cluster.Identity{Kind: "Container", Namespace: pod.Namespace, Name: pod.Name + "/" + spec.Name}
		env := a.countProp(ctrID, "Environment", "Environmental Variables", envLines(spec.Env, spec.EnvFrom))
		editing := a.expander(ctrID, "Edit environment")
		env.After = func(c *ui.Context, t *ui.Theme) {
			was := *editing
			a.envEditButton(c, t, spec.Name, edit, editing)
			// The editor lists the variables itself, so they show once.
			if *editing && !was && env.Open != nil {
				*env.Open = false
			}
		}
		rows := []kit.Prop{
			{Key: "Status", Value: statusText, Tone: tone},
			{Key: "Image", Codes: []string{spec.Image}},
			a.portsProp(pod, spec),
			env,
			mountsProp(spec.VolumeMounts),
			{Key: "Requests", Value: resourceText(spec.Resources.Requests)},
			{Key: "Limits", Value: resourceText(spec.Resources.Limits)},
		}
		kit.Props(c, t, rows, d)
		if *editing && edit.editable {
			a.drawEnvironmentEditor(c, t, spec, init, edit.target)
		}
	})
}

// portsProp lists a container's ports, a TCP one as a link that forwards
// it at once, with Forward… for the first at the row's end, as Lens does;
// Forward… opens its form, for the local port, under Port Forwards. Either
// forward's state shows there.
func (a *App) portsProp(pod cluster.Identity, spec corev1.Container) kit.Prop {
	if len(spec.Ports) == 0 {
		return kit.Prop{Key: "Ports"}
	}
	t := func(p corev1.ContainerPort) string {
		text := strconv.Itoa(int(p.ContainerPort)) + "/" + orWord(string(p.Protocol), "TCP")
		if p.Name != "" {
			text = p.Name + ": " + text
		}
		return text
	}
	lr := listRow{Namespace: pod.Namespace, Name: pod.Name, Identity: mustIdentity("Pod", pod.Namespace, pod.Name)}
	var first uint16
	for _, p := range spec.Ports {
		if remote, ok := forwardablePort(p); ok {
			first = remote
			break
		}
	}
	prop := kit.Prop{
		Key: "Ports",
		Body: func(c *ui.Context, th *ui.Theme) {
			for _, p := range spec.Ports {
				if remote, ok := forwardablePort(p); ok {
					kit.Link(c, th, t(p), func() { a.forwardPodPort(lr, remote) })
				} else {
					ui.Text(c, t(p))
				}
			}
		},
	}
	if first != 0 {
		prop.After = func(c *ui.Context, _ *ui.Theme) {
			if ui.PrimaryButton(c, "Forward…").Label("Forward " + spec.Name).Clicked() {
				a.beginForwardEdit(a.podForwardKey(lr, first), first, false)
			}
		}
	}
	return prop
}

// mountsProp shows each mount's path as code, then where it comes from.
func mountsProp(mounts []corev1.VolumeMount) kit.Prop {
	if len(mounts) == 0 {
		return kit.Prop{Key: "Mounts"}
	}
	return kit.Prop{Key: "Mounts", Body: func(c *ui.Context, t *ui.Theme) {
		for _, m := range mounts {
			from := "from " + m.Name
			if m.SubPath != "" {
				from += " (" + m.SubPath + ")"
			}
			if m.ReadOnly {
				from += " (ro)"
			}
			kit.Code(c, t, m.MountPath)
			ui.Text(c, from).FontSize(12).TextColor(t.TextMuted)
		}
	}}
}

// resourceText is "CPU: 100m, Memory: 128Mi", with dashes for what is not
// set.
func resourceText(list corev1.ResourceList) string {
	q := func(name corev1.ResourceName) string {
		if v, ok := list[name]; ok {
			return quantity(v)
		}
		return dash
	}
	return "CPU: " + q(corev1.ResourceCPU) + ", Memory: " + q(corev1.ResourceMemory)
}

func quantity(v resource.Quantity) string { return strings.TrimSpace(v.String()) }

// containerStatus finds the status that matches the spec name. A container
// with no reported status is not running yet.
func containerStatus(statuses []corev1.ContainerStatus, name string) *corev1.ContainerStatus {
	for i := range statuses {
		if statuses[i].Name == name {
			return &statuses[i]
		}
	}
	return nil
}

// containerState names the state and its tone. Terminated success reads as
// done, not failed.
func containerState(status *corev1.ContainerStatus) (string, kit.Tone) {
	if status == nil {
		return "created", kit.ToneMuted
	}
	switch {
	case status.State.Running != nil:
		return "running", kit.ToneOK
	case status.State.Terminated != nil:
		if status.State.Terminated.ExitCode == 0 {
			return "completed", kit.ToneMuted
		}
		return "terminated: " + status.State.Terminated.Reason, kit.ToneBad
	case status.State.Waiting != nil:
		reason := status.State.Waiting.Reason
		if reason == "" {
			return "waiting", kit.ToneWarn
		}
		return "waiting: " + reason, kit.ToneWarn
	default:
		return "created", kit.ToneMuted
	}
}

func containerDot(t *ui.Theme, ready bool, state string) ui.Color {
	if ready {
		return t.Success
	}
	if state == "completed" {
		return t.TextMuted
	}
	return t.Warning
}
