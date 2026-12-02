package cluster

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic/fake"
	clienttesting "k8s.io/client-go/testing"
	"sigs.k8s.io/yaml"
)

const multiDocYAML = `# leading comment
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: one
data:
  marker: body-marker-one
---
# only a comment
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: two
  namespace: explicit
data:
  marker: body-marker-two
---

---
apiVersion: v1
kind: Namespace
metadata:
  name: three
`

type patchRecord struct {
	namespace, name string
	dryRun          bool
	body            map[string]any
}

func notFoundErr(resource, name string) error {
	return apierrors.NewNotFound(schema.GroupResource{Resource: resource}, name)
}

// applyFixture records SSA patches. failName makes the patch of that object
// fail.
func applyFixture(t *testing.T, defaultNS, failName string) (*Session, *[]patchRecord) {
	t.Helper()
	var mu sync.Mutex
	var got []patchRecord
	dyn := fake.NewSimpleDynamicClient(runtime.NewScheme())
	dyn.PrependReactor("get", "*", func(action clienttesting.Action) (bool, runtime.Object, error) {
		return true, nil, notFoundErr(action.GetResource().Resource, action.(clienttesting.GetAction).GetName())
	})
	dyn.PrependReactor("patch", "*", func(action clienttesting.Action) (bool, runtime.Object, error) {
		p := action.(clienttesting.PatchActionImpl)
		var body map[string]any
		if err := yaml.Unmarshal(p.GetPatch(), &body); err != nil {
			t.Errorf("patch body: %v", err)
		}
		mu.Lock()
		got = append(got, patchRecord{namespace: p.GetNamespace(), name: p.GetName(), dryRun: len(p.GetPatchOptions().DryRun) > 0, body: body})
		mu.Unlock()
		if p.GetName() == failName {
			return true, nil, errors.New("admission webhook denied the request")
		}
		return true, &unstructured.Unstructured{Object: body}, nil
	})
	return &Session{dyn: dyn, namespace: defaultNS}, &got
}

func TestSplitDocumentsSkipsEmptyAndCommentOnly(t *testing.T) {
	docs, err := SplitDocuments(multiDocYAML)
	if err != nil {
		t.Fatal(err)
	}
	if len(docs) != 3 || !strings.Contains(docs[0], "name: one") || !strings.Contains(docs[1], "name: two") || !strings.Contains(docs[2], "name: three") {
		t.Fatalf("docs = %q", docs)
	}
	if one, _ := SplitDocuments("kind: ConfigMap\n"); len(one) != 1 {
		t.Fatalf("a body without separators gave %d documents", len(one))
	}
}

func TestApplyDefaultsNamespace(t *testing.T) {
	for _, c := range []struct{ sessionNS, want string }{{"team", "team"}, {"", "default"}} {
		s, got := applyFixture(t, c.sessionNS, "")
		body := "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: one\n"
		preview, err := s.DryRunApply(context.Background(), body)
		if err != nil {
			t.Fatal(err)
		}
		if preview.Identity.Namespace != c.want {
			t.Fatalf("preview namespace = %q, want %q", preview.Identity.Namespace, c.want)
		}
		// The identity the dialog captured from the preview must still match
		// the same body, which has no namespace.
		if err := s.Apply(context.Background(), preview.Identity, body); err != nil {
			t.Fatal(err)
		}
		for _, p := range *got {
			meta, _ := p.body["metadata"].(map[string]any)
			if p.namespace != c.want || meta["namespace"] != c.want {
				t.Fatalf("patch went to %q with body namespace %v, want %q", p.namespace, meta["namespace"], c.want)
			}
		}
	}
}

func TestApplyRefusesNamespaceOnClusterScopedKind(t *testing.T) {
	s, got := applyFixture(t, "team", "")
	_, err := s.DryRunApply(context.Background(), "apiVersion: v1\nkind: Namespace\nmetadata:\n  name: x\n  namespace: team\n")
	if err == nil || len(*got) != 0 {
		t.Fatalf("err=%v patches=%d", err, len(*got))
	}
}

func TestDryRunApplyAllPreviewsInOrder(t *testing.T) {
	s, got := applyFixture(t, "team", "")
	previews, err := s.DryRunApplyAll(context.Background(), multiDocYAML)
	if err != nil {
		t.Fatal(err)
	}
	want := []Identity{
		{GVR: builtinKindGVR["ConfigMap"], Kind: "ConfigMap", Namespace: "team", Name: "one"},
		{GVR: builtinKindGVR["ConfigMap"], Kind: "ConfigMap", Namespace: "explicit", Name: "two"},
		{GVR: builtinKindGVR["Namespace"], Kind: "Namespace", Name: "three"},
	}
	if len(previews) != len(want) {
		t.Fatalf("previews = %+v", previews)
	}
	for i := range want {
		if previews[i].Identity != want[i] || previews[i].Action != "create" {
			t.Fatalf("preview %d = %+v, want %+v", i, previews[i], want[i])
		}
	}
	for _, p := range *got {
		if !p.dryRun {
			t.Fatalf("dry run wrote %s/%s", p.namespace, p.name)
		}
	}
}

func TestApplyAllRefusesCountMismatchBeforeWriting(t *testing.T) {
	s, got := applyFixture(t, "team", "")
	n, err := s.ApplyAll(context.Background(), []Identity{{Kind: "ConfigMap", Namespace: "team", Name: "one"}}, multiDocYAML)
	if err == nil || n != 0 || len(*got) != 0 {
		t.Fatalf("applied=%d err=%v patches=%d", n, err, len(*got))
	}
}

func TestApplyAllRefusesStaleIdentityBeforeWriting(t *testing.T) {
	s, got := applyFixture(t, "team", "")
	ids := []Identity{
		{Kind: "ConfigMap", Namespace: "team", Name: "one"},
		{Kind: "ConfigMap", Namespace: "explicit", Name: "renamed"},
		{Kind: "Namespace", Name: "three"},
	}
	n, err := s.ApplyAll(context.Background(), ids, multiDocYAML)
	if err == nil || n != 0 || len(*got) != 0 || !strings.Contains(err.Error(), "document 1") {
		t.Fatalf("applied=%d err=%v patches=%d", n, err, len(*got))
	}
}

func TestApplyAllReportsPartialProgress(t *testing.T) {
	s, got := applyFixture(t, "team", "two")
	ids := []Identity{
		{Kind: "ConfigMap", Namespace: "team", Name: "one"},
		{Kind: "ConfigMap", Namespace: "explicit", Name: "two"},
		{Kind: "Namespace", Name: "three"},
	}
	n, err := s.ApplyAll(context.Background(), ids, multiDocYAML)
	if n != 1 || err == nil || !strings.Contains(err.Error(), "document 1") {
		t.Fatalf("applied=%d err=%v", n, err)
	}
	if len(*got) != 2 {
		t.Fatalf("patches = %d; the third document was written after a failure", len(*got))
	}
	if strings.Contains(err.Error(), "body-marker") {
		t.Fatalf("error leaked document text: %v", err)
	}
}
