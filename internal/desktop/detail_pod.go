package desktop

import (
	"fmt"
	"strconv"
	"strings"

	corev1 "k8s.io/api/core/v1"

	"github.com/dacsang97/nakube/internal/cluster"
	kit "github.com/dacsang97/nakube/internal/ui"
)

const maxEnvValue = 80

// podDetailGroups builds the read-only sections of a pod detail panel from
// the watched pod: conditions, then per container env, mounts and probes,
// then tolerations. A secretKeyRef is shown as a reference and never
// resolved. Empty sections are left out.
func podDetailGroups(pod *corev1.Pod) []kit.Group {
	var groups []kit.Group
	if len(pod.Status.Conditions) > 0 {
		facts := make([]kit.Fact, len(pod.Status.Conditions))
		for i, cond := range pod.Status.Conditions {
			value := string(cond.Status)
			if cond.Reason != "" {
				value += " · " + cond.Reason
			}
			tone := kit.ToneNone
			switch cond.Status {
			case corev1.ConditionTrue:
				tone = kit.ToneOK
			case corev1.ConditionFalse:
				tone = kit.ToneWarn
			}
			facts[i] = kit.Fact{Label: string(cond.Type), Value: value, Tone: tone}
		}
		groups = append(groups, kit.Group{Title: "Conditions", Facts: facts})
	}
	containers := append(append([]corev1.Container(nil), pod.Spec.InitContainers...), pod.Spec.Containers...)
	for _, ctr := range containers {
		if lines := envLines(ctr.Env, ctr.EnvFrom); len(lines) > 0 {
			groups = append(groups, kit.Group{Title: "Env · " + ctr.Name, Lines: lines})
		}
		if lines := mountLines(ctr.VolumeMounts); len(lines) > 0 {
			groups = append(groups, kit.Group{Title: "Mounts · " + ctr.Name, Lines: lines})
		}
		if lines := probeLines(ctr); len(lines) > 0 {
			groups = append(groups, kit.Group{Title: "Probes · " + ctr.Name, Lines: lines})
		}
	}
	if lines := tolerationLines(pod.Spec.Tolerations); len(lines) > 0 {
		groups = append(groups, kit.Group{Title: "Tolerations", Lines: lines})
	}
	return groups
}

func envLines(env []corev1.EnvVar, from []corev1.EnvFromSource) []string {
	var lines []string
	for _, e := range env {
		switch {
		case e.ValueFrom == nil:
			lines = append(lines, e.Name+"="+clip(e.Value, maxEnvValue))
		case e.ValueFrom.SecretKeyRef != nil:
			ref := e.ValueFrom.SecretKeyRef
			lines = append(lines, e.Name+" ← secret "+ref.Name+"/"+ref.Key)
		case e.ValueFrom.ConfigMapKeyRef != nil:
			ref := e.ValueFrom.ConfigMapKeyRef
			lines = append(lines, e.Name+" ← configMap "+ref.Name+"/"+ref.Key)
		case e.ValueFrom.FieldRef != nil:
			lines = append(lines, e.Name+" ← field "+e.ValueFrom.FieldRef.FieldPath)
		case e.ValueFrom.ResourceFieldRef != nil:
			lines = append(lines, e.Name+" ← resource "+e.ValueFrom.ResourceFieldRef.Resource)
		default:
			lines = append(lines, e.Name+" ← "+dash)
		}
	}
	for _, f := range from {
		switch {
		case f.SecretRef != nil:
			lines = append(lines, "all keys ← secret "+f.SecretRef.Name)
		case f.ConfigMapRef != nil:
			lines = append(lines, "all keys ← configMap "+f.ConfigMapRef.Name)
		}
	}
	return lines
}

func clip(s string, n int) string {
	s = strings.ReplaceAll(s, "\n", "⏎")
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

func mountLines(mounts []corev1.VolumeMount) []string {
	lines := make([]string, len(mounts))
	for i, m := range mounts {
		lines[i] = m.Name + " → " + m.MountPath
		if m.SubPath != "" {
			lines[i] += " (" + m.SubPath + ")"
		}
		if m.ReadOnly {
			lines[i] += " · read-only"
		}
	}
	return lines
}

func probeLines(ctr corev1.Container) []string {
	var lines []string
	for _, p := range []struct {
		name  string
		probe *corev1.Probe
	}{{"readiness", ctr.ReadinessProbe}, {"liveness", ctr.LivenessProbe}, {"startup", ctr.StartupProbe}} {
		if p.probe != nil {
			lines = append(lines, p.name+": "+probeText(p.probe))
		}
	}
	return lines
}

func probeText(p *corev1.Probe) string {
	var action string
	switch {
	case p.HTTPGet != nil:
		scheme := strings.ToLower(string(p.HTTPGet.Scheme))
		if scheme == "" {
			scheme = "http"
		}
		action = "GET " + scheme + "://:" + p.HTTPGet.Port.String() + p.HTTPGet.Path
	case p.TCPSocket != nil:
		action = "tcp :" + p.TCPSocket.Port.String()
	case p.Exec != nil:
		action = "exec " + strings.Join(p.Exec.Command, " ")
	case p.GRPC != nil:
		action = "grpc :" + strconv.Itoa(int(p.GRPC.Port))
	default:
		action = dash
	}
	parts := []string{action}
	if p.PeriodSeconds > 0 {
		parts = append(parts, "every "+strconv.Itoa(int(p.PeriodSeconds))+"s")
	}
	if p.TimeoutSeconds > 0 {
		parts = append(parts, "timeout "+strconv.Itoa(int(p.TimeoutSeconds))+"s")
	}
	if p.FailureThreshold > 0 {
		parts = append(parts, "failure "+strconv.Itoa(int(p.FailureThreshold)))
	}
	return strings.Join(parts, " · ")
}

func tolerationLines(tols []corev1.Toleration) []string {
	lines := make([]string, len(tols))
	for i, t := range tols {
		key := t.Key
		if key == "" {
			key = "*"
		}
		line := key
		if t.Operator == corev1.TolerationOpEqual || (t.Operator == "" && t.Value != "") {
			line += "=" + t.Value
		}
		if t.Effect != "" {
			line += ":" + string(t.Effect)
		}
		if t.TolerationSeconds != nil {
			line += fmt.Sprintf(" for %ds", *t.TolerationSeconds)
		}
		lines[i] = line
	}
	return lines
}

// containerUsageCells formats one container's sample from a pod sample. A
// container the API omitted reads as em dashes, never zero.
func containerUsageCells(usage map[string]cluster.PodUsage, namespace, pod, container string) (string, string) {
	sample, ok := usage[namespace+"/"+pod]
	if !ok {
		return dash, dash
	}
	for _, c := range sample.Containers {
		if c.Name == container {
			return kit.MilliText(c.CPUMilli), kit.ByteText(c.MemoryBytes)
		}
	}
	return dash, dash
}
