package desktop

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/yaml"

	"github.com/dacsang97/nakube/internal/cluster"
	"github.com/dacsang97/nakube/internal/views/manifest"
)

const demoConfigMap = "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: demo\n  namespace: ns\ndata:\n  k: v\n"

var demoID = cluster.Identity{Kind: "ConfigMap", Namespace: "ns", Name: "demo"}

// swapYAMLCalls replaces the YAML screen's cluster calls for one test.
func swapYAMLCalls(t *testing.T) {
	t.Helper()
	one, all, dOne, dAll := applyOne, applyAll, dryRunOne, dryRunAll
	t.Cleanup(func() { applyOne, applyAll, dryRunOne, dryRunAll = one, all, dOne, dAll })
}

// yamlEditor opens a YAML detail tab under a configmaps list tab and puts
// screen in it, without a GetYAML fetch.
func yamlEditor(t *testing.T, a *App, screen *yamlScreen) (parent, editorTab string) {
	t.Helper()
	a.showScreen("configmaps", false)
	parent = a.active
	a.openDetail("yaml", screen.Identity.Kind, screen.Identity.Namespace, screen.Identity.Name, "editor")
	a.mode = "yaml"
	a.yaml = screen
	a.stash()
	return parent, a.active
}

func waitFor(t *testing.T, a *App, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		a.mu.Lock()
		done := ok()
		a.mu.Unlock()
		if done {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func confirmedScreen(body string) *yamlScreen {
	return &yamlScreen{
		Identity: demoID,
		State:    newYAMLState(body),
		Loaded:   body,
		Confirm:  OpenYAML(&cluster.ApplyPreview{Identity: demoID}, body),
	}
}

func TestMaskedSecretBlocksDryRunAndApply(t *testing.T) {
	swapYAMLCalls(t)
	var calls atomic.Int32
	dryRunOne = func(*cluster.Session, context.Context, string) (*cluster.ApplyPreview, error) {
		calls.Add(1)
		return &cluster.ApplyPreview{Identity: cluster.Identity{Kind: "Secret", Namespace: "ns", Name: "db"}}, nil
	}
	applyOne = func(*cluster.Session, context.Context, cluster.Identity, string) error {
		calls.Add(1)
		return nil
	}
	a := isolatedApp(t)
	body := "apiVersion: v1\nkind: Secret\nmetadata:\n  name: db\n  namespace: ns\ndata:\n  password: \"***\"\n"
	screen := &yamlScreen{
		Identity: cluster.Identity{Kind: "Secret", Namespace: "ns", Name: "db"}, State: newYAMLState(body), Loaded: body,
		Confirm: YAMLConfirm{Open: true, Identity: cluster.Identity{Kind: "Secret", Namespace: "ns", Name: "db"}},
	}
	yamlEditor(t, a, screen)

	tt := ui.NewTester(func(c *ui.Context) { a.drawYAML(c, c.Theme()) }, 1000, 700)
	if !tt.HasText(manifest.MaskedNotice) {
		t.Fatalf("masked notice missing: %v", tt.Texts())
	}
	a.dryRunYAML()
	a.applyYAMLAsync()
	time.Sleep(50 * time.Millisecond)
	if calls.Load() != 0 {
		t.Fatalf("a masked Secret reached the cluster %d times", calls.Load())
	}

	a.secretReveal = true
	a.dryRunYAML()
	waitFor(t, a, "revealed dry run", func() bool { return calls.Load() == 1 && !screen.Pending })
}

func TestFailedApplyKeepsEditorOpen(t *testing.T) {
	a := isolatedApp(t) // no context: the real Apply fails fast
	screen := confirmedScreen(demoConfigMap)
	_, editorTab := yamlEditor(t, a, screen)
	a.applyYAMLAsync()
	waitFor(t, a, "apply result", func() bool { return !screen.Applying })
	a.mu.Lock()
	errText, done := screen.Err, screen.Done
	a.mu.Unlock()
	if errText == "" || done {
		t.Fatalf("err=%q done=%v", errText, done)
	}
	tt := ui.NewTester(func(c *ui.Context) { a.drawYAML(c, c.Theme()) }, 1000, 700)
	if !tt.HasText(errText) || a.active != editorTab || a.yaml != screen {
		t.Fatalf("editor closed or error hidden: active=%s texts=%v", a.active, tt.Texts())
	}
}

func TestSuccessfulApplyClosesAndRefreshes(t *testing.T) {
	swapYAMLCalls(t)
	var applied atomic.Int32
	applyOne = func(_ *cluster.Session, _ context.Context, id cluster.Identity, body string) error {
		if id != demoID || body != demoConfigMap {
			return fmt.Errorf("wrong target %+v", id)
		}
		applied.Add(1)
		return nil
	}
	a := isolatedApp(t)
	screen := confirmedScreen(demoConfigMap)
	parent, editorTab := yamlEditor(t, a, screen)
	a.mu.Lock()
	gen := a.bodies[parent].listGen
	a.mu.Unlock()

	a.applyYAMLAsync()
	waitFor(t, a, "apply success", func() bool { return screen.Done })
	ui.NewTester(func(c *ui.Context) { a.drawYAML(c, c.Theme()) }, 1000, 700)
	if applied.Load() != 1 {
		t.Fatalf("applied %d times", applied.Load())
	}
	if a.tabs.tab(editorTab) != nil || a.active != parent {
		t.Fatalf("editor tab still open: active=%s editor=%s", a.active, editorTab)
	}
	a.mu.Lock()
	newGen := a.bodies[parent].listGen
	a.mu.Unlock()
	if newGen <= gen {
		t.Fatalf("list was not reloaded: gen %d -> %d", gen, newGen)
	}
}

func TestPartialMultiApplySaysHowMany(t *testing.T) {
	swapYAMLCalls(t)
	applyAll = func(_ *cluster.Session, _ context.Context, ids []cluster.Identity, _ string) (int, error) {
		return 1, apierrors.NewConflict(schema.GroupResource{Resource: "configmaps"}, ids[1].Name, errors.New("modified"))
	}
	a := isolatedApp(t)
	screen := confirmedScreen(demoConfigMap + "---\n" + demoConfigMap)
	screen.Previews = []cluster.ApplyPreview{{Identity: demoID}, {Identity: cluster.Identity{Kind: "ConfigMap", Namespace: "ns", Name: "two"}}}
	yamlEditor(t, a, screen)
	a.applyYAMLAsync()
	waitFor(t, a, "apply result", func() bool { return !screen.Applying })
	a.mu.Lock()
	defer a.mu.Unlock()
	if screen.Done || screen.Err != "Applied 1 of 2 documents. "+conflictMessage {
		t.Fatalf("err = %q done=%v", screen.Err, screen.Done)
	}
}

func TestCreateMultiDocPreviewsInOrder(t *testing.T) {
	swapYAMLCalls(t)
	first := cluster.Identity{Kind: "Namespace", Name: "team"}
	second := cluster.Identity{Kind: "ConfigMap", Namespace: "team", Name: "cfg"}
	dryRunAll = func(_ *cluster.Session, _ context.Context, body string) ([]cluster.ApplyPreview, error) {
		docs, err := cluster.SplitDocuments(body)
		if err != nil || len(docs) != 2 {
			return nil, fmt.Errorf("docs = %d, %w", len(docs), err)
		}
		return []cluster.ApplyPreview{
			{Identity: first, Action: "create", Predicted: "kind: Namespace\n"},
			{Identity: second, Action: "create", Predicted: "kind: ConfigMap\n"},
		}, nil
	}
	var got []cluster.Identity
	applyAll = func(_ *cluster.Session, _ context.Context, ids []cluster.Identity, _ string) (int, error) {
		got = ids
		return len(ids), nil
	}
	a := isolatedApp(t)
	a.showScreen("namespaces", false)
	a.OpenCreate()
	screen := a.yaml
	if screen == nil || !screen.Create {
		t.Fatalf("create screen = %+v", screen)
	}
	body := "apiVersion: v1\nkind: Namespace\nmetadata:\n  name: team\n---\napiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cfg\n  namespace: team\n"
	a.mu.Lock()
	screen.State = newYAMLState(body)
	a.mu.Unlock()
	a.dryRunYAML()
	waitFor(t, a, "previews", func() bool { return screen.Diff != nil })
	if len(screen.Previews) != 2 || screen.Previews[0].Identity != first || screen.Previews[1].Identity != second {
		t.Fatalf("previews = %+v", screen.Previews)
	}
	if text := screen.Diff.New.String(); strings.Index(text, "Namespace") > strings.Index(text, "ConfigMap") || !strings.Contains(text, "---") {
		t.Fatalf("diff out of order: %q", text)
	}
	a.applyYAMLAsync()
	waitFor(t, a, "apply", func() bool { return screen.Done })
	if len(got) != 2 || got[0] != first || got[1] != second {
		t.Fatalf("applied ids = %+v", got)
	}
}

func TestTemplatesRenderValidYAML(t *testing.T) {
	names := templateNames()
	want := []string{"Namespace", "ConfigMap", "Secret", "Deployment", "Service", "Job", "CronJob", "Ingress", "PVC"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("templates = %v", names)
	}
	for _, name := range names {
		for _, ns := range []string{"", "web"} {
			body, ok := templateBody(name, ns)
			if !ok {
				t.Fatalf("no template %s", name)
			}
			docs, err := cluster.SplitDocuments(body)
			if err != nil || len(docs) != 1 {
				t.Fatalf("%s: %d docs, %v", name, len(docs), err)
			}
			var obj map[string]any
			if err := yaml.Unmarshal([]byte(body), &obj); err != nil {
				t.Fatalf("%s does not parse: %v\n%s", name, err, body)
			}
			meta, _ := obj["metadata"].(map[string]any)
			if obj["apiVersion"] == nil || obj["kind"] == nil || meta["name"] == nil {
				t.Fatalf("%s lacks apiVersion/kind/name: %v", name, obj)
			}
			gotNS, hasNS := meta["namespace"]
			switch {
			case name == "Namespace" && hasNS:
				t.Fatalf("the Namespace template has a namespace")
			case name != "Namespace" && ns == "" && hasNS:
				t.Fatalf("%s names a namespace with none selected", name)
			case name != "Namespace" && ns == "web" && gotNS != "web":
				t.Fatalf("%s namespace = %v, want web", name, gotNS)
			}
		}
	}
}

func TestChooseTemplateUsesSelectionAndWarnsOnDiscard(t *testing.T) {
	a := isolatedApp(t)
	a.current = "dev"
	a.catalogNamespaces = map[string][]string{"dev": {"web"}}
	a.OpenCreate()
	screen := a.yaml
	a.chooseTemplate("ConfigMap")
	if !strings.Contains(screen.State.Buffer.String(), "namespace: web") || screen.Notice != "" || screen.Template != "ConfigMap" {
		t.Fatalf("template body = %q notice=%q", screen.State.Buffer.String(), screen.Notice)
	}
	screen.State.Buffer.Set("edited by hand\n")
	a.chooseTemplate("Service")
	if screen.Notice != discardedNotice {
		t.Fatalf("notice = %q", screen.Notice)
	}
}

func TestApplyErrorMapping(t *testing.T) {
	conflict := apierrors.NewConflict(schema.GroupResource{Resource: "deployments"}, "web", errors.New("the object has been modified"))
	cases := []struct {
		err  error
		want string
	}{
		{conflict, conflictMessage},
		{fmt.Errorf("document 1: %w", conflict), conflictMessage},
		{errors.New("apply target web does not match YAML name api"), identityMessage},
		{errors.New("YAML has 2 documents but 1 were confirmed"), identityMessage},
		{context.DeadlineExceeded, "timed out"},
		{errors.New("admission webhook denied"), "admission webhook denied"},
	}
	for _, tc := range cases {
		if got := applyError(tc.err); got != tc.want {
			t.Errorf("applyError(%v) = %q, want %q", tc.err, got, tc.want)
		}
	}
}

func TestHPATarget(t *testing.T) {
	table := &cluster.ResourceTable{
		Columns: []cluster.TableColumn{{Name: "Reference"}, {Name: "Targets"}},
		Rows: []cluster.TableRow{
			{Name: "other", Cells: []string{"Deployment/api", "50%"}},
			{Name: "web-hpa", Cells: []string{"Deployment/web", "40%"}},
		},
	}
	if got := hpaTarget(table, "Deployment", "web"); got != "web-hpa" {
		t.Fatalf("hpa = %q", got)
	}
	if got := hpaTarget(table, "StatefulSet", "web"); got != "" {
		t.Fatalf("hpa for another kind = %q", got)
	}
}
