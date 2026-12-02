package desktop

import (
	"strings"
	"time"
	"unicode"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/dacsang97/nakube/internal/cluster"
)

// Kind is one generic sidebar destination. Overview, workloads, Helm, Argo,
// Istio, and port-forwards are not in this map. Kind names the object kind
// for actions; Cluster marks a cluster-scoped resource, which ignores the
// namespace filter.
type Kind struct {
	ID      string
	Kind    string
	GVR     schema.GroupVersionResource
	Cluster bool
}

func gvr(group, version, resource string) schema.GroupVersionResource {
	return schema.GroupVersionResource{Group: group, Version: version, Resource: resource}
}

// GenericKinds is the locked long tail. A missing id fails the sidebar test.
func GenericKinds() []Kind {
	return []Kind{
		{ID: "nodes", Kind: "Node", GVR: gvr("", "v1", "nodes"), Cluster: true},
		{ID: "events", Kind: "Event", GVR: gvr("", "v1", "events")},
		{ID: "namespaces", Kind: "Namespace", GVR: gvr("", "v1", "namespaces"), Cluster: true},
		{ID: "leases", Kind: "Lease", GVR: gvr("coordination.k8s.io", "v1", "leases")},
		{ID: "services", Kind: "Service", GVR: gvr("", "v1", "services")},
		{ID: "ingresses", Kind: "Ingress", GVR: gvr("networking.k8s.io", "v1", "ingresses")},
		{ID: "endpointslices", Kind: "EndpointSlice", GVR: gvr("discovery.k8s.io", "v1", "endpointslices")},
		{ID: "networkpolicies", Kind: "NetworkPolicy", GVR: gvr("networking.k8s.io", "v1", "networkpolicies")},
		{ID: "ingressclasses", Kind: "IngressClass", GVR: gvr("networking.k8s.io", "v1", "ingressclasses"), Cluster: true},
		{ID: "configmaps", Kind: "ConfigMap", GVR: gvr("", "v1", "configmaps")},
		{ID: "secrets", Kind: "Secret", GVR: gvr("", "v1", "secrets")},
		{ID: "horizontalpodautoscalers", Kind: "HorizontalPodAutoscaler", GVR: gvr("autoscaling", "v2", "horizontalpodautoscalers")},
		{ID: "limitranges", Kind: "LimitRange", GVR: gvr("", "v1", "limitranges")},
		{ID: "resourcequotas", Kind: "ResourceQuota", GVR: gvr("", "v1", "resourcequotas")},
		{ID: "poddisruptionbudgets", Kind: "PodDisruptionBudget", GVR: gvr("policy", "v1", "poddisruptionbudgets")},
		{ID: "persistentvolumes", Kind: "PersistentVolume", GVR: gvr("", "v1", "persistentvolumes"), Cluster: true},
		{ID: "persistentvolumeclaims", Kind: "PersistentVolumeClaim", GVR: gvr("", "v1", "persistentvolumeclaims")},
		{ID: "volumeattachments", Kind: "VolumeAttachment", GVR: gvr("storage.k8s.io", "v1", "volumeattachments"), Cluster: true},
		{ID: "storageclasses", Kind: "StorageClass", GVR: gvr("storage.k8s.io", "v1", "storageclasses"), Cluster: true},
		{ID: "csidrivers", Kind: "CSIDriver", GVR: gvr("storage.k8s.io", "v1", "csidrivers"), Cluster: true},
		{ID: "csinodes", Kind: "CSINode", GVR: gvr("storage.k8s.io", "v1", "csinodes"), Cluster: true},
		{ID: "serviceaccounts", Kind: "ServiceAccount", GVR: gvr("", "v1", "serviceaccounts")},
		{ID: "roles", Kind: "Role", GVR: gvr("rbac.authorization.k8s.io", "v1", "roles")},
		{ID: "rolebindings", Kind: "RoleBinding", GVR: gvr("rbac.authorization.k8s.io", "v1", "rolebindings")},
		{ID: "clusterroles", Kind: "ClusterRole", GVR: gvr("rbac.authorization.k8s.io", "v1", "clusterroles"), Cluster: true},
		{ID: "clusterrolebindings", Kind: "ClusterRoleBinding", GVR: gvr("rbac.authorization.k8s.io", "v1", "clusterrolebindings"), Cluster: true},
		{ID: "crds", Kind: "CustomResourceDefinition", GVR: gvr("apiextensions.k8s.io", "v1", "customresourcedefinitions"), Cluster: true},
		{ID: "priorityclasses", Kind: "PriorityClass", GVR: gvr("scheduling.k8s.io", "v1", "priorityclasses"), Cluster: true},
		{ID: "runtimeclasses", Kind: "RuntimeClass", GVR: gvr("node.k8s.io", "v1", "runtimeclasses"), Cluster: true},
		{ID: "mutatingwebhookconfigurations", Kind: "MutatingWebhookConfiguration", GVR: gvr("admissionregistration.k8s.io", "v1", "mutatingwebhookconfigurations"), Cluster: true},
		{ID: "validatingwebhookconfigurations", Kind: "ValidatingWebhookConfiguration", GVR: gvr("admissionregistration.k8s.io", "v1", "validatingwebhookconfigurations"), Cluster: true},
		{ID: "validatingadmissionpolicies", Kind: "ValidatingAdmissionPolicy", GVR: gvr("admissionregistration.k8s.io", "v1", "validatingadmissionpolicies"), Cluster: true},
		{ID: "validatingadmissionpolicybindings", Kind: "ValidatingAdmissionPolicyBinding", GVR: gvr("admissionregistration.k8s.io", "v1", "validatingadmissionpolicybindings"), Cluster: true},
	}
}

