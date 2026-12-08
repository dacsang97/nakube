package desktop

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/dacsang97/nakube/internal/cluster"
	kit "github.com/dacsang97/nakube/internal/ui"
)

const (
	detailTimeout = 20 * time.Second
	maxCellText   = 120
)

// fetchedKind lists the kinds whose sections come from one API read.
func fetchedKind(kind string) bool {
	switch kind {
	case "ConfigMap", "Secret", "Service", "Ingress", "PersistentVolumeClaim", "PersistentVolume":
		return true
	default:
		return false
	}
}

func detailKeyOf(id cluster.Identity) string { return id.Kind + "/" + id.Namespace + "/" + id.Name }

// ensureDetail reads id off the UI thread, once per selection: the result
// is cached under detailKey, so a re-render never refetches. A result for a
// tab or selection that has moved on is dropped.
func (a *App) ensureDetail(id cluster.Identity) {
	key := detailKeyOf(id)
	a.mu.Lock()
	if a.detailKey == key {
		a.mu.Unlock()
		return
	}
	a.ensureTabs()
	owner := a.active
	a.detailKey = key
	a.detailConfig, a.detailSecret, a.detailObject = nil, nil, nil
	a.detailErr = ""
	a.detailLoading = true
	a.secretValues = nil
	a.stashLocked()
	a.mu.Unlock()
	go a.loadDetail(owner, key, id)
}

func (a *App) loadDetail(owner, key string, id cluster.Identity) {
	ctx, cancel := context.WithTimeout(context.Background(), detailTimeout)
	defer cancel()
	var (
		cfg *cluster.ConfigData
		sec *cluster.SecretInfo
		obj *unstructured.Unstructured
		err error
	)
	switch id.Kind {
	case "ConfigMap":
		var d cluster.ConfigData
		if d, err = a.session.ConfigMapData(ctx, id.Namespace, id.Name); err == nil {
			cfg = &d
		}
	case "Secret":
		var s cluster.SecretInfo
		if s, err = a.session.SecretKeys(ctx, id.Namespace, id.Name); err == nil {
			sec = &s
		}
	default:
		obj, err = a.session.GetObject(ctx, id)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	b := a.bodies[owner]
	if b == nil || b.detailKey != key {
		return
	}
	b.detailLoading = false
	b.detailConfig, b.detailSecret, b.detailObject = cfg, sec, obj
	b.detailErr = ""
	if err != nil {
		b.detailErr = publicError(err)
	}
	if a.active == owner {
		a.detailLoading = false
		a.detailConfig, a.detailSecret, a.detailObject, a.detailErr = cfg, sec, obj, b.detailErr
	}
	a.invalidate()
}

// detailState is a snapshot of the fetched section for one draw.
type detailState struct {
	config  *cluster.ConfigData
	secret  *cluster.SecretInfo
	object  *unstructured.Unstructured
	err     string
	loading bool
}

func (a *App) detailSnapshot(id cluster.Identity) detailState {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.detailKey != detailKeyOf(id) {
		return detailState{loading: true}
	}
	return detailState{config: a.detailConfig, secret: a.detailSecret, object: a.detailObject, err: a.detailErr, loading: a.detailLoading}
}

// sectionStatus draws a section's error and loading lines and reports whether
// its data can be drawn. An error does not hide data that already loaded (a
// failed reveal keeps the key list).
func sectionStatus(c *ui.Context, t *ui.Theme, st detailState, hasData bool) bool {
	if st.err != "" {
		ui.Text(c, st.err).TextColor(t.Danger)
	}
	if st.loading && !hasData {
		ui.Text(c, "Loading…").TextColor(t.TextMuted)
		return false
	}
	return hasData
}

func (a *App) drawConfigSection(c *ui.Context, t *ui.Theme, id cluster.Identity) {
	st := a.detailSnapshot(id)
	keyW := dataKeyWidth(a.panelDensity(c))
	kit.Heading(c, t, "Data")
	if !sectionStatus(c, t, st, st.config != nil) {
		return
	}
	keys := make([]string, 0, len(st.config.Data))
	for k := range st.config.Data {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if len(keys) == 0 && len(st.config.Binary) == 0 {
		ui.Text(c, "No data").TextColor(t.TextMuted)
	}
	for _, k := range keys {
		value := st.config.Data[k]
		// The key and its Copy, then the whole value under them as a
		// monospace block that keeps its lines and wraps, never cut.
		ui.Column(c).Gap(4).MinWidth(0).Label("Data " + k).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).MinWidth(0).Children(func() {
				ui.Text(c, k).Bold().Grow(1).MinWidth(0)
				if ui.Button(c, "Copy").Label("Copy " + k).Shrink(0).Clicked() {
					c.WriteClipboard(value)
				}
			})
			if value != "" {
				kit.Code(c, t, value).FillWidth()
			}
		})
	}
	bins := make([]string, 0, len(st.config.Binary))
	for k := range st.config.Binary {
		bins = append(bins, k)
	}
	sort.Strings(bins)
	for _, k := range bins {
		ui.Row(c).Gap(8).Children(func() {
			ui.Text(c, k).Bold().Width(keyW).Shrink(0)
			ui.Text(c, strconv.Itoa(st.config.Binary[k])+" bytes (binary)").TextColor(t.TextMuted)
		})
	}
}

