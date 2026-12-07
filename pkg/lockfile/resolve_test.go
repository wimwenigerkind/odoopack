package lockfile

import (
	"encoding/json"
	"encoding/json/jsontext"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/spf13/viper"
	"github.com/wimwenigerkind/odoopack-spec/name"
	"github.com/wimwenigerkind/odoopack-spec/registryapi"
	"github.com/wimwenigerkind/odoopack/pkg/manifest"
)

// registry serves addons by name, answers 404 for any other, and counts the
// requests it gets.
func registry(t *testing.T, addons ...registryapi.Addon) (string, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		for _, addon := range addons {
			if r.URL.Path == "/registry/v1/addons/"+addon.Name {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(addon)
				return
			}
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(srv.Close)
	return srv.URL, &hits
}

func addon(name string, depends ...string) registryapi.Addon {
	v := registryapi.Version{
		Version: "19.0.1.0.0",
		Type:    registryapi.TypeZip,
		URL:     "https://registry.example.com/registry/v1/zipball/f1740dd9-ca0e-42fd-a63b-b553d3fd3882/ece96e65881389c3ef6538ea26b9d7149e8e0af042c828d17283c6b76c633543",
		Digest:  "sha256:ece96e65881389c3ef6538ea26b9d7149e8e0af042c828d17283c6b76c633543",
	}
	for _, d := range depends {
		v.Depends = append(v.Depends, registryapi.Dep{Module: strings.ReplaceAll(strings.Split(d, "/")[1], "-", "_"), Package: d, Access: registryapi.AccessOK})
	}
	return registryapi.Addon{Name: name, Versions: []registryapi.Version{v}}
}

func TestRecomputeHashRecordsIndex(t *testing.T) {
	first, _ := registry(t, addon("acme/health-check", "acme/base-tools"))
	second, _ := registry(t, addon("acme/base-tools"))
	t.Cleanup(viper.Reset)
	indexes := manifest.Indexes{
		{Name: "a", Url: first, Type: "registry"},
		{Name: "b", Url: second, Type: "registry"},
	}

	lf, err := RecomputeHash(map[string]string{"acme/health-check": "19.0"}, indexes, "19.0", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := lf.Packages["acme/health-check"].IndexURL; got != first {
		t.Errorf("acme/health-check locked to %q, want index a (%s)", got, first)
	}
	if got := lf.Packages["acme/base-tools"].IndexURL; got != second {
		t.Errorf("acme/base-tools locked to %q, want index b (%s)", got, second)
	}
}

func TestRecomputeHashHasNoImplicitDefault(t *testing.T) {
	public, hits := registry(t, addon("acme/health-check"))
	viper.Set("default_index_url", public)
	t.Cleanup(viper.Reset)

	_, err := RecomputeHash(map[string]string{"acme/health-check": "19.0"}, nil, "19.0", nil)
	if err == nil || !strings.Contains(err.Error(), "no indexes configured") {
		t.Fatalf("got error %v, want one about no indexes", err)
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("the default registry got %d request(s) although the manifest does not list it", n)
	}
}

func TestRecomputeHashResolvesLockedFromItsIndex(t *testing.T) {
	first, firstHits := registry(t, addon("acme/health-check", "acme/base-tools"), addon("acme/base-tools"))
	second, _ := registry(t, addon("acme/health-check", "acme/base-tools"), addon("acme/base-tools"))
	t.Cleanup(viper.Reset)
	indexes := manifest.Indexes{
		{Name: "a", Url: first, Type: "registry"},
		{Name: "b", Url: second, Type: "registry"},
	}
	locked := map[string]LockedPackage{
		"acme/health-check": {IndexURL: second},
		"acme/base-tools":   {IndexURL: second},
	}

	lf, err := RecomputeHash(map[string]string{"acme/health-check": "19.0"}, indexes, "19.0", locked)
	if err != nil {
		t.Fatal(err)
	}
	for name, pkg := range lf.Packages {
		if pkg.IndexURL != second {
			t.Errorf("%s locked to %q, want the URL of b (%s)", name, pkg.IndexURL, second)
		}
	}
	if n := firstHits.Load(); n != 0 {
		t.Fatalf("index a got %d request(s) for packages locked to b", n)
	}
}

func TestRecomputeHashWithLockfileWithoutIndex(t *testing.T) {
	first, _ := registry(t)
	second, _ := registry(t, addon("acme/health-check"))
	indexes := manifest.Indexes{
		{Name: "a", Url: first, Type: "registry"},
		{Name: "b", Url: second, Type: "registry"},
	}
	useLock(t, `{"content_hash":"sha256:00","packages":{"acme/health-check":{"version":"19.0.1.0.0","module":"acme_health_check","dist":{"type":"git","url":"https://example.com/x.git"},"direct":true}}}`)
	old, err := Load()
	if err != nil {
		t.Fatal(err)
	}

	lf, err := RecomputeHash(map[string]string{"acme/health-check": "19.0"}, indexes, "19.0", old.Packages)
	if err != nil {
		t.Fatal(err)
	}
	if got := lf.Packages["acme/health-check"].IndexURL; got != second {
		t.Fatalf("locked to %q, want index b (%s)", got, second)
	}
}

func release(version string, depends ...string) registryapi.Version {
	v := addon("acme/any", depends...).Versions[0]
	v.Version = version
	return v
}

// locked returns pkg locked with the dist release serves.
func locked(pkg, indexURL, version string, direct bool, depends ...string) LockedPackage {
	v := release(version)
	return LockedPackage{
		Version:  version,
		Module:   name.ModuleName(pkg),
		Dist:     Dist{Type: v.Type, URL: v.URL, Digest: v.Digest},
		Direct:   direct,
		Depends:  depends,
		IndexURL: indexURL,
	}
}

func singleIndex(t *testing.T, addons ...registryapi.Addon) (manifest.Indexes, *atomic.Int32) {
	t.Helper()
	url, hits := registry(t, addons...)
	t.Cleanup(viper.Reset)
	return manifest.Indexes{{Name: "a", Url: url, Type: "registry"}}, hits
}

func TestUpdateResolvesTreeAndKeepsOthers(t *testing.T) {
	indexes, _ := singleIndex(t,
		registryapi.Addon{Name: "acme/health-check", Versions: []registryapi.Version{
			release("19.0.1.0.0", "acme/old-dep"),
			release("19.0.2.0.0", "acme/base-tools", "acme/shared"),
		}},
		registryapi.Addon{Name: "acme/base-tools", Versions: []registryapi.Version{release("19.0.1.0.0")}},
		registryapi.Addon{Name: "acme/old-dep", Versions: []registryapi.Version{release("19.0.1.0.0")}},
		registryapi.Addon{Name: "acme/shared", Versions: []registryapi.Version{release("19.0.1.0.0"), release("19.0.2.0.0")}},
		registryapi.Addon{Name: "acme/other", Versions: []registryapi.Version{release("19.0.1.0.0", "acme/shared"), release("19.0.2.0.0", "acme/shared")}},
	)
	require := map[string]string{"acme/health-check": "19.0", "acme/other": "19.0"}
	old := map[string]LockedPackage{
		"acme/health-check": locked("acme/health-check", indexes[0].Url, "19.0.1.0.0", true, "acme/old-dep"),
		"acme/old-dep":      locked("acme/old-dep", indexes[0].Url, "19.0.1.0.0", false),
		"acme/other":        locked("acme/other", indexes[0].Url, "19.0.1.0.0", true, "acme/shared"),
		"acme/shared":       locked("acme/shared", indexes[0].Url, "19.0.1.0.0", false),
	}

	lf, err := Update(require, indexes, "19.0", old, "acme/health-check")
	if err != nil {
		t.Fatal(err)
	}
	hc := lf.Packages["acme/health-check"]
	if hc.Version != "19.0.2.0.0" || !hc.Direct || hc.IndexURL != indexes[0].Url || strings.Join(hc.Depends, ",") != "acme/base-tools,acme/shared" {
		t.Errorf("acme/health-check locked as %+v", hc)
	}
	if bt, ok := lf.Packages["acme/base-tools"]; !ok || bt.Direct {
		t.Errorf("new dependency acme/base-tools locked as %+v, %v", bt, ok)
	}
	if _, ok := lf.Packages["acme/old-dep"]; ok {
		t.Error("acme/old-dep is still locked, but nothing needs it")
	}
	// acme/shared is in the tree of the updated addon, acme/other is not.
	if got := lf.Packages["acme/shared"].Version; got != "19.0.2.0.0" {
		t.Errorf("acme/shared locked at %s, want 19.0.2.0.0", got)
	}
	if got := lf.Packages["acme/other"]; got.Version != "19.0.1.0.0" || !got.Direct {
		t.Errorf("acme/other locked as %+v, want it kept at 19.0.1.0.0", got)
	}
	if want, _ := ComputeHash(require, indexes, "19.0"); lf.ContentHash != want {
		t.Error("content hash does not match the packages")
	}
}

func TestRelockKeepsLockedAndDropsOrphans(t *testing.T) {
	indexes, hits := singleIndex(t)
	old := map[string]LockedPackage{
		"acme/health-check": locked("acme/health-check", indexes[0].Url, "19.0.1.0.0", true, "acme/base-tools", "acme/shared"),
		"acme/base-tools":   locked("acme/base-tools", indexes[0].Url, "19.0.1.0.0", false),
		"acme/other":        locked("acme/other", indexes[0].Url, "19.0.1.0.0", true, "acme/shared"),
		"acme/shared":       locked("acme/shared", indexes[0].Url, "19.0.1.0.0", false),
	}

	lf, err := Relock(map[string]string{"acme/other": "19.0"}, indexes, "19.0", old)
	if err != nil {
		t.Fatal(err)
	}
	if len(lf.Packages) != 2 || lf.Packages["acme/other"].Version == "" || lf.Packages["acme/shared"].Version == "" {
		t.Errorf("locked %v, want acme/other and acme/shared", lf.Packages)
	}
	if n := hits.Load(); n != 0 {
		t.Errorf("relocking locked packages sent %d request(s)", n)
	}
}

func TestRelockResolvesEntryWithoutDirect(t *testing.T) {
	indexes, _ := singleIndex(t,
		registryapi.Addon{Name: "acme/health-check", Versions: []registryapi.Version{release("19.0.1.0.0", "acme/base-tools")}},
		registryapi.Addon{Name: "acme/base-tools", Versions: []registryapi.Version{release("19.0.1.0.0")}},
	)
	// An update before direct and depends were kept wrote entries like this.
	old := map[string]LockedPackage{"acme/health-check": locked("acme/health-check", indexes[0].Url, "19.0.1.0.0", false)}

	lf, err := Relock(map[string]string{"acme/health-check": "19.0"}, indexes, "19.0", old)
	if err != nil {
		t.Fatal(err)
	}
	if hc := lf.Packages["acme/health-check"]; !hc.Direct || len(hc.Depends) != 1 {
		t.Errorf("acme/health-check locked as %+v", hc)
	}
	if _, ok := lf.Packages["acme/base-tools"]; !ok {
		t.Error("acme/base-tools is not locked")
	}
}

func TestDirectVersionWinsOverDependency(t *testing.T) {
	indexes, _ := singleIndex(t,
		registryapi.Addon{Name: "acme/health-check", Versions: []registryapi.Version{release("19.0.1.0.0", "acme/base-tools")}},
		registryapi.Addon{Name: "acme/base-tools", Versions: []registryapi.Version{release("19.0.1.0.0"), release("19.0.2.0.0")}},
	)
	require := map[string]string{"acme/health-check": "19.0", "acme/base-tools": "19.0.1.0.0"}

	full, err := RecomputeHash(require, indexes, "19.0", nil)
	if err != nil {
		t.Fatal(err)
	}
	// Update visits the tree of acme/health-check first, so the dependency
	// reaches acme/base-tools before its own requirement does.
	tree, err := Update(require, indexes, "19.0", nil, "acme/health-check")
	if err != nil {
		t.Fatal(err)
	}
	for _, lf := range []LockFile{full, tree} {
		if bt := lf.Packages["acme/base-tools"]; bt.Version != "19.0.1.0.0" || !bt.Direct {
			t.Errorf("acme/base-tools locked as %+v, want the required 19.0.1.0.0", bt)
		}
	}
}

func TestConflictingRequirements(t *testing.T) {
	indexes, _ := singleIndex(t,
		registryapi.Addon{Name: "acme/health-check", Versions: []registryapi.Version{release("19.0.1.0.0", "acme/base-tools")}},
		registryapi.Addon{Name: "acme/base-tools", Versions: []registryapi.Version{release("19.0.1.0.0"), release("19.0.2.0.0"), release("18.0.1.0.0")}},
	)
	tests := []struct {
		name       string
		constraint string
		want       string
	}{
		{"two exact versions", "19.0.2.0.0", "conflicting requirements for acme/base-tools: the manifest requires 19.0.1.0.0 and resolved 19.0.1.0.0, but acme/other -> acme/health-check requires 19.0.2.0.0"},
		{"another series", "18.0", "but acme/other -> acme/health-check requires 18.0"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := newResolver(map[string]string{"acme/base-tools": "19.0.1.0.0"}, indexes, "19.0", nil)
			err := r.visit([]resolveItem{
				{name: "acme/base-tools", req: requirement{constraint: "19.0.1.0.0"}},
				{name: "acme/base-tools", req: requirement{constraint: tc.constraint, path: []string{"acme/other", "acme/health-check"}}},
			})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want an error containing %q", err, tc.want)
			}
		})
	}
}

