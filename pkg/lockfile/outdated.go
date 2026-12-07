package lockfile

import (
	"fmt"
	"sort"
	"sync"

	"github.com/wimwenigerkind/odoopack-spec/version"
	"github.com/wimwenigerkind/odoopack/pkg/index"
	"github.com/wimwenigerkind/odoopack/pkg/manifest"
)

// maxParallelLookups bounds the registry requests Outdated sends at once.
const maxParallelLookups = 8

// Outdated is a locked package for which the indexes have something newer.
type Outdated struct {
	Name    string
	Direct  bool
	Current string
	// Wanted is what update locks under the package's requirement. NewBuild
	// marks a dev version whose branch moved on since it was locked.
	Wanted   string
	NewBuild bool
	// Latest is the newest release of the project's series, empty when it has
	// none.
	Latest string
}

// FindOutdated looks every locked package up again, the way update would, and
// returns those whose wanted version, build or latest release differs, sorted
// by name.
func FindOutdated(require map[string]string, indexes manifest.Indexes, odooSeries string, packages map[string]LockedPackage) ([]Outdated, error) {
	names := make([]string, 0, len(packages))
	for name := range packages {
		names = append(names, name)
	}
	sort.Strings(names)

	results := make([]*Outdated, len(names))
	errs := make([]error, len(names))
	sem := make(chan struct{}, maxParallelLookups)
	var wg sync.WaitGroup
	for i, name := range names {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			results[i], errs[i] = outdated(require, indexes, odooSeries, name, packages[name])
		})
	}
	wg.Wait()

	var found []Outdated
	for i := range names {
		if errs[i] != nil {
			return nil, errs[i]
		}
		if results[i] != nil {
			found = append(found, *results[i])
		}
	}
	return found, nil
}

func outdated(require map[string]string, indexes manifest.Indexes, odooSeries, name string, pkg LockedPackage) (*Outdated, error) {
	constraint, direct := require[name]
	if !direct {
		constraint = odooSeries
	}
	wanted, err := index.LookupLocked(indexes, pkg.IndexURL, name, constraint, odooSeries)
	if err != nil {
		return nil, err
	}

	latest := wanted.Version
	if constraint != odooSeries {
		// The wanted lookup already reached this index, so a failure here
		// means the addon has no release in the series, which is no error.
		if l, err := index.LookupLocked(indexes, pkg.IndexURL, name, odooSeries, odooSeries); err == nil {
			latest = l.Version
		} else {
			latest = ""
		}
	}
	if latest != "" {
		if v, err := version.Parse(latest); err != nil || !v.IsRelease() {
			latest = ""
		}
	}

	o := Outdated{
		Name:     name,
		Direct:   direct,
		Current:  pkg.Version,
		Wanted:   wanted.Version,
		NewBuild: wanted.Version == pkg.Version && wanted.Digest != "" && wanted.Digest != pkg.Dist.Digest,
		Latest:   latest,
	}
	newer, err := newerRelease(o.Latest, o.Current)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if o.Wanted == o.Current && !o.NewBuild && !newer {
		return nil, nil
	}
	return &o, nil
}

// newerRelease reports whether latest is a release newer than current. A dev
// version is never compared with a release.
func newerRelease(latest, current string) (bool, error) {
	if latest == "" {
		return false, nil
	}
	c, err := version.Parse(current)
	if err != nil {
		return false, fmt.Errorf("locked version: %w", err)
	}
	if !c.IsRelease() {
		return false, nil
	}
	l, err := version.Parse(latest)
	if err != nil {
		return false, err
	}
	return version.Compare(l, c) > 0, nil
}