// dataKeyWidth is the column ConfigMap and Secret keys take: narrower in a
// narrow panel, so the values keep the width.
func dataKeyWidth(d kit.Density) float32 {
	if d == kit.DensityNarrow {
		return 96
	}
	return 120
}

func secretValueKey(id cluster.Identity, key string) string {
	return id.Namespace + "/" + id.Name + "/" + key
}

func (a *App) drawSecretSection(c *ui.Context, t *ui.Theme, id cluster.Identity) {
	st := a.detailSnapshot(id)
	d := a.panelDensity(c)
	kit.Heading(c, t, "Data")
	if !sectionStatus(c, t, st, st.secret != nil) {
		return
	}
	// The Secret's type is a Properties row (the list's Type column); the
	// Data section lists only the keys.
	a.mu.Lock()
	revealed := make(map[string]string, len(a.secretValues))
	for k, v := range a.secretValues {
		revealed[k] = v
	}
	a.mu.Unlock()
	section := ui.Column(c).Gap(4)
	section.Children(func() {
		for _, key := range st.secret.Keys {
			vk := secretValueKey(id, key.Name)
			value, shown := revealed[vk]
			ui.Row(c).Gap(8).AlignItems(ui.Start).Children(func() {
				ui.Text(c, key.Name).Bold().Width(dataKeyWidth(d)).Shrink(0)
				if shown {
					ui.Text(c, clip(value, maxCellText)).Grow(1).MinWidth(0)
					if ui.Button(c, "Copy").Label("Copy " + key.Name).Shrink(0).Clicked() {
						c.WriteClipboard(value)
					}
					if ui.Button(c, "Hide").Label("Hide " + key.Name).Shrink(0).Clicked() {
						a.hideSecret(vk)
					}
					return
				}
				ui.Text(c, "•••••• ("+strconv.Itoa(key.Size)+" bytes)").Grow(1).MinWidth(0).TextColor(t.TextMuted)
				if ui.Button(c, "Reveal").Label("Reveal " + key.Name).Shrink(0).Clicked() {
					a.revealSecret(id, key.Name)
				}
			})
		}
	})
	if len(revealed) > 0 && section.Shortcut(0, ui.KeyEscape) {
		a.hideAllSecrets()
	}
}

func (a *App) hideSecret(valueKey string) {
	a.mu.Lock()
	delete(a.secretValues, valueKey)
	a.mu.Unlock()
	a.invalidate()
}

func (a *App) hideAllSecrets() {
	a.mu.Lock()
	a.secretValues = nil
	a.mu.Unlock()
	a.invalidate()
}

// revealSecret reads one key off the UI thread and keeps it in
// a.secretValues only: transient, never in a tabBody, dropped on a tab
// switch (loadFrom). The YAML editor is not involved. A value that arrives
// after the tab or selection changed is dropped.
func (a *App) revealSecret(id cluster.Identity, key string) {
	a.mu.Lock()
	owner, detail := a.active, a.detailKey
	a.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), detailTimeout)
		defer cancel()
		value, err := a.session.SecretValue(ctx, id.Namespace, id.Name, key)
		a.storeSecret(owner, detail, id, key, value, err)
	}()
}

// storeSecret records a fetched value, or its error, unless the tab or the
// selection that asked has moved on.
func (a *App) storeSecret(owner, detail string, id cluster.Identity, key, value string, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.active != owner || a.detailKey != detail {
		return
	}
	if err != nil {
		a.detailErr = "reveal " + key + ": " + publicError(err)
		a.stashLocked()
	} else {
		if a.secretValues == nil {
			a.secretValues = map[string]string{}
		}
		a.secretValues[secretValueKey(id, key)] = value
	}
	a.invalidate()
}

// objectProps are a fetched object's untitled facts, for its Properties.
func (a *App) objectProps(id cluster.Identity) []kit.Prop {
	st := a.detailSnapshot(id)
	if st.object == nil {
		return nil
	}
	var props []kit.Prop
	for _, g := range objectGroups(st.object) {
		if g.Title != "" {
			continue
		}
		for _, f := range g.Facts {
			props = append(props, kit.Prop{Key: f.Label, Value: f.Value, Tone: f.Tone})
		}
	}
	return props
}