func TestSatisfies(t *testing.T) {
	tests := []struct {
		constraint, version string
		want                bool
	}{
		{"19.0.1.0.0", "19.0.1.0.0", true},
		{"19.0.1.0.0", "19.0.2.0.0", false},
		{"19.0", "19.0.2.0.0", true},
		{"19.0", "18.0.1.0.0", false},
		{"19.0", "dev-19.0", true},
		{"dev-19.0", "dev-19.0", true},
		{"dev-19.0", "dev-main", false},
		{"dev-19.0", "19.0.1.0.0", false},
		{"19.0.1.0.0", "dev-19.0", false},
	}
	for _, tc := range tests {
		if got := satisfies(tc.constraint, tc.version); got != tc.want {
			t.Errorf("satisfies(%q, %q) = %v, want %v", tc.constraint, tc.version, got, tc.want)
		}
	}
}

func TestRelockKeepsPackageFromLastIndex(t *testing.T) {
	indexes, hits := singleIndex(t)
	public, publicHits := registry(t)
	indexes = append(indexes, manifest.Index{Name: manifest.DefaultIndexName, Url: public, Type: "registry"})

	fromDefault := locked("acme/public-tools", public, "19.0.1.0.0", true)
	old := map[string]LockedPackage{"acme/public-tools": fromDefault}

	lf, err := Relock(map[string]string{"acme/public-tools": "19.0"}, indexes, "19.0", old)
	if err != nil {
		t.Fatal(err)
	}
	if got := lf.Packages["acme/public-tools"]; got.IndexURL != public || got.Version != "19.0.1.0.0" {
		t.Errorf("locked %+v, want the package kept from the last index", got)
	}
	if n := hits.Load() + publicHits.Load(); n != 0 {
		t.Errorf("relocking a package from the last index sent %d request(s)", n)
	}
}

