# Contributing

Issues and pull requests are welcome. For anything larger than a small fix, open an issue first so we can agree on
the approach.

## Development

Requirements: Go (version in `go.mod`), Docker with Compose, and Terraform or OpenTofu.

```sh
make build          # compile
make test           # unit tests
make lint           # golangci-lint
make docs           # regenerate docs/ after changing a schema or an example
make testacc-up     # start Nextcloud and PostgreSQL in Docker (NEXTCLOUD_VERSION=35 by default)
make testacc        # acceptance tests against it
make testacc-down   # remove the containers and volumes
```

## Pull requests

- One change per pull request, with tests: a unit test, and an acceptance test for new resources or attributes.
- Run `make docs` and commit the result; CI fails when `docs/` is out of date.
- Add a line under "Unreleased" in `CHANGELOG.md`.
- Pull requests are squash-merged once CI is green and a maintainer has reviewed them.

## Releases

Maintainers tag `vX.Y.Z` on `main`. The release workflow builds, signs and publishes the binaries, and the Terraform
and OpenTofu registries pick the release up from the tag.
