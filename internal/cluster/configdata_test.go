package cluster

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	k8sfake "k8s.io/client-go/kubernetes/fake"
)

func TestConfigMapData(t *testing.T) {
	cs := k8sfake.NewClientset(&corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: "cfg", Namespace: "ns"},
		Data:       map[string]string{"a": "1"},
		BinaryData: map[string][]byte{"blob": {1, 2, 3}},
	})
	s := &Session{cs: cs}
	got, err := s.ConfigMapData(context.Background(), "ns", "cfg")
	if err != nil {
		t.Fatal(err)
	}
	if got.Data["a"] != "1" || got.Binary["blob"] != 3 || len(got.Binary) != 1 {
		t.Fatalf("data = %+v", got)
	}
}

func secretClient() *k8sfake.Clientset {
	return k8sfake.NewClientset(&corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "db", Namespace: "ns"},
		Type:       corev1.SecretTypeOpaque,
		Data:       map[string][]byte{"user": []byte("admin"), "password": []byte("s3cr3t-value")},
	})
}

func TestSecretKeysCarryNoValues(t *testing.T) {
	for _, typ := range []reflect.Type{reflect.TypeOf(SecretInfo{}), reflect.TypeOf(SecretKey{})} {
		for i := range typ.NumField() {
			switch typ.Field(i).Name {
			case "Type", "Keys", "Name", "Size":
			default:
				t.Fatalf("%s has unexpected field %s", typ.Name(), typ.Field(i).Name)
			}
		}
	}
	s := &Session{cs: secretClient()}
	info, err := s.SecretKeys(context.Background(), "ns", "db")
	if err != nil {
		t.Fatal(err)
	}
	if info.Type != "Opaque" || len(info.Keys) != 2 || info.Keys[0] != (SecretKey{Name: "password", Size: 12}) || info.Keys[1].Name != "user" {
		t.Fatalf("info = %+v", info)
	}
	if strings.Contains(fmt.Sprintf("%#v", info), "s3cr3t") {
		t.Fatal("SecretKeys returned a value")
	}
}

func TestSecretValueRevealsOneKey(t *testing.T) {
	s := &Session{cs: secretClient()}
	v, err := s.SecretValue(context.Background(), "ns", "db", "password")
	if err != nil || v != "s3cr3t-value" {
		t.Fatalf("value = %q err = %v", v, err)
	}
	_, err = s.SecretValue(context.Background(), "ns", "db", "missing")
	if err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error(), "s3cr3t") || strings.Contains(err.Error(), "admin") {
		t.Fatalf("missing-key error leaked a value: %v", err)
	}
}