func TestRelockRefusesModuleCollision(t *testing.T) {
	indexes, _ := singleIndex(t)
	old := map[string]LockedPackage{
		"acme/health-check": locked("acme/health-check", indexes[0].Url, "19.0.1.0.0", true),
		"acme/health_check": locked("acme/health_check", indexes[0].Url, "19.0.1.0.0", true),
	}
	_, err := Relock(map[string]string{"acme/health-check": "19.0", "acme/health_check": "19.0"}, indexes, "19.0", old)
	if err == nil || !strings.Contains(err.Error(), "acme_health_check") {
		t.Fatalf("got error %v, want one naming the shared addon directory", err)
	}
}

func TestRenamedIndexKeepsLockfile(t *testing.T) {
	served := registryapi.Addon{Name: "acme/health-check", Versions: []registryapi.Version{release("19.0.1.0.0")}}
	indexes, hits := singleIndex(t, served)
	require := map[string]string{"acme/health-check": "19.0"}

	lf, err := RecomputeHash(require, indexes, "19.0", nil)
	if err != nil {
		t.Fatal(err)
	}
	renamed := manifest.Indexes{{Name: "company", Url: indexes[0].Url, Type: "registry"}}
	if stale, err := IsStale(require, renamed, "19.0", lf.Packages, lf.ContentHash); err != nil || stale {
		t.Fatalf("renaming the index made the lockfile stale (%v, %v)", stale, err)
	}

	hits.Store(0)
	again, err := Relock(require, renamed, "19.0", lf.Packages)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(again, lf) {
		t.Errorf("relocking after the rename changed the lockfile:\n%+v\nwant\n%+v", again, lf)
	}
	if n := hits.Load(); n != 0 {
		t.Errorf("relocking after the rename sent %d request(s)", n)
	}
}