// dedupeProps drops repeated rows from a drawer's Properties, which joins
// the list row's columns with the object's metadata and its kind's facts:
// a Service's "Cluster-IP" column and "Cluster IP" fact, a CRD's "Created
// At" column and "Created" row. Labels match by propLabelKey; the first
// row keeps its place, and takes the later one's content only when that is
// richer (see richerProp).
func dedupeProps(props []kit.Prop) []kit.Prop {
	out := make([]kit.Prop, 0, len(props))
	at := make(map[string]int, len(props))
	for _, p := range props {
		key := propLabelKey(p.Key)
		if i, ok := at[key]; ok {
			if richerProp(p, out[i]) {
				p.Key = out[i].Key
				out[i] = p
			}
			continue
		}
		at[key] = len(out)
		out = append(out, p)
	}
	return out
}

// propLabelAliases are labels that name the same field in other words.
var propLabelAliases = map[string]string{
	"createdat":         "created",
	"creationtimestamp": "created",
}

// propLabelKey is label folded for matching: letters and digits only,
// lower case, a "(s)" or a plural "s" dropped, then aliases resolved, so
// "Cluster-IP" and "Cluster IP", "Port(s)" and "Ports" match.
func propLabelKey(label string) string {
	label = strings.ReplaceAll(strings.ToLower(label), "(s)", "")
	var b strings.Builder
	for _, r := range label {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	key := b.String()
	if alias, ok := propLabelAliases[key]; ok {
		return alias
	}
	if len(key) > 3 && strings.HasSuffix(key, "s") && !strings.HasSuffix(key, "ss") {
		key = strings.TrimSuffix(key, "s")
	}
	return key
}

// richerProp reports whether p shows more than q: q has no value while p
// has one, or p links, discloses items or draws more where q does not.
func richerProp(p, q kit.Prop) bool {
	if blankValue(q.Value) && !blankValue(p.Value) {
		return true
	}
	pExtra := p.Link != nil || len(p.Items) > 0 || len(p.Codes) > 0 || p.Body != nil
	qExtra := q.Link != nil || len(q.Items) > 0 || len(q.Codes) > 0 || q.Body != nil
	return pExtra && !qExtra
}

// blankValue is a value that says nothing: empty or a placeholder.
func blankValue(v string) bool {
	switch strings.TrimSpace(v) {
	case "", "—", "-", "<none>", "None":
		return true
	}
	return false
}

// drawObjectSection is a fetched object's titled sections (a Service's
// Ports, an Ingress's Rules and TLS), or its fetch's error or loading line.
func (a *App) drawObjectSection(c *ui.Context, t *ui.Theme, id cluster.Identity) {
	st := a.detailSnapshot(id)
	if !sectionStatus(c, t, st, st.object != nil) {
		return
	}
	var titled []kit.Group
	for _, g := range objectGroups(st.object) {
		if g.Title != "" {
			titled = append(titled, g)
		}
	}
	kit.DetailBody(c, t, kit.Detail{Groups: titled}, nil, a.panelDensity(c))
}

// objectGroups turns a fetched Service, Ingress, PersistentVolumeClaim, or
// PersistentVolume into fact groups. Missing fields are left out, not
// guessed.
func objectGroups(obj *unstructured.Unstructured) []kit.Group {
	switch obj.GetKind() {
	case "Service":
		return serviceGroups(obj)
	case "Ingress":
		return ingressGroups(obj)
	case "PersistentVolumeClaim":
		return claimGroups(obj)
	case "PersistentVolume":
		return volumeGroups(obj)
	default:
		return nil
	}
}

func str(obj map[string]any, path ...string) string {
	v, _, _ := unstructured.NestedString(obj, path...)
	return v
}

func strs(obj map[string]any, path ...string) []string {
	v, _, _ := unstructured.NestedStringSlice(obj, path...)
	return v
}

func fact(label, value string) kit.Fact { return kit.Fact{Label: label, Value: value} }

func serviceGroups(obj *unstructured.Unstructured) []kit.Group {
	o := obj.Object
	facts := []kit.Fact{
		fact("Type", str(o, "spec", "type")),
		fact("Cluster IP", str(o, "spec", "clusterIP")),
	}
	if ips := strs(o, "spec", "externalIPs"); len(ips) > 0 {
		facts = append(facts, fact("External IPs", strings.Join(ips, ", ")))
	}
	if name := str(o, "spec", "externalName"); name != "" {
		facts = append(facts, fact("External name", name))
	}
	if ingress, _, _ := unstructured.NestedSlice(o, "status", "loadBalancer", "ingress"); len(ingress) > 0 {
		var addrs []string
		for _, item := range ingress {
			if m, ok := item.(map[string]any); ok {
				addr := str(m, "ip")
				if addr == "" {
					addr = str(m, "hostname")
				}
				if addr != "" {
					addrs = append(addrs, addr)
				}
			}
		}
		facts = append(facts, fact("Load balancer", strings.Join(addrs, ", ")))
	}
	if sel, _, _ := unstructured.NestedStringMap(o, "spec", "selector"); len(sel) > 0 {
		facts = append(facts, fact("Selector", formatMap(sel)))
	}
	groups := []kit.Group{{Facts: facts}}
	var lines []string
	ports, _, _ := unstructured.NestedSlice(o, "spec", "ports")
	for _, p := range ports {
		m, ok := p.(map[string]any)
		if !ok {
			continue
		}
		line := portText(m["port"]) + "/" + orWord(str(m, "protocol"), "TCP")
		if target := portText(m["targetPort"]); target != "" {
			line += " → " + target
		}
		if np := portText(m["nodePort"]); np != "" {
			line += " (node " + np + ")"
		}
		if name := str(m, "name"); name != "" {
			line = name + ": " + line
		}
		lines = append(lines, line)
	}
	return append(groups, kit.Group{Title: "Ports", Lines: lines})
}

func portText(v any) string {
	switch p := v.(type) {
	case int64:
		return strconv.FormatInt(p, 10)
	case float64:
		return strconv.FormatInt(int64(p), 10)
	case string:
		return p
	default:
		return ""
	}
}

func formatMap(m map[string]string) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = k + "=" + m[k]
	}
	return strings.Join(parts, ",")
}

