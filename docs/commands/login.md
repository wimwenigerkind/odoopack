# login

Sign in to a registry in the browser and store the token it issues, so that later commands send it automatically.

```console
$ odoopack login https://registry.example.com
› open https://registry.example.com/device and enter the code WDJB-MJHT
› waiting for the sign-in to be confirmed (Ctrl-C to cancel)
✓ signed in to registry.example.com
```

## Usage

```
odoopack login <registry-url> [--no-browser]
```

## Arguments

- `<registry-url>`: the base URL of the registry, the same URL as its index in `odoopack.json`, for example `https://registry.example.com`. It must use `https`; plain `http` is only allowed for `localhost` and loopback addresses, for a registry under development. A URL with credentials, a query or a fragment is refused.

## Flags

| Flag | Default | Description |
| --- | --- | --- |
| `--no-browser` | `false` | Print the link and the code without opening the browser, for example on a machine without a desktop. |

## Behavior

`login` uses the OAuth 2.0 device authorization grant ([RFC 8628](https://datatracker.ietf.org/doc/html/rfc8628)):

1. Asks the registry for a one-time code.
2. Prints the code and the verification link to stderr and opens the link in the default browser, with the code already filled in. When the browser does not open, open the printed link yourself on any device and enter the code.
3. Waits while you sign in to the registry and confirm the code. It asks the registry every few seconds, at the pace the registry sets, and gives up when the code expires after a few minutes. Ctrl-C cancels.
4. Stores the token for the host of the registry and prints which host is signed in.

The token gets the default scope of the registry, read access to addons (`addons:read`). Each run of `login` issues a new token and replaces the stored one; the old token stays valid until it expires or is revoked in the registry.

When the sign-in does not complete, `login` stops with an error and stores nothing:

| Case | Message |
| --- | --- |
| You denied the request in the browser | `the sign-in was denied in the browser` |
| The code expired before you confirmed it | `the code expired before the sign-in was confirmed: run odoopack login again` |
| The registry does not know the odoopack client | `... does not accept odoopack as a client (invalid_client: ...)` |
| The registry fails | `registry ... returned 503 Service Unavailable: ...` |

The one-time code shown on screen is not secret on its own. The device code the CLI polls with and the token itself are never printed.

## Where the token is stored

The token is stored by host, including a non-default port (`registry.example.com`, `registry.example.com:8443`), in the keychain of the operating system: the macOS Keychain, the Windows Credential Manager, or the Secret Service (GNOME Keyring, KWallet) on Linux.

When no keychain is available, for example on a Linux server without a Secret Service, `login` says so and stores the token in a file instead:

```console
! no keychain available (...), stored the token in /home/me/.config/odoopack/auth.json
```

The file is in the user config directory (`$XDG_CONFIG_HOME/odoopack/auth.json` or `~/.config/odoopack/auth.json` on Linux, `~/Library/Application Support/odoopack/auth.json` on macOS, `%AppData%\odoopack\auth.json` on Windows). It is readable by your user only (mode `0600`) and has the same shape as `ODOOPACK_AUTH`:

```json
{
  "bearer": {
    "registry.example.com": "<token>"
  }
}
```

A token in `ODOOPACK_AUTH` takes precedence over one stored by `login`. See [Private registries](../guides/private-registries.md#how-a-token-is-chosen).

To forget the token, run [`logout`](logout.md).
