/*
Copyright © 2026 Wim Wenigerkind
*/
package cmd

import (
	"context"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"time"

	"github.com/spf13/cobra"
	"github.com/wimwenigerkind/odoopack/pkg/auth"
	"github.com/wimwenigerkind/odoopack/pkg/httpclient"
	"github.com/wimwenigerkind/odoopack/pkg/ui"
)

var loginNoBrowser bool

var loginCmd = &cobra.Command{
	Use:   "login <registry-url>",
	Short: "Sign in to a registry and store its token",
	Args:  cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		registry := args[0]
		host, err := auth.Host(registry)
		if err != nil {
			fatal(err)
		}

		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()

		flow := auth.DeviceFlow{
			BaseURL: registry,
			Client:  httpclient.Metadata,
			Now:     time.Now,
			Sleep:   sleep,
			Prompt: func(code auth.DeviceCode) {
				ui.Notice("open %s and enter the code %s", code.VerificationURI, ui.Heading(code.UserCode))
				if !loginNoBrowser {
					target := code.VerificationURIComplete
					if target == "" {
						target = code.VerificationURI
					}
					openBrowser(target)
				}
				ui.Notice("waiting for the sign-in to be confirmed (Ctrl-C to cancel)")
			},
		}
		token, err := flow.Run(ctx)
		if errors.Is(err, context.Canceled) {
			fatal(errors.New("sign-in cancelled"))
		}
		if err != nil {
			fatal(err)
		}

		fallback, err := auth.SaveToken(host, token)
		if err != nil {
			fatal(err)
		}
		if fallback != nil {
			ui.Warn("no keychain available (%v), stored the token in %s", fallback.Cause, fallback.File)
		}
		ui.Success("signed in to %s", host)
		if current, err := auth.TokenForURL(registry); err == nil && current != token {
			ui.Warn("ODOOPACK_AUTH holds another token for %s and takes precedence", host)
		}
	},
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// openBrowser is best effort: the printed link works without it. The registry
// chooses the link, so only https (or http to this machine) is handed to the
// opener, never a file or a custom scheme.
func openBrowser(target string) {
	u, err := url.Parse(target)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || httpclient.RequireHTTPS(u, "open") != nil {
		return
	}
	var c *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		c = exec.Command("open", u.String())
	case "windows":
		c = exec.Command("rundll32", "url.dll,FileProtocolHandler", u.String())
	default:
		c = exec.Command("xdg-open", u.String())
	}
	if c.Start() == nil {
		go func() { _ = c.Wait() }()
	}
}

func init() {
	loginCmd.Flags().BoolVar(&loginNoBrowser, "no-browser", false, "print the link without opening the browser")
	rootCmd.AddCommand(loginCmd)
}
