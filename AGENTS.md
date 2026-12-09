# gocal-tui

Local-first terminal calendar for Google Calendar.
`prd.md` holds the requirements.
`ARCHITECTURE.md` holds the layering and the phase map.

## Build and test

The root filesystem is read-only on this machine, so `GOPATH` must point at a writable cache.

```sh
export GOPATH=/home/m0xu/.cache/go GOMODCACHE=/home/m0xu/.cache/go/pkg/mod
go build ./... && go vet ./... && go test ./...
```

## Rules

- No comments in code.
- Dependencies point one way: `config`, `model`, `store`, `auth`, `gcal`, `sync`, `tui`, `cmd`.
- Interfaces are declared by the consumer.
- `internal/model` is the only shared vocabulary.
- Every package that can fail exports typed errors for `errors.Is`.
