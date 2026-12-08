package desktop

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	corev1 "k8s.io/api/core/v1"

	"github.com/dacsang97/nakube/internal/cluster"
	kit "github.com/dacsang97/nakube/internal/ui"
	"github.com/dacsang97/nakube/internal/views/pods"
)

// podUsageFetcher reads pod metrics. Tests replace it.
type podUsageFetcher func(ctx context.Context, fallback []string) (map[string]cluster.PodUsage, bool, error)

// podUsageSpread caps the namespaces read one by one when the account may
// not list pod metrics cluster wide.
const podUsageSpread = 30

func (a *App) drawPods(c *ui.Context, t *ui.Theme) {
	now := time.Now()
	a.mu.Lock()
	items := make([]*corev1.Pod, 0, len(a.pods))
	for _, p := range a.pods {
		if p != nil && a.namespaceAllowsLocked(p.Namespace) {
			items = append(items, p)
		}
	}
	usage := a.podUsage
	loading := a.errText == "" && !a.kindReady("Pod") && len(items) == 0
	a.mu.Unlock()

	a.prepareInspect("pods")
	page := pods.Build(items, usage, a.listQuery, a.listSort.Column, a.listSort.Descending)
	page.Empty = a.emptyListText("pods")
	keys := make([]string, len(page.Rows))
	for i, row := range page.Rows {
		keys[i] = row.Key
	}
	a.bindList("pods", keys)
	// A Controlled By or Node link chooses its row and opens the linked
	// object over that pod in the drawer, so Back returns to the pod.
	var link cluster.Identity
	linkRow := -1
	selection := pods.Draw(c, t, page, a.namespaceSelector(c, t), &a.listQuery, &a.listState, loading, now, func(row int, kind, namespace, name string) {
		linkRow, link = row, mustIdentity(kind, namespace, name)
	}, a.OpenCreate)
	switch {
	case linkRow >= 0 && linkRow < len(page.Rows):
		a.row = linkRow
		a.openResource(page.Rows[linkRow].Identity)
		a.pushResource(link)
	case selection.Valid && (selection.Changed || selection.Submitted):
		a.openResource(page.Rows[selection.Index].Identity)
	}
	a.finishInspect("pods", keys)
}

// drawPodPortForwards is the pod drawer's Port Forwards: each declared TCP
// port with its forward's state, or a custom port when none is declared.
func (a *App) drawPodPortForwards(c *ui.Context, t *ui.Theme, pod *corev1.Pod) {
	lr := listRow{Namespace: pod.Namespace, Name: pod.Name, Identity: mustIdentity("Pod", pod.Namespace, pod.Name)}
	kit.Heading(c, t, "Port Forwards")
	ui.Column(c).Gap(8).MinWidth(0).Label("Pod port forwards").Children(func() {
		a.drawPodPorts(c, t, pod.Spec.Containers, lr)
	})
}

type podPortGroup struct {
	remote     uint16
	containers []string
	names      []string
}

func (a *App) drawPodPorts(c *ui.Context, t *ui.Theme, containers []corev1.Container, lr listRow) {
	declared := 0
	var tcp []*podPortGroup
	byRemote := map[uint16]*podPortGroup{}
	type unsupportedPort struct {
		container string
		name      string
		remote    int32
		protocol  corev1.Protocol
	}
	var unsupported []unsupportedPort
	for _, container := range containers {
		for _, port := range container.Ports {
			declared++
			remote, ok := forwardablePort(port)
			if !ok {
				protocol := port.Protocol
				if protocol == "" {
					protocol = corev1.ProtocolTCP
				}
				unsupported = append(unsupported, unsupportedPort{
					container: container.Name, name: port.Name, remote: port.ContainerPort, protocol: protocol,
				})
				continue
			}
			group := byRemote[remote]
			if group == nil {
				group = &podPortGroup{remote: remote}
				byRemote[remote] = group
				tcp = append(tcp, group)
			}
			if !slices.Contains(group.containers, container.Name) {
				group.containers = append(group.containers, container.Name)
			}
			if port.Name != "" && !slices.Contains(group.names, port.Name) {
				group.names = append(group.names, port.Name)
			}
		}
	}
	if declared == 0 {
		ui.Text(c, "No declared container ports.").FontSize(12).TextColor(t.TextMuted)
		key := a.podForwardKey(lr, 0)
		a.drawPodPortRow(c, t, lr, key, "Custom port", "", 0, true)
		return
	}
	for _, group := range tcp {
		title := strings.Join(group.containers, ", ")
		detail := portDetail(group.names, int32(group.remote), "TCP")
		key := a.podForwardKey(lr, group.remote)
		a.drawPodPortRow(c.Key(key), t, lr, key, title, detail, group.remote, false)
	}
	for _, port := range unsupported {
		var names []string
		if port.name != "" {
			names = []string{port.name}
		}
		title := port.container
		detail := portDetail(names, port.remote, string(port.protocol))
		ui.Column(c.Key(fmt.Sprintf("%s-%d-%s", title, port.remote, port.protocol))).Gap(4).Padding(8).
			Radius(4).Background(t.SurfaceHover).Label(title + " unsupported port").Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
				ui.Column(c).Gap(1).Grow(1).MinWidth(120).Children(func() {
					ui.Text(c, title).FontSize(12).FontWeight(650)
					ui.Text(c, detail).FontSize(11).TextColor(t.TextMuted)
				})
				ui.Badge(c, "Unsupported")
			})
			ui.Text(c, fmt.Sprintf("%s port forwarding is not supported.", port.protocol)).
				FontSize(11).TextColor(t.TextMuted)
		})
	}
}

