package lockfile

import (
	"reflect"
	"testing"

	"github.com/spf13/viper"
	"github.com/wimwenigerkind/odoopack-spec/registryapi"
	"github.com/wimwenigerkind/odoopack/pkg/manifest"
)

func versioned(name string, versions ...string) registryapi.Addon {
	a := registryapi.Addon{Name: name}
	for _, v := range versions {
		a.Versions = append(a.Versions, registryapi.Version{
			Version: v,
			Type:    registryapi.TypeZip,
			URL:     "https://registry.example.com/registry/v1/zipball/f1740dd9-ca0e-42fd-a63b-b553d3fd3882/" + v,
			Digest:  digestOf(v),
		})
	}
	return a
}

func digestOf(v string) string {
	switch v {
	case "dev-main":
		return "sha256:2222222222222222222222222222222222222222222222222222222222222222"
	default:
		return "sha256:1111111111111111111111111111111111111111111111111111111111111111"
	}
}

func lockedAt(v, digest string, direct bool) LockedPackage {
	return LockedPackage{Version: v, Direct: direct, Dist: Dist{Type: registryapi.TypeZip, Digest: digest}}
}

func TestFindOutdated(t *testing.T) {
	url, _ := registry(t,
		versioned("acme/series", "19.0.1.0.0", "19.0.1.1.0", "18.0.2.0.0"),
		versioned("acme/pinned", "19.0.1.0.0", "19.0.2.0.0"),
		versioned("acme/current", "19.0.1.0.0"),
		versioned("acme/branch", "dev-main", "19.0.1.0.0"),
		versioned("acme/dependency", "19.0.1.0.0", "19.0.1.0.1"),
		versioned("acme/dev-only", "dev-main"),
	)
	t.Cleanup(viper.Reset)
	indexes := manifest.Indexes{{Name: "a", Url: url, Type: "registry"}}

	require := map[string]string{
		"acme/series":   "19.0",
		"acme/pinned":   "19.0.1.0.0",
		"acme/current":  "19.0",
		"acme/branch":   "dev-main",
		"acme/dev-only": "dev-main",
	}
	old := "sha256:0000000000000000000000000000000000000000000000000000000000000000"
	packages := map[string]LockedPackage{
		"acme/series":     lockedAt("19.0.1.0.0", digestOf("19.0.1.0.0"), true),
		"acme/pinned":     lockedAt("19.0.1.0.0", digestOf("19.0.1.0.0"), true),
		"acme/current":    lockedAt("19.0.1.0.0", digestOf("19.0.1.0.0"), true),
		"acme/branch":     lockedAt("dev-main", old, true),
		"acme/dependency": lockedAt("19.0.1.0.0", digestOf("19.0.1.0.0"), false),
		"acme/dev-only":   lockedAt("dev-main", digestOf("dev-main"), true),
	}

	got, err := FindOutdated(require, indexes, "19.0", packages)
	if err != nil {
		t.Fatal(err)
	}
	want := []Outdated{
		{Name: "acme/branch", Direct: true, Current: "dev-main", Wanted: "dev-main", NewBuild: true, Latest: "19.0.1.0.0"},
		{Name: "acme/dependency", Current: "19.0.1.0.0", Wanted: "19.0.1.0.1", Latest: "19.0.1.0.1"},
		{Name: "acme/pinned", Direct: true, Current: "19.0.1.0.0", Wanted: "19.0.1.0.0", Latest: "19.0.2.0.0"},
		{Name: "acme/series", Direct: true, Current: "19.0.1.0.0", Wanted: "19.0.1.1.0", Latest: "19.0.1.1.0"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("FindOutdated() =\n%+v\nwant\n%+v", got, want)
	}
}

func TestFindOutdatedStopsOnAnUnknownAddon(t *testing.T) {
	url, _ := registry(t)
	t.Cleanup(viper.Reset)
	indexes := manifest.Indexes{{Name: "a", Url: url, Type: "registry"}}

	_, err := FindOutdated(map[string]string{"acme/gone": "19.0"}, indexes, "19.0", map[string]LockedPackage{
		"acme/gone": lockedAt("19.0.1.0.0", digestOf("19.0.1.0.0"), true),
	})
	if err == nil {
		t.Fatal("FindOutdated() = nil error, want one for an addon the index does not have")
	}
}
