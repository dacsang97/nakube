package cluster

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"helm.sh/helm/v3/pkg/chart/loader"
	"helm.sh/helm/v3/pkg/chartutil"
	"helm.sh/helm/v3/pkg/helmpath"
	"helm.sh/helm/v3/pkg/repo"
)

// sandboxHelm points every Helm path at a temp tree, so no test touches the
// user's repositories.yaml or cache.
func sandboxHelm(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("HELM_REPOSITORY_CONFIG", filepath.Join(root, "config", "repositories.yaml"))
	t.Setenv("HELM_REPOSITORY_CACHE", filepath.Join(root, "cache", "repository"))
	t.Setenv("HELM_CACHE_HOME", filepath.Join(root, "cache"))
	t.Setenv("HELM_CONFIG_HOME", filepath.Join(root, "config"))
	t.Setenv("HELM_DATA_HOME", filepath.Join(root, "data"))
	return root
}

// chartRepoServer serves index.yaml and demo-0.1.0.tgz built from
// testdata/charts/demo.
func chartRepoServer(t *testing.T) *httptest.Server {
	t.Helper()
	dir := t.TempDir()
	ch, err := loader.Load("testdata/charts/demo")
	if err != nil {
		t.Fatal(err)
	}
	archive, err := chartutil.Save(ch, dir)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	t.Cleanup(srv.Close)
	idx := repo.NewIndexFile()
	if err := idx.MustAdd(ch.Metadata, filepath.Base(archive), srv.URL, ""); err != nil {
		t.Fatal(err)
	}
	if err := idx.WriteFile(filepath.Join(dir, "index.yaml"), 0o644); err != nil {
		t.Fatal(err)
	}
	return srv
}

func TestHelmRepositoryLifecycle(t *testing.T) {
	failOnHelmWrite(t)
	root := sandboxHelm(t)
	srv := chartRepoServer(t)
	ctx := context.Background()

	if err := HelmRepoAdd(ctx, "local", srv.URL); err != nil {
		t.Fatal(err)
	}
	repos, err := HelmRepos()
	if err != nil || len(repos) != 1 || repos[0] != (HelmRepo{Name: "local", URL: srv.URL}) {
		t.Fatalf("repos = %+v, %v", repos, err)
	}
	if err := HelmRepoAdd(ctx, "local", srv.URL); err == nil {
		t.Fatal("a duplicate repository name was accepted")
	}
	if err := HelmRepoAdd(ctx, "broken", srv.URL+"/missing"); err == nil {
		t.Fatal("a repository without an index was accepted")
	}
	if repos, _ := HelmRepos(); len(repos) != 1 {
		t.Fatalf("a failed add changed repositories.yaml: %+v", repos)
	}

	charts, err := HelmSearchRepos("DEMO")
	if err != nil {
		t.Fatal(err)
	}
	if len(charts) != 1 || charts[0].Repo != "local" || charts[0].Name != "demo" || charts[0].Version != "0.1.0" || charts[0].AppVersion != "1.0" {
		t.Fatalf("charts = %+v", charts)
	}
	if none, err := HelmSearchRepos("no-such-chart"); err != nil || len(none) != 0 {
		t.Fatalf("search miss = %+v, %v", none, err)
	}

	res, err := NewSession().HelmInstall(ctx, HelmRequest{Release: "web", Namespace: "ns", Chart: "local/demo", Version: "0.1.0", Values: "note: from-repo\n", DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Manifest, "from-repo") {
		t.Fatalf("manifest = %q", res.Manifest)
	}

	if err := HelmRepoUpdate(ctx, ""); err != nil {
		t.Fatal(err)
	}
	if err := HelmRepoUpdate(ctx, "absent"); err == nil {
		t.Fatal("updating an unknown repository succeeded")
	}

	// A repository whose cached index is gone still lets others answer.
	if err := os.Remove(filepath.Join(root, "cache", "repository", helmpath.CacheIndexFile("local"))); err != nil {
		t.Fatal(err)
	}
	charts, err = HelmSearchRepos("")
	if err == nil || !strings.Contains(err.Error(), `"local"`) || len(charts) != 0 {
		t.Fatalf("missing index: charts=%+v err=%v", charts, err)
	}

	if err := HelmRepoRemove("local"); err != nil {
		t.Fatal(err)
	}
	if repos, _ := HelmRepos(); len(repos) != 0 {
		t.Fatalf("repos after remove = %+v", repos)
	}
	if err := HelmRepoRemove("local"); err == nil {
		t.Fatal("removing an absent repository succeeded")
	}
}

func TestHelmReposWithoutFile(t *testing.T) {
	sandboxHelm(t)
	repos, err := HelmRepos()
	if err != nil || len(repos) != 0 {
		t.Fatalf("repos = %+v, %v", repos, err)
	}
}