// portDetail is a port as its row's second line: "80/TCP", or "web ·
// 80/TCP" where the port has a name.
func portDetail(names []string, remote int32, protocol string) string {
	text := fmt.Sprintf("%d/%s", remote, protocol)
	if len(names) > 0 {
		text = strings.Join(names, ", ") + " · " + text
	}
	return text
}

func (a *App) drawPodPortRow(c *ui.Context, t *ui.Theme, lr listRow, key, title, detail string, remote uint16, custom bool) {
	fw, starting, failure, failed := a.forwardState(key)
	status := ""
	if fw != nil {
		status = fw.Status()
	}
	ui.Column(c).Gap(6).Padding(8).Radius(4).Background(t.SurfaceHover).
		Label(title + " port forward").Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Gap(1).Grow(1).MinWidth(0).Children(func() {
				ui.Text(c, title).FontSize(12).FontWeight(650).SingleLine().Tooltip(title)
				if detail != "" {
					ui.Text(c, detail).FontSize(11).TextColor(t.TextMuted).SingleLine().Tooltip(detail)
				}
			})
			switch {
			case fw != nil && status != "Active":
				ui.Badge(c, status).Shrink(0)
			case starting == nil && a.forwardEdit != key && !failed && fw == nil:
				if ui.Button(c, "Start").MinHeight(32).Shrink(0).
					Label("Start " + title + " port forward").Clicked() {
					a.beginForwardEdit(key, remote, custom)
				}
			}
		})
		if fw != nil && status == "Active" {
			destination := fmt.Sprintf("http://127.0.0.1:%d", fw.Local)
			ui.Row(c).Gap(6).AlignItems(ui.Center).Label(title + " active destination").Children(func() {
				ui.Badge(c, "Active").Shrink(0)
				if ui.Button(c, destination).MinHeight(32).Grow(1).MinWidth(0).
					Background(t.Accent).TextColor(t.AccentText).Tooltip("Open " + destination).
					Label("Open " + destination + " in browser").Clicked() {
					a.openForward(fw.Local)
				}
				if ui.Button(c, "Stop").MinHeight(32).Shrink(0).TextColor(t.Danger).
					Label("Stop " + title + " port forward").Clicked() {
					a.stopForward(fw)
				}
			})
		}
		if starting != nil {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Badge(c, "Starting").Shrink(0)
				ui.Text(c, fmt.Sprintf("127.0.0.1:%d", starting.Local)).FontSize(11).TextColor(t.TextMuted).
					Grow(1).MinWidth(0).SingleLine()
			})
		}
		if failed {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
				ui.Badge(c, "Failed")
				ui.Text(c, failure.Message).FontSize(11).TextColor(t.Danger).Grow(1).MinWidth(120)
				retry := ui.Button(c, "Retry").MinHeight(32).Label("Retry " + title + " port forward")
				if retry.Clicked() {
					a.forwardLocal = strconv.Itoa(int(failure.Local))
					a.forwardRemote = strconv.Itoa(int(failure.Remote))
					a.startForwardFor(lr, key)
				}
			})
		}
		if a.forwardEdit == key {
			a.drawForwardForm(c, t, lr, key, title, remote, custom)
		}
	})
}

func (a *App) drawForwardForm(c *ui.Context, t *ui.Theme, lr listRow, key, title string, remote uint16, custom bool) {
	ui.Column(c).Gap(6).Label(title + " port forward form").Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
			ui.TextInput(c, &a.forwardLocal).Label("Local port").Width(104)
			if custom {
				ui.TextInput(c, &a.forwardRemote).Label("Remote port").Width(104)
			} else {
				ui.Text(c, fmt.Sprintf("Remote %d", remote)).FontSize(12).TextColor(t.TextMuted)
			}
		})
		ui.Row(c).Gap(6).Wrap().Children(func() {
			if ui.Button(c, "Cancel").MinHeight(32).Clicked() {
				a.forwardEdit = ""
			}
			if ui.Button(c, "Start forwarding").MinHeight(32).Label("Start forwarding " + title).Clicked() {
				if _, _, err := a.forwardPorts(); err != nil {
					a.setErr(err.Error())
					return
				}
				a.forwardEdit = ""
				a.startForwardFor(lr, key)
			}
		})
	})
}