func TestChangedRegistryURLResolvesAgain(t *testing.T) {
	served := registryapi.Addon{Name: "acme/health-check", Versions: []registryapi.Version{release("19.0.1.0.0")}}
	indexes, hits := singleIndex(t, served)
	moved := locked("acme/health-check", "https://old.example.com", "19.0.1.0.0", true)

	lf, err := Relock(map[string]string{"acme/health-check": "19.0"}, indexes, "19.0", map[string]LockedPackage{"acme/health-check": moved})
	if err != nil {
		t.Fatal(err)
	}
	if got := lf.Packages["acme/health-check"].IndexURL; got != indexes[0].Url {
		t.Errorf("locked to %q, want index a (%s)", got, indexes[0].Url)
	}
	if hits.Load() == 0 {
		t.Error("a package locked to a registry no index points at was kept without asking index a")
	}
}

func TestRelockKeepsUnknownKeysOfKeptPackages(t *testing.T) {
	indexes, _ := singleIndex(t, addon("acme/other"))
	kept := locked("acme/health-check", indexes[0].Url, "19.0.1.0.0", true)
	kept.Unknown = map[string]jsontext.Value{"provenance": jsontext.Value(`{"builder":"ci"}`)}
	kept.Dist.Unknown = map[string]jsontext.Value{"size": jsontext.Value(`1234`)}

	lf, err := Relock(map[string]string{"acme/health-check": "19.0", "acme/other": "19.0"}, indexes, "19.0", map[string]LockedPackage{"acme/health-check": kept})
	if err != nil {
		t.Fatal(err)
	}
	got := lf.Packages["acme/health-check"]
	if string(got.Unknown["provenance"]) != `{"builder":"ci"}` || string(got.Dist.Unknown["size"]) != `1234` {
		t.Fatalf("relocking dropped the unknown keys of a kept package: %+v", got)
	}
	if install, _ := Plan(map[string]LockedPackage{"acme/health-check": locked("acme/health-check", indexes[0].Url, "19.0.1.0.0", true)}, lf.Packages); len(install) != 1 || install[0] != "acme/other" {
		t.Fatalf("plan installs %v, want only acme/other: unknown keys must not count as a change", install)
	}
}

