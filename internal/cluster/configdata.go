package cluster

import (
	"context"
	"fmt"
	"sort"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// ConfigData is a ConfigMap's contents. Binary maps each binaryData key to
// its byte length; the bytes themselves are not returned.
type ConfigData struct {
	// Meta is the ConfigMap's metadata: its creation time, labels and
	// annotations for the drawer's Properties.
	Meta   metav1.ObjectMeta
	Data   map[string]string
	Binary map[string]int
}

// SecretKey is one Secret key and its decoded byte length. It has no value.
type SecretKey struct {
	Name string
	Size int
}

// SecretInfo is a Secret's type and keys, sorted by name. It has no values.
type SecretInfo struct {
	Type string
	Keys []SecretKey
}

// ConfigMapData reads one ConfigMap. ConfigMaps are not secret, so string
// data is returned as is; binary data is reported by length only. It does
// not write.
func (s *Session) ConfigMapData(ctx context.Context, namespace, name string) (ConfigData, error) {
	cs, err := s.clientset()
	if err != nil {
		return ConfigData{}, err
	}
	cm, err := cs.CoreV1().ConfigMaps(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return ConfigData{}, err
	}
	out := ConfigData{Meta: cm.ObjectMeta, Data: make(map[string]string, len(cm.Data)), Binary: make(map[string]int, len(cm.BinaryData))}
	for k, v := range cm.Data {
		out.Data[k] = v
	}
	for k, v := range cm.BinaryData {
		out.Binary[k] = len(v)
	}
	return out, nil
}

// SecretKeys lists a Secret's keys and sizes. No value leaves this call;
// SecretValue reads one key on an explicit reveal. It does not write.
func (s *Session) SecretKeys(ctx context.Context, namespace, name string) (SecretInfo, error) {
	cs, err := s.clientset()
	if err != nil {
		return SecretInfo{}, err
	}
	sec, err := cs.CoreV1().Secrets(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return SecretInfo{}, err
	}
	out := SecretInfo{Type: string(sec.Type), Keys: make([]SecretKey, 0, len(sec.Data))}
	for k, v := range sec.Data {
		out.Keys = append(out.Keys, SecretKey{Name: k, Size: len(v)})
	}
	sort.Slice(out.Keys, func(i, j int) bool { return out.Keys[i].Name < out.Keys[j].Name })
	return out, nil
}

// SecretValue returns one decoded Secret value. Callers invoke it only on
// an explicit reveal and must not log or cache the result. A missing key
// returns an error that names the key and carries no value. It does not
// write.
func (s *Session) SecretValue(ctx context.Context, namespace, name, key string) (string, error) {
	cs, err := s.clientset()
	if err != nil {
		return "", err
	}
	sec, err := cs.CoreV1().Secrets(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return "", err
	}
	v, ok := sec.Data[key]
	if !ok {
		return "", fmt.Errorf("key %q not found", key)
	}
	return string(v), nil
}
