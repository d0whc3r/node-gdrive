# Contributing to `node-gdrive`

Thank you for contributing! This project is written in **Go** and uses Conventional Commits with Release Please and GoReleaser.

## Prerequisites

- **Go 1.26+**
- Optional: `golangci-lint`, `docker`, `goreleaser`

## Local Development

```bash
# Run unit tests with race detector and coverage
go test -race -coverprofile=coverage.out ./...

# Run go vet
go vet ./...

# Run golangci-lint (if installed)
golangci-lint run

# Build binary locally
go build -trimpath -ldflags="-s -w -X main.version=dev" -o node-gdrive ./cmd/node-gdrive
```

## Integration Tests

Live integration tests against Google Drive are gated behind the `integration` build tag so `go test ./...` stays fast and offline:

```bash
DELETE_ALL_FILES=true go test -tags=integration -v ./internal/drive
```

The test deletes every file in the Google Drive account of the token and empties its trash. It skips unless `DELETE_ALL_FILES=true` (or `CI=true`) is set. Use a dedicated test account only.

## Commit Convention

We follow [Conventional Commits](https://www.conventionalcommits.org/):

- `feat: ...` — new feature (minor bump)
- `fix: ...` — bug fix (patch bump)
- `feat!: ...` or `BREAKING CHANGE:` footer — breaking change (major bump)
- `docs:`, `chore:`, `refactor:`, `test:`, `ci:` — non-releasing changes

## Pull Requests

1. Branch from `master`.
2. Add or update unit tests for any behavioral change.
3. Ensure `go test -race ./...` and `go vet ./...` pass cleanly.
4. Open a PR targeting `master`.
