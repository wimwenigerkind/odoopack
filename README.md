# odoopack

A package manager for Odoo addons. odoopack resolves addon dependencies from one or more registries, pins exact versions in a lockfile, and installs the addons into your project's addons path.

> [!IMPORTANT]
> **Upgrading from v0.0.12 or older:** the formats of `odoopack.json` and `odoopack.lock` changed and older files are no longer read. Migrate the manifest and resolve the lockfile again:
>
> ```console
> $ jq 'with_entries(.key |= ({"odoo":"odoo_series","addons_path":"addons_dir"}[.] // .)) | .indexes |= (if type == "object" then to_entries | map({name: .key} + .value) else . end)' odoopack.json > odoopack.json.new && mv odoopack.json.new odoopack.json
> $ rm -f odoopack.lock && odoopack update
> ```
>
> Environment variables are now read only with the `ODOOPACK_` prefix.

## Features

- Declarative project manifest (`odoopack.json`) listing required addons and registries.
- Reproducible installs via a lockfile (`odoopack.lock`) with checksum verification.
- A shared package store: each addon version is downloaded and stored once, and projects hard link to it.
- Multiple registries per project, plus a built-in default.
- Private registries via bearer tokens: `odoopack login` signs in through the browser, CI passes a token in `ODOOPACK_AUTH`.
- First-class CI support through the [setup-odoopack](https://github.com/wimwenigerkind/setup-odoopack) GitHub Action.

## Install

### Homebrew (macOS/Linux)

```console
$ brew tap wimwenigerkind/homebrew-tap
$ brew install --cask odoopack
```

### Docker

```console
$ docker run --rm -v "$PWD:/work" -w /work ghcr.io/wimwenigerkind/odoopack:latest install
```

### Binary releases

Download the archive for your platform from the [releases](https://github.com/wimwenigerkind/odoopack/releases), extract the `odoopack` binary, and place it on your `PATH`.

### Verify a release

Every release archive, its checksums file and the Docker image carry a build provenance attestation signed by the release workflow. Verify them with the [GitHub CLI](https://cli.github.com/):

```console
$ gh attestation verify odoopack_Linux_x86_64.tar.gz --repo wimwenigerkind/odoopack
$ gh attestation verify oci://ghcr.io/wimwenigerkind/odoopack:latest --repo wimwenigerkind/odoopack
```

## Quickstart

```console
$ odoopack init
$ odoopack require acme/health-check@19.0.1.0.0
$ odoopack install
```

Point Odoo at the addons path (default `addons/odoopack/`) and you are done. Commit `odoopack.json` and `odoopack.lock` so that `odoopack install` reproduces the exact versions everywhere.

## Documentation

The documentation lives at [odoopack.dev](https://odoopack.dev/docs/cli):

- [Get started](https://odoopack.dev/docs/cli/get-started/installation)
- [Commands](https://odoopack.dev/docs/cli/commands)
- [Guides](https://odoopack.dev/docs/cli/guides/private-registries): private registries
- [Reference](https://odoopack.dev/docs/cli/reference/manifest): manifest, lockfile, configuration
- [setup-odoopack](https://odoopack.dev/docs/setup-odoopack): CI on GitHub and Forgejo Actions

## License

[MIT](LICENSE)
