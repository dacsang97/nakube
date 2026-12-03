package cluster

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"helm.sh/helm/v3/pkg/action"
	"helm.sh/helm/v3/pkg/chart"
	"helm.sh/helm/v3/pkg/release"
	"sigs.k8s.io/yaml"
)

const helmHistoryMax = 256

// HelmRevision is one entry of a release's history. It has no values or
// manifest.
type HelmRevision struct {
	Revision    int
	Updated     time.Time
	Status      string
	Chart       string
	AppVersion  string
	Description string
}

// HelmReleaseDetail is one revision of a release. Values holds only the
// user-supplied values as YAML, like `helm get values`; chart defaults are
// not merged in.
type HelmReleaseDetail struct {
	Revision     int
	Chart        string
	ChartVersion string
	AppVersion   string
	Status       string
	Notes        string
	Manifest     string
	Values       string
}

// HelmHistory lists a release's revisions, newest first, up to 256. It
// reads the Helm release storage only and does not write.
func (s *Session) HelmHistory(ctx context.Context, namespace, name string) ([]HelmRevision, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cfg, err := s.helmConfig(namespace)
	if err != nil {
		return nil, err
	}
	h := action.NewHistory(cfg)
	h.Max = helmHistoryMax
	rels, err := h.Run(name)
	if err != nil {
		return nil, fmt.Errorf("read history: %w", err)
	}
	out := make([]HelmRevision, 0, len(rels))
	for _, rel := range rels {
		if rel == nil {
			continue
		}
		rev := HelmRevision{Revision: rel.Version}
		chartName, _, appVersion := chartLabels(rel.Chart)
		rev.Chart, rev.AppVersion = chartName, appVersion
		if rel.Info != nil {
			rev.Updated = rel.Info.LastDeployed.Time
			rev.Status = rel.Info.Status.String()
			rev.Description = rel.Info.Description
		}
		out = append(out, rev)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Revision > out[j].Revision })
	return out, nil
}

// HelmGet reads one revision of a release; revision 0 is the latest. The
// manifest and notes are returned as rendered. It does not write.
func (s *Session) HelmGet(ctx context.Context, namespace, name string, revision int) (*HelmReleaseDetail, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if revision < 0 {
		return nil, errors.New("revision must not be negative")
	}
	cfg, err := s.helmConfig(namespace)
	if err != nil {
		return nil, err
	}
	get := action.NewGet(cfg)
	get.Version = revision
	rel, err := get.Run(name)
	if err != nil {
		return nil, fmt.Errorf("read release: %w", err)
	}
	return releaseDetail(rel)
}

func releaseDetail(rel *release.Release) (*HelmReleaseDetail, error) {
	out := &HelmReleaseDetail{Revision: rel.Version, Manifest: rel.Manifest}
	out.Chart, out.ChartVersion, out.AppVersion = chartLabels(rel.Chart)
	if rel.Info != nil {
		out.Status = rel.Info.Status.String()
		out.Notes = rel.Info.Notes
	}
	if len(rel.Config) > 0 {
		body, err := yaml.Marshal(rel.Config)
		if err != nil {
			return nil, errors.New("values could not be read")
		}
		out.Values = string(body)
	}
	return out, nil
}

// chartLabels returns "name-version", the bare version, and the app version.
func chartLabels(ch *chart.Chart) (string, string, string) {
	if ch == nil || ch.Metadata == nil {
		return "", "", ""
	}
	label := ch.Metadata.Name
	if ch.Metadata.Version != "" {
		label += "-" + ch.Metadata.Version
	}
	return label, ch.Metadata.Version, ch.Metadata.AppVersion
}

// deployedChart is the chart of the release's latest revision, used when an
// upgrade keeps the same chart.
func (s *Session) deployedChart(namespace, name string) (*chart.Chart, error) {
	if name == "" {
		return nil, errors.New("release is required")
	}
	cfg, err := s.helmConfig(namespace)
	if err != nil {
		return nil, err
	}
	rel, err := action.NewGet(cfg).Run(name)
	if err != nil {
		return nil, fmt.Errorf("read release: %w", err)
	}
	if rel.Chart == nil {
		return nil, fmt.Errorf("release %s has no stored chart", name)
	}
	return rel.Chart, nil
}
