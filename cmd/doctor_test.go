package cmd

import (
	"os"
	"strings"
	"testing"

	"github.com/wimwenigerkind/odoopack/pkg/lockfile"
	"github.com/wimwenigerkind/odoopack/pkg/manifest"
)

func TestCheckLockfile(t *testing.T) {
	m := manifest.NewManifest("acme-project", "addons/odoopack", "19.0")
	fresh, err := lockfile.ComputeHash(m.Require, m.Indexes, m.OdooSeries)
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name     string
		lockfile string
		want     checkResult
		message  string
	}{
		{"missing", "", checkWarn, "no lockfile found"},
		{"broken", `{"format_version": 1,`, checkError, "odoopack.lock"},
		{"stale", `{"format_version": 1, "content_hash": "sha256:0000000000000000000000000000000000000000000000000000000000000000", "packages": {}}`, checkWarn, "out of date"},
		{"fresh", `{"format_version": 1, "content_hash": "` + fresh + `", "packages": {}}`, checkOK, "up to date (0 package(s))"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			if tc.lockfile != "" {
				if err := os.WriteFile(lockfile.FileName, []byte(tc.lockfile), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			got, msg := checkLockfile(m)
			if got != tc.want || !strings.Contains(msg, tc.message) {
				t.Errorf("checkLockfile() = %d %q, want %d and a message containing %q", got, msg, tc.want, tc.message)
			}
		})
	}
}
