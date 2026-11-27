# Contributing to JVM

## Development Prerequisites

- Go 1.26+ (`brew install go` on macOS, `scoop install go` on Windows)

## Local Build & Verification

```sh
go vet ./...
go test -v -race -cover ./...
go build -o bin/jvm ./cmd/jvm
./bin/jvm doctor
```

## Engineering Standards

- Follow **Red -> Green** testing: add failing `[REQ-NNN-XX]` unit/integration tests before implementing changes.
- Never delete, skip, or weaken existing tests or security assertions.
- Use **Conventional Commits** (`<type>(<scope>): <lowercase imperative summary>`, max 72 chars, no trailing period).
- Keep `*.sh` files using LF line endings and executable permissions (`chmod +x`), and Windows `*.bat`/`*.cmd`/`*.ps1` files using CRLF line endings (enforced via `.gitattributes`).
- Never commit secrets, tokens, `.env` files, or downloaded JDK archives.