func TestUpdateKeepsLockedModule(t *testing.T) {
	indexes, _ := singleIndex(t, registryapi.Addon{Name: "acme/health-check", Versions: []registryapi.Version{release("19.0.1.0.0"), release("19.0.2.0.0")}})
	old := locked("acme/health-check", indexes[0].Url, "19.0.1.0.0", true)
	old.Module = "health_check"

	lf, err := Update(map[string]string{"acme/health-check": "19.0"}, indexes, "19.0", map[string]LockedPackage{"acme/health-check": old}, "acme/health-check")
	if err != nil {
		t.Fatal(err)
	}
	if got := lf.Packages["acme/health-check"]; got.Version != "19.0.2.0.0" || got.Module != "health_check" {
		t.Fatalf("locked %+v, want 19.0.2.0.0 in the module it was locked with", got)
	}
}

// A value a newer registry adds must stop the install like forbidden, never
// let an unresolved dependency through.
func TestRecomputeHashRefusesForbiddenAndUnknownAccess(t *testing.T) {
	for _, access := range []string{registryapi.AccessForbidden, "quarantined"} {
		t.Run(access, func(t *testing.T) {
			a := addon("acme/health-check")
			a.Versions[0].Depends = []registryapi.Dep{{Module: "acme_secret", Access: access}}
			url, _ := registry(t, a)
			indexes := manifest.Indexes{{Name: "a", Url: url, Type: "registry"}}

			_, err := RecomputeHash(map[string]string{"acme/health-check": "19.0"}, indexes, "19.0", nil)
			want := "acme/health-check requires module acme_secret, which the registry has in an addon you cannot access"
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("got error %v, want %q", err, want)
			}
		})
	}
}

func TestRecomputeHashResolvesAPrefix(t *testing.T) {
	url, _ := registry(t, versioned("acme/health-check", "19.0.1.0.0", "19.0.1.3.0", "19.0.2.0.0"))
	t.Cleanup(viper.Reset)
	indexes := manifest.Indexes{{Name: "a", Url: url, Type: "registry"}}

	lf, err := RecomputeHash(map[string]string{"acme/health-check": "19.0.1"}, indexes, "19.0", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := lf.Packages["acme/health-check"].Version; got != "19.0.1.3.0" {
		t.Errorf("locked %s, want 19.0.1.3.0, the newest release without a new major", got)
	}
}
