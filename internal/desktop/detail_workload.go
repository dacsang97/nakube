package desktop

import (
	"errors"
	"sort"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"

	"github.com/dacsang97/nakube/internal/cluster"
	kit "github.com/dacsang97/nakube/internal/ui"
	"github.com/dacsang97/nakube/internal/views/workloads"
)

// workloadSections is what a workload detail panel shows besides its row.
type workloadSections struct {
	UID         types.UID
	Pods        []workloads.OwnedPod
	ReplicaSets []kit.Fact // Deployments only
	Spec        workloads.SpecFacts
}

func isWorkloadKind(kind string) bool {
	switch kind {
	case "Deployment", "ReplicaSet", "DaemonSet", "StatefulSet", "Job", "CronJob":
		return true
	default:
		return false
	}
}

// ownedBy reports whether obj has an owner reference to the owner. The UID
// decides when both sides have one; otherwise kind and name do.
func ownedBy(obj metav1.Object, ownerKind, ownerName string, ownerUID types.UID) bool {
	for _, ref := range obj.GetOwnerReferences() {
		if ownerUID != "" && ref.UID != "" {
			if ref.UID == ownerUID {
				return true
			}
			continue
		}
		if ref.Kind == ownerKind && ref.Name == ownerName {
			return true
		}
	}
	return false
}

// workloadDetail walks the watched objects (keyed "Kind/ns/name"): the pods
// a workload owns directly or through its ReplicaSets (Deployment) or Jobs
// (CronJob), plus its selector, images, and conditions. An unknown workload
// returns the zero value.
func workloadDetail(objects map[string]runtime.Object, kind, namespace, name string) workloadSections {
	root, ok := objects[kind+"/"+namespace+"/"+name]
	if !ok || root == nil {
		return workloadSections{}
	}
	rootMeta, err := metaOf(root)
	if err != nil {
		return workloadSections{}
	}
	out := workloadSections{UID: rootMeta.GetUID()}

	// Intermediate owners: ReplicaSets under a Deployment, Jobs under a CronJob.
	type owner struct {
		kind, name string
		uid        types.UID
	}
	owners := []owner{{kind, name, out.UID}}
	var childKind string
	switch kind {
	case "Deployment":
		childKind = "ReplicaSet"
	case "CronJob":
		childKind = "Job"
	}
	type rsRow struct {
		fact     kit.Fact
		revision int
	}
	var sets []rsRow
	if childKind != "" {
		for key, obj := range objects {
			m, err := metaOf(obj)
			if err != nil || m.GetNamespace() != namespace || !hasKindPrefix(key, childKind) {
				continue
			}
			if !ownedBy(m, kind, name, out.UID) {
				continue
			}
			owners = append(owners, owner{childKind, m.GetName(), m.GetUID()})
			if rs, ok := obj.(*appsv1.ReplicaSet); ok {
				rev, _ := strconv.Atoi(rs.Annotations["deployment.kubernetes.io/revision"])
				desired := int32(1)
				if rs.Spec.Replicas != nil {
					desired = *rs.Spec.Replicas
				}
				value := strconv.Itoa(int(rs.Status.ReadyReplicas)) + "/" + strconv.Itoa(int(desired))
				if rev > 0 {
					value += " · revision " + strconv.Itoa(rev)
				}
				sets = append(sets, rsRow{kit.Fact{Label: rs.Name, Value: value}, rev})
			}
		}
	}
	sort.Slice(sets, func(i, j int) bool {
		if sets[i].revision != sets[j].revision {
			return sets[i].revision > sets[j].revision
		}
		return sets[i].fact.Label < sets[j].fact.Label
	})
	for _, s := range sets {
		out.ReplicaSets = append(out.ReplicaSets, s.fact)
	}

	for key, obj := range objects {
		pod, ok := obj.(*corev1.Pod)
		if !ok || pod.Namespace != namespace || !hasKindPrefix(key, "Pod") {
			continue
		}
		for _, o := range owners {
			if ownedBy(pod, o.kind, o.name, o.uid) {
				out.Pods = append(out.Pods, workloads.OwnedPod{
					Namespace: pod.Namespace, Name: pod.Name, Phase: string(pod.Status.Phase), Ready: readyCount(pod),
				})
				break
			}
		}
	}
	sort.Slice(out.Pods, func(i, j int) bool { return out.Pods[i].Name < out.Pods[j].Name })
	out.Spec = specFacts(root)
	return out
}

func hasKindPrefix(key, kind string) bool {
	return len(key) > len(kind) && key[:len(kind)] == kind && key[len(kind)] == '/'
}

