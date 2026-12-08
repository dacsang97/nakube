package helm

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

var sampleCharts = []Chart{
	{Repo: "bitnami", Name: "nginx", Version: "1.0.0", AppVersion: "1.27", Description: "Web server"},
	{Repo: "bitnami", Name: "redis", Version: "2.0.0", Description: "Key-value STORE"},
	{Repo: "stable", Name: "cert-manager", Version: "3.0.0"},
}

func TestFilterCharts(t *testing.T) {
	cases := []struct {
		query string
		want  []string
	}{
		{"", []string{"nginx", "redis", "cert-manager"}},
		{"NGINX", []string{"nginx"}},
		{"store", []string{"redis"}},
		{"stable/cert", []string{"cert-manager"}},
		{"zzz", nil},
	}
	for _, tc := range cases {
		var got []string
		for _, ch := range FilterCharts(sampleCharts, tc.query) {
			got = append(got, ch.Name)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("FilterCharts(%q) = %v, want %v", tc.query, got, tc.want)
		}
	}
}

func TestChartBrowserFiltersAndInstalls(t *testing.T) {
	query := "redis"
	var installed []Chart
	b := ChartBrowser{Query: &query, Charts: sampleCharts, OnInstall: func(c Chart) { installed = append(installed, c) }}
	tt := ui.NewTester(func(c *ui.Context) { DrawChartBrowser(c, c.Theme(), b) }, 1100, 500)
	if !tt.HasText("bitnami/redis") || tt.HasText("bitnami/nginx") {
		t.Fatalf("filter not applied: %v", tt.Texts())
	}
	for _, want := range []string{"Name", "Version", "App Version", "Description", "—"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %v", want, tt.Texts())
		}
	}
	if err := tt.Click("Install"); err != nil {
		t.Fatal(err)
	}
	if len(installed) != 1 || installed[0].Name != "redis" {
		t.Fatalf("installed %+v", installed)
	}
}

func TestChartBrowserStates(t *testing.T) {
	none := ""
	cases := []struct {
		name string
		b    ChartBrowser
		want string
		not  string
	}{
		{"empty", ChartBrowser{Query: &none}, "No charts", ""},
		{"no match", ChartBrowser{Query: &none, Charts: []Chart{{Name: "a"}}}, "", "Install"},
		{"error", ChartBrowser{Err: "repo failed"}, "repo failed", "No charts"},
	}
	for _, tc := range cases {
		tt := ui.NewTester(func(c *ui.Context) { DrawChartBrowser(c, c.Theme(), tc.b) }, 900, 400)
		if tc.want != "" && !tt.HasText(tc.want) {
			t.Errorf("%s: missing %q in %v", tc.name, tc.want, tt.Texts())
		}
		if tc.not != "" && tt.HasText(tc.not) {
			t.Errorf("%s: unexpected %q in %v", tc.name, tc.not, tt.Texts())
		}
	}
	q := "zz"
	tt := ui.NewTester(func(c *ui.Context) {
		DrawChartBrowser(c, c.Theme(), ChartBrowser{Query: &q, Charts: sampleCharts})
	}, 900, 400)
	if !tt.HasText("No matches") {
		t.Fatalf("got %v", tt.Texts())
	}
}

func TestReposControlsAndCallbacks(t *testing.T) {
	name, url := " bitnami ", "https://charts.example.com "
	var added [][2]string
	var removed, updated []string
	r := Repos{
		Repos: []Repo{{Name: "stable", URL: "https://s.example.com"}},
		Name:  &name, URL: &url,
		OnAdd:    func(n, u string) { added = append(added, [2]string{n, u}) },
		OnRemove: func(n string) { removed = append(removed, n) },
		OnUpdate: func(n string) { updated = append(updated, n) },
	}
	tt := ui.NewTester(func(c *ui.Context) { DrawRepos(c, c.Theme(), r) }, 1000, 400)
	for _, name := range []string{"Add", "Remove", "Update", "Update all"} {
		if err := tt.Click(name); err != nil {
			t.Fatal(err)
		}
	}
	if len(added) != 1 || added[0] != [2]string{"bitnami", "https://charts.example.com"} {
		t.Fatalf("added %v (inputs must be trimmed)", added)
	}
	if !slices.Equal(removed, []string{"stable"}) || !slices.Equal(updated, []string{"stable", ""}) {
		t.Fatalf("removed %v updated %v", removed, updated)
	}
}

func TestReposNilCallbacksHideControls(t *testing.T) {
	name, url := "x", "y"
	tt := ui.NewTester(func(c *ui.Context) {
		DrawRepos(c, c.Theme(), Repos{Repos: []Repo{{Name: "stable"}}, Name: &name, URL: &url})
	}, 1000, 400)
	for _, hidden := range []string{"Add", "Remove", "Update", "Update all"} {
		if tt.HasText(hidden) {
			t.Errorf("%q drawn without a callback: %v", hidden, tt.Texts())
		}
	}
	if !tt.HasText("stable") || !tt.HasText("—") {
		t.Fatalf("got %v", tt.Texts())
	}
}

func TestReposAddIgnoresBlankInput(t *testing.T) {
	name, url := "", "https://x"
	called := 0
	tt := ui.NewTester(func(c *ui.Context) {
		DrawRepos(c, c.Theme(), Repos{Name: &name, URL: &url, OnAdd: func(string, string) { called++ }})
	}, 1000, 400)
	if err := tt.Click("Add"); err != nil {
		t.Fatal(err)
	}
	if called != 0 {
		t.Fatal("OnAdd fired with a blank name")
	}
}
