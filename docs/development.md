# Work on kamar

[Contributing](../CONTRIBUTING.md) has how to set kamar up and propose a change; this page, the checks and the database.

## Checks

Every pull request to `main` and every push to `main` runs `.github/workflows/ci.yml`: on a pull request it
tests the merge with `main` as it is then. `make test` runs the same at home, which is, one by one:

```sh
go vet ./...
go test ./...
cd ui && pnpm install --frozen-lockfile && pnpm check
go run ./scripts/pluginversion origin/main
go run ./scripts/commits origin/main
make app
cd app && GOWORK=off go test $(GOWORK=off go list ./... | grep -v '^github.com/17tayyy/kamar/app$')
```

`scripts/commits`, the `commits` job of a pull request, fails when a commit since the base is not
`type(scope): description`. `make app` builds the desktop app, the `app` job.

`scripts/pluginversion`, the `plugin` job of a pull request, fails when the branch changes something under
`plugin/` against where it left the base and `version` in `plugin/.claude-plugin/plugin.json` is not greater
(semver) than the base's: `claude plugin update` compares that version, and a computer that installed the
plugin from a marketplace would keep the old files. It lists the files that changed and the version to set. If
`.claude-plugin/marketplace.json` gives the plugin a version, it has to be the same. It counts uncommitted and
new files too. `make plugin-version` runs it alone, against `origin/main` or `BASE=<ref>`; as a kamar gate:

```yaml
- plugin= make plugin-version
```

`pnpm check` in `ui/`, the `ui` job, checks its types, its format and its tests; as a kamar gate, which runs
only for what it covers:

```yaml
- ui[ui/**,NOTICE]=cd ui && pnpm install --frozen-lockfile && pnpm check
```

On a push to `main`, once those pass, the `build` job runs `make server` with the version `make deploy` would
give the same commit (`git describe --always --dirty --exclude='*'`) and publishes what it makes as the
prerelease `build-<version>`, at that commit, with one file, `kamar-<version>.zip`: the Linux binary
`kamar-linux-amd64`, with the desktop app inside, the binaries of `dist/` and `SHA256SUMS`. Releases do not
count against the account's storage for Actions, as artifacts did. The job keeps the three newest of these
prereleases and deletes the older ones with their tags; they are not releases, and `install.sh`, which follows
the latest release, never takes them. It is on the repository's Releases page, or with the GitHub CLI:

```sh
gh release download build-<version> --pattern 'kamar-*.zip'
unzip kamar-<version>.zip
sha256sum -c SHA256SUMS
chmod +x kamar-linux-amd64 dist/*
```

The zip may lose the binaries' executable bit.

## Changing the database

A change to the database is a new file `internal/store/migrations/<YYYYMMDDhhmm>-<what>.sql`, named after the
time it is written, whatever the last one is: kamar applies the ones a database lacks, in the order of their
names, and records each in its `schema_migrations`. `go test ./internal/store` fails while it has no
fingerprint, and on a published one that changed;
`KAMAR_RECORD_MIGRATIONS=1 go test ./internal/store -run TestPublishedMigrationsAreNotEdited` records it in
`internal/store/testdata/migrations/`. A published step is never edited: what changes goes in a new file.
