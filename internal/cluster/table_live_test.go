//go:build live

package cluster

import (
	"fmt"
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/intstr"
)

const secretMarker = "s3cr3t-live-marker-9f2c"

func TestLiveTableColumns(t *testing.T) {
	s := liveSession(t)
	ns := liveNamespace(t, s)
	requireTestNamespace(t, ns)
	cs := liveClient(t, s)
	ctx := liveCtx(t, 90*time.Second)

	secretMeta := liveMeta("nk-secret")
	secretMeta.Annotations = map[string]string{
		lastAppliedAnnotation: `{"data":{"token":"` + secretMarker + `"}}`,
	}
	replicas := int32(0)
	fixtures := []error{
		func() error {
			_, err := cs.CoreV1().ConfigMaps(ns).Create(ctx, &corev1.ConfigMap{ObjectMeta: liveMeta("nk-config"), Data: map[string]string{"k": "v"}}, metav1.CreateOptions{})
			return err
		}(),
		func() error {
			_, err := cs.CoreV1().Secrets(ns).Create(ctx, &corev1.Secret{ObjectMeta: secretMeta, Data: map[string][]byte{"token": []byte(secretMarker)}}, metav1.CreateOptions{})
			return err
		}(),
		func() error {
			_, err := cs.AppsV1().Deployments(ns).Create(ctx, &appsv1.Deployment{
				ObjectMeta: liveMeta("nk-demo"),
				Spec: appsv1.DeploymentSpec{
					Replicas: &replicas,
					Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "nk-demo"}},
					Template: corev1.PodTemplateSpec{
						ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "nk-demo"}},
						Spec:       corev1.PodSpec{Containers: []corev1.Container{pauseContainer("c")}},
					},
				},
			}, metav1.CreateOptions{})
			return err
		}(),
		func() error {
			_, err := cs.CoreV1().Services(ns).Create(ctx, &corev1.Service{
				ObjectMeta: liveMeta("nk-svc"),
				Spec: corev1.ServiceSpec{
					Selector: map[string]string{"app": "nk-demo"},
					Ports:    []corev1.ServicePort{{Port: 80, TargetPort: intstr.FromInt32(80)}},
				},
			}, metav1.CreateOptions{})
			return err
		}(),
		func() error {
			_, err := cs.CoreV1().PersistentVolumeClaims(ns).Create(ctx, &corev1.PersistentVolumeClaim{
				ObjectMeta: liveMeta("nk-pvc"),
				Spec: corev1.PersistentVolumeClaimSpec{
					AccessModes: []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
					Resources: corev1.VolumeResourceRequirements{
						Requests: corev1.ResourceList{corev1.ResourceStorage: resource.MustParse("1Mi")},
					},
				},
			}, metav1.CreateOptions{})
			return err
		}(),
	}
	for i, err := range fixtures {
		if err != nil {
			t.Fatalf("fixture %d: %v", i, err)
		}
	}

	cases := []struct {
		gvr  schema.GroupVersionResource
		name string
	}{
		{gvrConfigMaps, "nk-config"},
		{gvrSecrets, "nk-secret"},
		{gvrDeployments, "nk-demo"},
		{gvrServices, "nk-svc"},
		{gvrPVCs, "nk-pvc"},
	}
	for _, tc := range cases {
		t.Run(tc.gvr.Resource, func(t *testing.T) {
			table, err := s.ListTable(ctx, tc.gvr, ns)
			if err != nil {
				t.Fatal(err)
			}
			if len(table.Columns) == 0 {
				t.Fatal("no columns")
			}
			found := false
			for _, row := range table.Rows {
				if row.Namespace != ns {
					t.Errorf("row %s/%s leaked from outside %s", row.Namespace, row.Name, ns)
				}
				if row.Name == tc.name {
					found = true
					if len(row.Cells) != len(table.Columns) {
						t.Errorf("cells %d != columns %d", len(row.Cells), len(table.Columns))
					}
				}
			}
			if !found {
				t.Fatalf("%s not listed in %v", tc.name, table.Rows)
			}
			if dump := fmt.Sprintf("%#v", table); strings.Contains(dump, secretMarker) {
				t.Fatalf("secret value reached the %s table", tc.gvr.Resource)
			}
		})
	}

	// A cluster-wide list sees other namespaces; the scoped list above did not.
	all, err := s.ListTable(ctx, gvrConfigMaps, "")
	if err != nil {
		t.Fatal(err)
	}
	outside := false
	for _, row := range all.Rows {
		if row.Namespace != ns {
			outside = true
		}
	}
	if !outside {
		t.Fatal("cluster-wide list returned only the test namespace")
	}
}
