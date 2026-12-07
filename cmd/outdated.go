package cmd

import (
	"os"

	"github.com/spf13/cobra"
	"github.com/wimwenigerkind/odoopack/pkg/lockfile"
	"github.com/wimwenigerkind/odoopack/pkg/manifest"
	"github.com/wimwenigerkind/odoopack/pkg/ui"
)

var outdatedCmd = &cobra.Command{
	Use:   "outdated",
	Short: "Show locked addons that have a newer version or build",
	Args:  cobra.NoArgs,
	Run: func(cmd *cobra.Command, args []string) {
		directOnly, _ := cmd.Flags().GetBool("direct")
		strict, _ := cmd.Flags().GetBool("strict")

		m, err := manifest.Load()
		if err != nil {
			fatal(err)
		}
		lock, err := lockfile.LoadOrNew()
		if err != nil {
			fatal(err)
		}
		if len(lock.Packages) == 0 {
			ui.Info("no dependencies (run 'odoopack install')")
			return
		}
		if stale, err := lockfile.IsStale(m.Require, m.Indexes, m.OdooSeries, lock.Packages, lock.ContentHash); err == nil && stale {
			ui.Warn("%s is out of date (run 'odoopack install')", lockfile.FileName)
		}

		found, err := lockfile.FindOutdated(m.Require, m.Indexes, m.OdooSeries, lock.Packages)
		if err != nil {
			fatal(err)
		}

		var rows [][]string
		for _, o := range found {
			if directOnly && !o.Direct {
				continue
			}
			rows = append(rows, outdatedRow(o))
		}
		if len(rows) == 0 {
			ui.Success("all addons are up to date")
			return
		}
		ui.Println(ui.Table([]string{"Name", "Current", "Wanted", "Latest"}, rows))
		if strict {
			os.Exit(1)
		}
	},
}

func outdatedRow(o lockfile.Outdated) []string {
	name := o.Name
	if !o.Direct {
		name += ui.Muted(" (dependency)")
	}
	wanted := o.Wanted
	if o.NewBuild {
		wanted += ui.Muted(" (new build)")
	}
	latest := o.Latest
	if latest == "" {
		latest = ui.Muted("-")
	}
	return []string{name, o.Current, wanted, latest}
}

func init() {
	outdatedCmd.Flags().Bool("direct", false, "Only show addons the manifest requires")
	outdatedCmd.Flags().Bool("strict", false, "Exit with status 1 when an addon is outdated")
	rootCmd.AddCommand(outdatedCmd)
}
