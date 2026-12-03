package desktop

import "strings"

// resourceTemplate is one starting point for a new object. Namespaced
// templates omit metadata.namespace so apply places them in the context's
// default namespace, unless one namespace is selected in the filter.
type resourceTemplate struct {
	Name       string
	Namespaced bool
	body       string // everything after metadata
	head       string // apiVersion and kind lines
	meta       string // extra metadata lines after name/namespace
}

var resourceTemplates = []resourceTemplate{
	{Name: "Namespace", head: "apiVersion: v1\nkind: Namespace\n"},
	{Name: "ConfigMap", Namespaced: true, head: "apiVersion: v1\nkind: ConfigMap\n", body: "data:\n  key: value\n"},
	{Name: "Secret", Namespaced: true, head: "apiVersion: v1\nkind: Secret\n", body: "type: Opaque\nstringData:\n  password: change-me\n"},
	{Name: "Deployment", Namespaced: true, head: "apiVersion: apps/v1\nkind: Deployment\n", meta: "  labels:\n    app: example\n", body: `spec:
  replicas: 1
  selector:
    matchLabels:
      app: example
  template:
    metadata:
      labels:
        app: example
    spec:
      containers:
        - name: app
          image: nginx:stable
          ports:
            - containerPort: 80
`},
	{Name: "Service", Namespaced: true, head: "apiVersion: v1\nkind: Service\n", body: `spec:
  selector:
    app: example
  ports:
    - port: 80
      targetPort: 80
`},
	{Name: "Job", Namespaced: true, head: "apiVersion: batch/v1\nkind: Job\n", body: `spec:
  backoffLimit: 1
  template:
    spec:
      restartPolicy: Never
      containers:
        - name: job
          image: busybox:stable
          command: ["sh", "-c", "echo hello"]
`},
	{Name: "CronJob", Namespaced: true, head: "apiVersion: batch/v1\nkind: CronJob\n", body: `spec:
  schedule: "0 * * * *"
  jobTemplate:
    spec:
      template:
        spec:
          restartPolicy: Never
          containers:
            - name: job
              image: busybox:stable
              command: ["sh", "-c", "date"]
`},
	{Name: "Ingress", Namespaced: true, head: "apiVersion: networking.k8s.io/v1\nkind: Ingress\n", body: `spec:
  rules:
    - host: example.local
      http:
        paths:
          - path: /
            pathType: Prefix
            backend:
              service:
                name: example
                port:
                  number: 80
`},
	{Name: "PVC", Namespaced: true, head: "apiVersion: v1\nkind: PersistentVolumeClaim\n", body: `spec:
  accessModes: ["ReadWriteOnce"]
  resources:
    requests:
      storage: 1Gi
`},
}

// templateNames lists the picker entries in order.
func templateNames() []string {
	out := make([]string, len(resourceTemplates))
	for i, t := range resourceTemplates {
		out[i] = t.Name
	}
	return out
}

// templateBody renders a template. namespace is written only for
// namespaced templates and only when non-empty; otherwise apply defaults
// it. ok is false for an unknown name.
func templateBody(name, namespace string) (string, bool) {
	for _, t := range resourceTemplates {
		if t.Name != name {
			continue
		}
		var b strings.Builder
		b.WriteString(t.head)
		b.WriteString("metadata:\n  name: example\n")
		if t.Namespaced && namespace != "" {
			b.WriteString("  namespace: " + namespace + "\n")
		}
		b.WriteString(t.meta)
		b.WriteString(t.body)
		return b.String(), true
	}
	return "", false
}

// blankCreateBody is the editor text before a template is chosen.
const blankCreateBody = "# Pick a template above, or paste YAML. Separate several objects with ---\n"
