# logout

Forget the token that [`login`](login.md) stored for a registry.

```console
$ odoopack logout https://registry.example.com
✓ signed out of registry.example.com
› the token is only forgotten on this machine, revoke it in the registry under Profile, Tokens
```

## Usage

```
odoopack logout <registry-url>
```

## Arguments

- `<registry-url>`: the base URL of the registry, as passed to `login`. Only its host, including a non-default port, is used.

## Behavior

1. Removes the token for the host from the keychain and from the fallback file `odoopack/auth.json` in the user config directory.
2. Prints `not signed in to <host>` when neither held a token.
3. Warns when `ODOOPACK_AUTH` still holds a token for the host, since later commands keep sending that one.

`logout` only forgets the token on this machine. The registry has no endpoint for a token to revoke itself, so the token stays valid until it expires. To revoke it right away, sign in to the registry and remove it in your profile under **Tokens**.