// LookupKind returns the GVR for a generic sidebar id. CRD screens need the
// discovered version; see App.kindForScreen.
func LookupKind(id string) (Kind, bool) {
	for _, kind := range GenericKinds() {
		if kind.ID == id {
			return kind, true
		}
	}
	return Kind{}, false
}

const crScreenPrefix = "cr/"

// crScreenID is the screen id of one CRD's instance list:
// "cr/<plural>.<group>", the CRD's own name.
func crScreenID(info cluster.CRDInfo) string {
	return crScreenPrefix + info.Plural + "." + info.Group
}

// crScreenParts splits "cr/<plural>.<group>". ok is false for other ids.
func crScreenParts(id string) (plural, group string, ok bool) {
	rest, found := strings.CutPrefix(id, crScreenPrefix)
	if !found {
		return "", "", false
	}
	plural, group, found = strings.Cut(rest, ".")
	if !found || plural == "" || group == "" {
		return "", "", false
	}
	return plural, group, true
}

// crScreenLabel names a CRD screen from its id alone: "Widgets
// (example.com)". It is pure, so labelFor can use it without App state.
func crScreenLabel(id string) (string, bool) {
	plural, group, ok := crScreenParts(id)
	if !ok {
		return "", false
	}
	r := []rune(plural)
	r[0] = unicode.ToUpper(r[0])
	return string(r) + " (" + group + ")", true
}

// kindForCRD maps a discovered CRD to a screen kind.
func kindForCRD(info cluster.CRDInfo) Kind {
	return Kind{ID: crScreenID(info), Kind: info.Kind, GVR: info.GVR(), Cluster: !info.Namespaced}
}

// kindForScreenLocked resolves a generic or CRD screen id. Callers hold a.mu.
func (a *App) kindForScreenLocked(id string) (Kind, bool) {
	if kind, ok := LookupKind(id); ok {
		return kind, true
	}
	if _, _, ok := crScreenParts(id); !ok {
		return Kind{}, false
	}
	for _, info := range a.crds {
		if crScreenID(info) == id && info.Version != "" {
			return kindForCRD(info), true
		}
	}
	return Kind{}, false
}

// Row is the generic table row. Secret data is not a field.
type Row struct {
	Name      string
	Namespace string
	Age       time.Duration
}

// RowFromObject builds a table row. It reads only name, namespace, and age.
func RowFromObject(obj *unstructured.Unstructured, now time.Time) Row {
	if obj == nil {
		return Row{}
	}
	created := obj.GetCreationTimestamp().Time
	age := time.Duration(0)
	if !created.IsZero() {
		age = now.Sub(created)
	}
	return Row{Name: obj.GetName(), Namespace: obj.GetNamespace(), Age: age}
}