// drawForwardOpen is an active forward of the open context as a button
// that opens its local address in the browser.
func (a *App) drawForwardOpen(c *ui.Context, t *ui.Theme, forward *cluster.Forward) {
	if forward == nil || forward.Local == 0 || forward.Status() != "Active" {
		return
	}
	a.mu.Lock()
	current := a.current
	a.mu.Unlock()
	if forward.Context != current {
		return
	}
	destination := fmt.Sprintf("http://127.0.0.1:%d", forward.Local)
	if ui.Button(c, destination).MinHeight(32).Background(t.Accent).TextColor(t.AccentText).
		Tooltip("Open " + destination).Label("Open " + destination + " in browser").Clicked() {
		a.openForward(forward.Local)
	}
}

func (a *App) openForward(local uint16) {
	open := a.openExternal
	if open == nil || local == 0 {
		return
	}
	url := fmt.Sprintf("http://127.0.0.1:%d", local)
	go func() {
		if err := open(url); err != nil {
			a.setErr("open port forward: " + publicError(err))
		}
	}()
}

func (a *App) beginForwardEdit(key string, remote uint16, custom bool) {
	if custom {
		remote = 80
	}
	a.forwardLocal = strconv.Itoa(int(a.defaultLocalPort(remote)))
	a.forwardRemote = strconv.Itoa(int(remote))
	a.forwardEdit = key
}

func (a *App) defaultLocalPort(remote uint16) uint16 {
	a.mu.Lock()
	defer a.mu.Unlock()
	free := func(port uint16) bool {
		if port == 0 {
			return false
		}
		if _, starting := a.forwardStarting[port]; starting {
			return false
		}
		for _, fw := range a.forwards {
			if fw != nil && fw.Local == port && fw.Status() != "Stopped" {
				return false
			}
		}
		return true
	}
	if free(remote) {
		return remote
	}
	if parsed, err := strconv.ParseUint(strings.TrimSpace(a.forwardLocal), 10, 16); err == nil && free(uint16(parsed)) {
		return uint16(parsed)
	}
	for port := uint16(8080); port < 65535; port++ {
		if free(port) {
			return port
		}
	}
	return 65535
}

// forwardablePort is a container port a forward can carry: TCP, in range.
func forwardablePort(p corev1.ContainerPort) (uint16, bool) {
	if (p.Protocol != "" && p.Protocol != corev1.ProtocolTCP) || p.ContainerPort <= 0 || p.ContainerPort > 65535 {
		return 0, false
	}
	return uint16(p.ContainerPort), true
}

// forwardPodPort starts forwarding a pod's port at once, on its own number
// locally when that is free. Port Forwards shows its state.
func (a *App) forwardPodPort(lr listRow, remote uint16) {
	a.forwardLocal = strconv.Itoa(int(a.defaultLocalPort(remote)))
	a.forwardRemote = strconv.Itoa(int(remote))
	a.startForwardFor(lr, a.podForwardKey(lr, remote))
}

func (a *App) podForwardKey(lr listRow, remote uint16) string {
	return fmt.Sprintf("%s|%s|%s|%d", a.session.Current(), lr.Namespace, lr.Name, remote)
}

// ensurePodUsageLocked starts a read of pod metrics unless one is in
// flight. pollMetrics paces it with the node sample. A read records each
// pod's reading, taken at now, in podHistory for the drawer's
// metrics-server chart.
func (a *App) ensurePodUsageLocked(now time.Time, fallback []string) {
	if a.podUsageBusy {
		return
	}
	a.podUsageBusy = true
	gen := a.podUsageGen
	fetch := a.podUsageFetch
	if fetch == nil {
		fetch = a.session.PodUsages
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		usage, ok, err := fetch(ctx, fallback)
		cancel()
		a.mu.Lock()
		current := gen == a.podUsageGen
		if current {
			a.podUsageBusy = false
			// A failed read keeps the last one rather than turning every
			// row to N/A for a moment.
			if err == nil {
				if !ok {
					usage = nil
				}
				a.podUsage = usage
				a.notePodUsageLocked(usage, now)
			}
		}
		a.mu.Unlock()
		if current {
			a.invalidate()
		}
	}()
}

// forgetPodUsageLocked drops the reading and its history on a context
// switch. A read in flight lands nowhere.
func (a *App) forgetPodUsageLocked() {
	a.podUsage = nil
	a.podHistory = nil
	a.podUsageBusy = false
	a.podUsageGen++
}

// podNamespaces lists the namespaces of the watched pods, sorted and
// capped: where a pod metrics read looks when it may not list them all.
func podNamespaces(items map[string]*corev1.Pod) []string {
	seen := map[string]bool{}
	for _, p := range items {
		if p != nil {
			seen[p.Namespace] = true
		}
	}
	out := make([]string, 0, len(seen))
	for ns := range seen {
		out = append(out, ns)
	}
	sort.Strings(out)
	if len(out) > podUsageSpread {
		out = out[:podUsageSpread]
	}
	return out
}
