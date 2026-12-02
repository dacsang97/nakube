package cluster

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"helm.sh/helm/v3/pkg/cli"
	"helm.sh/helm/v3/pkg/getter"
	"helm.sh/helm/v3/pkg/helmpath"
	"helm.sh/helm/v3/pkg/repo"
)

// HelmRepo is one configured chart repository. Credentials are not copied.
type HelmRepo struct {
	Name string
	URL  string
}

// HelmChart is the newest version of one chart in a cached repository index.
type HelmChart struct {
	Repo        string
	Name        string
	Version     string
	AppVersion  string
	Description string
}

// helmSettings reads Helm's environment each call, so HELM_REPOSITORY_CONFIG
// and HELM_REPOSITORY_CACHE are honoured.
func helmSettings() *cli.EnvSettings {
	return cli.New()
}

// HelmRepos lists the repositories in Helm's repositories.yaml. A missing
// file is an empty list. It does not write.
func HelmRepos() ([]HelmRepo, error) {
	f, err := loadRepoFile(helmSettings().RepositoryConfig)
	if err != nil {
		return nil, err
	}
	out := make([]HelmRepo, 0, len(f.Repositories))
	for _, e := range f.Repositories {
		if e != nil {
			out = append(out, HelmRepo{Name: e.Name, URL: e.URL})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// HelmRepoAdd downloads the repository index first and records the
// repository only when that succeeds, so a bad URL leaves repositories.yaml
// unchanged. An existing name is refused. It writes Helm's local config and
// cache, never the cluster.
func HelmRepoAdd(ctx context.Context, name, url string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	name, url = strings.TrimSpace(name), strings.TrimSpace(url)
	if name == "" || url == "" {
		return errors.New("repository name and URL are required")
	}
	if strings.ContainsAny(name, "/\\") {
		return fmt.Errorf("repository name %q must not contain a slash", name)
	}
	settings := helmSettings()
	f, err := loadRepoFile(settings.RepositoryConfig)
	if err != nil {
		return err
	}
	if f.Has(name) {
		return fmt.Errorf("repository %q already exists", name)
	}
	entry := &repo.Entry{Name: name, URL: url}
	if err := downloadIndex(settings, entry); err != nil {
		return err
	}
	f.Update(entry)
	return writeRepoFile(settings.RepositoryConfig, f)
}

// HelmRepoRemove drops a repository entry and its cached index. Installed
// releases are not touched. It never writes the cluster.
func HelmRepoRemove(name string) error {
	settings := helmSettings()
	f, err := loadRepoFile(settings.RepositoryConfig)
	if err != nil {
		return err
	}
	if !f.Remove(name) {
		return fmt.Errorf("repository %q not found", name)
	}
	if err := writeRepoFile(settings.RepositoryConfig, f); err != nil {
		return err
	}
	for _, file := range []string{helmpath.CacheIndexFile(name), helmpath.CacheChartsFile(name)} {
		if err := os.Remove(filepath.Join(settings.RepositoryCache, file)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

// HelmRepoUpdate downloads fresh indexes for one repository, or for all of
// them when name is "". Partial failure: every repository is tried, the
// ones that succeed are updated, and the error names each that failed. It
// never writes the cluster.
func HelmRepoUpdate(ctx context.Context, name string) error {
	settings := helmSettings()
	f, err := loadRepoFile(settings.RepositoryConfig)
	if err != nil {
		return err
	}
	var targets []*repo.Entry
	for _, e := range f.Repositories {
		if e != nil && (name == "" || e.Name == name) {
			targets = append(targets, e)
		}
	}
	if name != "" && len(targets) == 0 {
		return fmt.Errorf("repository %q not found", name)
	}
	var failed []error
	for _, e := range targets {
		if err := ctx.Err(); err != nil {
			return errors.Join(append(failed, err)...)
		}
		if err := downloadIndex(settings, e); err != nil {
			failed = append(failed, err)
		}
	}
	return errors.Join(failed...)
}

// HelmSearchRepos lists the newest version of every chart in the cached
// indexes whose name, "repo/name", or description contains term (case
// insensitive; "" matches all). Partial failure: charts from readable
// indexes are returned together with an error naming each repository whose
// index is missing or unreadable. It does not download or write.
func HelmSearchRepos(term string) ([]HelmChart, error) {
	settings := helmSettings()
	f, err := loadRepoFile(settings.RepositoryConfig)
	if err != nil {
		return nil, err
	}
	term = strings.ToLower(strings.TrimSpace(term))
	var out []HelmChart
	var failed []error
	for _, e := range f.Repositories {
		if e == nil {
			continue
		}
		idx, err := repo.LoadIndexFile(filepath.Join(settings.RepositoryCache, helmpath.CacheIndexFile(e.Name)))
		if err != nil {
			failed = append(failed, fmt.Errorf("repository %q has no readable index; update it", e.Name))
			continue
		}
		idx.SortEntries()
		for chartName, versions := range idx.Entries {
			if len(versions) == 0 || versions[0] == nil || versions[0].Metadata == nil {
				continue
			}
			md := versions[0].Metadata
			if term != "" &&
				!strings.Contains(strings.ToLower(chartName), term) &&
				!strings.Contains(strings.ToLower(e.Name+"/"+chartName), term) &&
				!strings.Contains(strings.ToLower(md.Description), term) {
				continue
			}
			out = append(out, HelmChart{Repo: e.Name, Name: chartName, Version: md.Version, AppVersion: md.AppVersion, Description: md.Description})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Repo == out[j].Repo {
			return out[i].Name < out[j].Name
		}
		return out[i].Repo < out[j].Repo
	})
	return out, errors.Join(failed...)
}

func loadRepoFile(path string) (*repo.File, error) {
	f, err := repo.LoadFile(path)
	if err == nil {
		return f, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return repo.NewFile(), nil
	}
	return nil, fmt.Errorf("repositories file could not be read: %w", err)
}

func writeRepoFile(path string, f *repo.File) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return f.WriteFile(path, 0o600)
}

func downloadIndex(settings *cli.EnvSettings, entry *repo.Entry) error {
	r, err := repo.NewChartRepository(entry, getter.All(settings))
	if err != nil {
		return fmt.Errorf("repository %q: %w", entry.Name, err)
	}
	r.CachePath = settings.RepositoryCache
	if _, err := r.DownloadIndexFile(); err != nil {
		return fmt.Errorf("repository %q: index could not be downloaded: %w", entry.Name, err)
	}
	return nil
}
