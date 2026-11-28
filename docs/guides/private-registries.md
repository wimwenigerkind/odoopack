# Private registries

Registries that serve private addons require a bearer token. Interactive users get one with `odoopack login`; CI passes one through `ODOOPACK_AUTH`. odoopack sends this token both when looking up an addon and when downloading its zip distribution. Every request also carries `User-Agent: odoopack/<version>`, so a registry can tell which odoopack release is asking.

## Signing in interactively

On your own machine, sign in once per registry:

```console
$ odoopack login https://registry.example.com
$ odoopack install
```

[`login`](../commands/login.md) opens the registry in the browser, where you sign in and confirm a one-time code. The token it gets is stored in the keychain of the operating system, or in a file readable only by you when there is no keychain, and every later command sends it to that registry. [`logout`](../commands/logout.md) forgets it again.

## Providing a token in CI

In CI and other non-interactive environments, pass the token through the `ODOOPACK_AUTH` environment variable, which holds a JSON object mapping registry hosts to tokens:

```json
{
  "bearer": {
    "registry.example.com": "<token>",
    "https://registry.example.com": "<token>"
  }
}
```

```console
$ export ODOOPACK_AUTH='{"bearer":{"registry.example.com":"<token>"}}'
$ odoopack install
```

A token is matched against a registry by host. Both the bare host (`registry.example.com`) and the scheme-qualified form (`https://registry.example.com`) are accepted as keys, and either matches a registry configured with that URL.

Because the value is keyed by host, a single `ODOOPACK_AUTH` can hold tokens for several registries at once.

When `ODOOPACK_AUTH` is set but is not a JSON object of this form, for example because of a typo in `bearer`, odoopack stops with an error instead of resolving without a token.

## How a token is chosen

For every request, odoopack looks for a token for the host of the URL, including a non-default port, in this order:

1. `ODOOPACK_AUTH`.
2. The keychain, where `odoopack login` stores tokens.
3. The file `odoopack/auth.json` in the user config directory, where `odoopack login` stores tokens when no keychain is available.

The first one that has a token for the host wins. A token in `ODOOPACK_AUTH` therefore overrides a login, and a CI job that sets it behaves the same whether or not someone ran `login` on the machine.

## Pointing a project at a private registry

Add the registry as an index in the manifest, then require addons as usual:

```console
$ odoopack index add company https://registry.example.com
$ odoopack require acme/health-check@19.0.1.0.0
```

`index add` puts the new index first, so it is searched before the public default registry that [`init`](../commands/init.md) added. The default registry is only asked for addons your indexes answer with "not found" (HTTP 404), with or without a token. Any other answer stops the resolution with an error instead: a 401 or 403, for example from an expired token, a 5xx, a timeout or an unavailable private registry. To resolve from your own registries only, remove it:

```console
$ odoopack index remove default
```

See the [`index`](../commands/index-command.md) command and the [Configuration](../reference/configuration.md) reference.

## Security

- Never commit `ODOOPACK_AUTH` or raw tokens to the repository.
- `odoopack logout` only forgets a token on this machine. To revoke it, remove it in the registry under your profile, **Tokens**.
- In CI, store the token as a secret and pass it through the environment. See [CI with GitHub Actions](ci-github-actions.md).
- A token is only sent over `https`. Plain `http` is allowed for `localhost` and loopback addresses, for a registry under development; for any other `http://` index that has a token, odoopack stops with an error that names the URL.
- When a registry redirects to another scheme, host or port, the token is not sent along, and a redirect from `https` to `http` is refused.