func metaOf(obj runtime.Object) (metav1.Object, error) {
	acc, ok := obj.(metav1.Object)
	if !ok {
		return nil, errNoMeta
	}
	return acc, nil
}

var errNoMeta = errors.New("object has no metadata")

// specFacts is the selector, container images, and conditions of a workload.
func specFacts(obj runtime.Object) workloads.SpecFacts {
	var sel *metav1.LabelSelector
	var tmpl *corev1.PodTemplateSpec
	var conds []string
	appendCond := func(typ, status string) { conds = append(conds, typ+"="+status) }
	switch o := obj.(type) {
	case *appsv1.Deployment:
		sel, tmpl = o.Spec.Selector, &o.Spec.Template
		for _, c := range o.Status.Conditions {
			appendCond(string(c.Type), string(c.Status))
		}
	case *appsv1.ReplicaSet:
		sel, tmpl = o.Spec.Selector, &o.Spec.Template
		for _, c := range o.Status.Conditions {
			appendCond(string(c.Type), string(c.Status))
		}
	case *appsv1.DaemonSet:
		sel, tmpl = o.Spec.Selector, &o.Spec.Template
		for _, c := range o.Status.Conditions {
			appendCond(string(c.Type), string(c.Status))
		}
	case *appsv1.StatefulSet:
		sel, tmpl = o.Spec.Selector, &o.Spec.Template
		for _, c := range o.Status.Conditions {
			appendCond(string(c.Type), string(c.Status))
		}
	case *batchv1.Job:
		sel, tmpl = o.Spec.Selector, &o.Spec.Template
		for _, c := range o.Status.Conditions {
			appendCond(string(c.Type), string(c.Status))
		}
	case *batchv1.CronJob:
		tmpl = &o.Spec.JobTemplate.Spec.Template
	default:
		return workloads.SpecFacts{}
	}
	facts := workloads.SpecFacts{Conditions: conds}
	if sel != nil {
		facts.Selector = workloads.FormatSelector(sel.MatchLabels)
	}
	if tmpl != nil {
		for _, ctr := range tmpl.Spec.Containers {
			facts.Images = append(facts.Images, ctr.Image)
		}
	}
	return facts
}

// workloadProps are a workload's spec rows for its Properties: the pod
// Selector and Images as code chips, and for a scalable kind the replica
// count to scale to.
func (a *App) workloadProps(id cluster.Identity) []kit.Prop {
	a.mu.Lock()
	spec := workloadDetail(a.workloadObjects, id.Kind, id.Namespace, id.Name).Spec
	a.mu.Unlock()
	var props []kit.Prop
	if spec.Selector != "" {
		props = append(props, kit.Prop{Key: "Selector", Codes: strings.Split(spec.Selector, ",")})
	}
	if len(spec.Images) > 0 {
		props = append(props, kit.Prop{Key: "Images", Codes: spec.Images})
	}
	switch id.Kind {
	case "Deployment", "StatefulSet", "ReplicaSet":
		props = append(props, kit.Prop{
			Key:  "Scale to",
			Body: func(c *ui.Context, _ *ui.Theme) { ui.TextInput(c, &a.scaleTo).Label("Replicas").Width(80) },
			After: func(c *ui.Context, _ *ui.Theme) {
				if ui.Button(c, "Scale…").Clicked() {
					a.runAction(listRow{Namespace: id.Namespace, Name: id.Name, Identity: id}, "scale")
				}
			},
		})
	}
	return props
}

// drawWorkloadDetail is a workload's Conditions and, for a Deployment, its
// ReplicaSets as links. Everything comes from the watch, so no section can
// fail the others.
func (a *App) drawWorkloadDetail(c *ui.Context, t *ui.Theme, kind, namespace, name string) {
	a.mu.Lock()
	sections := workloadDetail(a.workloadObjects, kind, namespace, name)
	a.mu.Unlock()
	d := a.panelDensity(c)
	if conds := sections.Spec.Conditions; len(conds) > 0 {
		kit.Heading(c, t, "Conditions")
		rows := make([]kit.Prop, 0, len(conds))
		for _, cond := range conds {
			typ, status, _ := strings.Cut(cond, "=")
			rows = append(rows, kit.Prop{Key: typ, Value: status, Tone: statusTone(status)})
		}
		kit.Props(c, t, rows, d)
	}
	if len(sections.ReplicaSets) > 0 {
		kit.Heading(c, t, "ReplicaSets")
		rows := make([]kit.Prop, 0, len(sections.ReplicaSets))
		for _, rs := range sections.ReplicaSets {
			rows = append(rows, a.linkProp(rs.Value, "", mustIdentity("ReplicaSet", namespace, rs.Label)))
		}
		kit.Props(c, t, rows, d)
	}
}