func ingressGroups(obj *unstructured.Unstructured) []kit.Group {
	o := obj.Object
	facts := []kit.Fact{fact("Class", str(o, "spec", "ingressClassName"))}
	if lb, _, _ := unstructured.NestedSlice(o, "status", "loadBalancer", "ingress"); len(lb) > 0 {
		var addrs []string
		for _, item := range lb {
			if m, ok := item.(map[string]any); ok {
				addr := str(m, "ip")
				if addr == "" {
					addr = str(m, "hostname")
				}
				if addr != "" {
					addrs = append(addrs, addr)
				}
			}
		}
		facts = append(facts, fact("Address", strings.Join(addrs, ", ")))
	}
	groups := []kit.Group{{Facts: facts}}
	var rules []string
	items, _, _ := unstructured.NestedSlice(o, "spec", "rules")
	for _, r := range items {
		rule, ok := r.(map[string]any)
		if !ok {
			continue
		}
		host := orWord(str(rule, "host"), "*")
		paths, _, _ := unstructured.NestedSlice(rule, "http", "paths")
		for _, p := range paths {
			m, ok := p.(map[string]any)
			if !ok {
				continue
			}
			svc := str(m, "backend", "service", "name")
			port := str(m, "backend", "service", "port", "name")
			if port == "" {
				if n, found, _ := unstructured.NestedInt64(m, "backend", "service", "port", "number"); found {
					port = strconv.FormatInt(n, 10)
				}
			}
			rules = append(rules, fmt.Sprintf("%s%s → %s:%s", host, orWord(str(m, "path"), "/"), orWord(svc, dash), orWord(port, dash)))
		}
	}
	groups = append(groups, kit.Group{Title: "Rules", Lines: rules})
	var tls []string
	tlsItems, _, _ := unstructured.NestedSlice(o, "spec", "tls")
	for _, item := range tlsItems {
		if m, ok := item.(map[string]any); ok {
			tls = append(tls, strings.Join(strs(m, "hosts"), ", ")+" · "+orWord(str(m, "secretName"), dash))
		}
	}
	return append(groups, kit.Group{Title: "TLS", Lines: tls})
}

func claimGroups(obj *unstructured.Unstructured) []kit.Group {
	o := obj.Object
	facts := []kit.Fact{
		fact("Status", str(o, "status", "phase")),
		fact("Capacity", str(o, "status", "capacity", "storage")),
		fact("Requested", str(o, "spec", "resources", "requests", "storage")),
		fact("Volume", str(o, "spec", "volumeName")),
		fact("Storage class", str(o, "spec", "storageClassName")),
		fact("Access modes", strings.Join(strs(o, "spec", "accessModes"), ", ")),
	}
	return []kit.Group{{Facts: facts}}
}

func volumeGroups(obj *unstructured.Unstructured) []kit.Group {
	o := obj.Object
	claim := ""
	if name := str(o, "spec", "claimRef", "name"); name != "" {
		claim = str(o, "spec", "claimRef", "namespace") + "/" + name
	}
	facts := []kit.Fact{
		fact("Status", str(o, "status", "phase")),
		fact("Capacity", str(o, "spec", "capacity", "storage")),
		fact("Claim", claim),
		fact("Storage class", str(o, "spec", "storageClassName")),
		fact("Reclaim policy", str(o, "spec", "persistentVolumeReclaimPolicy")),
		fact("Access modes", strings.Join(strs(o, "spec", "accessModes"), ", ")),
	}
	return []kit.Group{{Facts: facts}}
}
