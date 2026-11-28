/*
Copyright © 2026 Wim Wenigerkind
*/
package cmd

import (
	"github.com/spf13/cobra"
	"github.com/wimwenigerkind/odoopack/pkg/auth"
	"github.com/wimwenigerkind/odoopack/pkg/ui"
)

var logoutCmd = &cobra.Command{
	Use:   "logout <registry-url>",
	Short: "Forget the token stored for a registry",
	Args:  cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		registry := args[0]
		host, err := auth.Host(registry)
		if err != nil {
			fatal(err)
		}
		removed, err := auth.DeleteToken(host)
		if err != nil {
			fatal(err)
		}
		if !removed {
			ui.Info("not signed in to %s", host)
		} else {
			ui.Success("signed out of %s", host)
			// The registry has no endpoint for a token to revoke itself.
			ui.Info("the token is only forgotten on this machine, revoke it in the registry under Profile, Tokens")
		}
		if token, err := auth.TokenForURL(registry); err == nil && token != "" {
			ui.Warn("ODOOPACK_AUTH still holds a token for %s", host)
		}
	},
}

func init() {
	rootCmd.AddCommand(logoutCmd)
}
