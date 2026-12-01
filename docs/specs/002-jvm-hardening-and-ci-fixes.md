# SPEC-002: JVM v0.1.0 Post-Merge Hardening, CI Fixes & Release Readiness

- **Spec ID:** `SPEC-002`
- **Title:** JVM v0.1.0 Post-Merge Hardening, CI Fixes & Release Readiness
- **Author:** Htay Than Aung (`git:user.name`)
- **Date:** 2026-12-01
- **Task Cost Class:** `Class L: Full Spec`
- **AI Boundary Tier:** `Tier 2: Human Approval Required`
- **Data Classification:** `Public`
- **Status:** `IMPLEMENTED` (approved by Htay Than Aung on 2026-12-01; verified Red -> Green)

---

## Part A: Core Micro-Spec

### 1. Problem, Goals & Non-Goals

- **Problem Statement:** Post-merge review of `master` (`4306f18`) and live GitHub Actions RCA (`Run #46388026903`) identified:
  1. Three CI/release configuration defects (`macos-14` runner retired on GitHub Actions, ShellCheck SC2016 in `install.sh:88`, Node.js 20 deprecation warnings on `actions/checkout@v4` & `actions/setup-go@v5`, and GoReleaser v2 deprecation of `brews:` in favor of `homebrew_casks:`).
  2. Three implementation gaps relative to the `SPEC-001` blueprint (`.netrc` / `_netrc` mirror credential fallback, PowerShell `--auto` `global:prompt` hook wiring, and `EvalSymlinks` resolution for the `*` active marker in `jvm ls`).
  3. Missing HTTP connection pool limits and transient 5xx/429 retry-with-jitter resilience (`/pb-net-design`), hot-path SLA benchmarks (`/pb-perf-test`), `CHANGELOG.md`, and `.github/pull_request_template.md`.
- **Goals:**
  1. Make GitHub Actions CI 100% green across `macos-latest`, `windows-latest`, and `ubuntu-latest` with zero deprecation warnings, verified `shellcheck`, and `goreleaser check`.
  2. Complete `.netrc` / `_netrc` HTTPS authentication fallback with secret redaction and cross-host redirect credential stripping.
  3. Add bounded HTTP connection pooling and capped exponential backoff with full jitter on transient `429`/`502`/`503`/`504` responses.
  4. Wire PowerShell's `global:prompt` in `--auto` mode and fix symlink/junction resolution in `jvm ls`.
  5. Add Go SLA benchmarks (`< 30 ms` local switch, `< 100 ms` `jvm ls`), `CHANGELOG.md`, and `.github/pull_request_template.md`.
- **Non-Goals:**
  - Pushing a public `v0.1.0` tag before human release-owner verification of green `master` CI.
  - Adding `--skip-verify` or `--allow-http` bypass flags.

---

### 2. Numbered Requirements & Testable Acceptance Criteria (`[REQ-002-XX]`)

- **`[REQ-002-01]` CI Matrix, ShellCheck & GoReleaser v2 Compliance:**
  - **Given** `.github/workflows/ci.yml`, `.github/workflows/release.yml`, `.goreleaser.yaml`, and `install.sh`,
  - **When** `shellcheck -s sh install.sh`, `goreleaser check`, and GitHub Actions CI run,
  - **Then** `macos-latest`, `windows-latest`, and `ubuntu-latest` jobs execute on `@v7` Node 24 actions without deprecation warnings, `shellcheck` exits `0`, and `.goreleaser.yaml` validates cleanly using `homebrew_casks:` and `scoops:`.

- **`[REQ-002-02]` Host-Matched `.netrc` / `_netrc` HTTPS Mirror Auth Fallback:**
  - **Given** no `JVM_MIRROR_TOKEN` env var and a `.netrc` file (`$NETRC`, `~/.netrc`, or `~/_netrc`) containing `machine <host> login <user> password <secret>`,
  - **When** `download.Client` requests an `https://<host>/...` resource,
  - **Then** HTTP Basic Auth is sent to `<host>`, stripped automatically if redirected to a different host, overridden when `JVM_MIRROR_TOKEN` is set, and `<secret>` is redacted (`[REDACTED]`) from all error strings.

- **`[REQ-002-03]` Bounded Connection Pool & Transient Retry with Full Jitter:**
  - **Given** an upstream HTTPS server returning transient `429`, `502`, `503`, or `504` before succeeding,
  - **When** `FetchBytes` or `DownloadVerified` executes,
  - **Then** it retries up to 3 total attempts using capped exponential backoff with full jitter and succeeds, whereas permanent `4xx` responses (e.g., `404`) fail immediately without retrying.

- **`[REQ-002-04]` PowerShell `--auto` Prompt Hook Wiring:**
  - **Given** `shell.InitScript(shell.ShellPowerShell, jvmHome, true)`,
  - **When** generated and inspected,
  - **Then** it defines `global:Invoke-JvmAutoUse` and idempotently wraps `function global:prompt` (preserving any existing prompt in `global:__jvmOrigPrompt`) so directory changes trigger `.jvmrc` resolution automatically.

- **`[REQ-002-05]` Symlink & Junction Active Marker in `jvm ls`:**
  - **Given** `JAVA_HOME` set to `~/.jvm/current` (pointing via symlink or NTFS junction to an installed or system JDK),
  - **When** `jvm ls` runs,
  - **Then** the resolved target JDK row displays both `* ` (active) and `(default)`.

- **`[REQ-002-06]` Hot-Path SLA Benchmarks & Release Governance Docs:**
  - **Given** `internal/perf/bench_test.go`, `CHANGELOG.md`, and `.github/pull_request_template.md`,
  - **When** `go test -race ./...` and `go test -bench=. ./internal/perf/...` run,
  - **Then** local version switching completes in `< 30 ms` (`p95`) and `jvm ls` completes in `< 100 ms` (`p95`), and repository release/PR templates satisfy Trellis DoD.

---

### 3. Security, Privacy & AI-Boundary Check

- [x] **No Tier 3 Violations:** Zero real credentials, customer data, or weakened assertions.
- **Tier 2 Areas Touched:** `.netrc` credential parsing & secret redaction, HTTP transport resilience, PowerShell prompt hook, CI/release pipelines.

---

### 4. Traceability & Test Plan

| Requirement ID | Test Level | Target Test File & Test Name |
| :--- | :--- | :--- |
| `[REQ-002-01]` | Lint / Contract | `shellcheck -s sh install.sh`, `goreleaser check`, `.github/workflows/ci.yml` |
| `[REQ-002-02]` | Integration / Security | `internal/download/download_test.go :: TestReq002_02_NetrcAuthRedirectStripAndRedaction` |
| `[REQ-002-03]` | Integration | `internal/download/download_test.go :: TestReq002_03_RetryBackoffOnTransient503` |
| `[REQ-002-04]` | Unit | `internal/shell/shell_test.go :: TestReq002_04_PowerShellAutoWrapsPrompt` |
| `[REQ-002-05]` | Integration | `internal/cli/cli_test.go :: TestReq002_05_ListHighlightsActiveViaSymlink` |
| `[REQ-002-06]` | Performance / SLA | `internal/perf/bench_test.go :: TestReq002_06_HotPathLatencySLA` + `Benchmark*` |

---

## Part B: Extended Architecture & Operational Notes

### 5. Context & Architecture Background
- Extends [SPEC-001](001-jvm-core.md), [ADR-0001](../decisions/0001-shell-and-switching-architecture.md), and [ADR-0002](../decisions/0002-multi-vendor-mirrors-and-integrity.md).

### 6. Edge Cases, Concurrency & Failure Modes
- **`.netrc` Parsing:** Supports multi-line and single-line `machine <host> login <user> password <pass>` and `default` tokens, ignores `#` comments, caps file size at `64 KB`, and never fails if `~/.netrc` does not exist.
- **Retry Safety:** Only idempotent `GET` requests are retried, strictly honoring `ctx.Done()` cancellation; partial temp files in `DownloadVerified` are truncated cleanly before each retry attempt.
- **PowerShell Prompt Re-Sourcing:** Guards `Copy-Item Function:\prompt Function:\global:__jvmOrigPrompt` with `if (-not (Test-Path Function:\global:__jvmOrigPrompt))` to prevent infinite prompt recursion if `$PROFILE` is sourced multiple times.

### 7. Performance SLA & Complexity Constraints
- HTTP pool: `MaxIdleConns=32`, `MaxIdleConnsPerHost=8`, `MaxConnsPerHost=16`, `IdleConnTimeout=60s`.
- Retry budget: max `3` attempts (`1` initial + `2` retries), base delay `150ms`, cap `1.5s`, full uniform jitter `[0, min(cap, base * 2^attempt)]`.
- Local CLI SLA: `p95 < 30 ms` for `__env use` / `current`, `p95 < 100 ms` for `ls`.

### 8. Design Notes & Alternatives Considered
- Pure Go `.netrc` parser avoids external third-party dependencies while maintaining `CGO_ENABLED=0` static builds.
- GoReleaser v2 `homebrew_casks:` replaces deprecated `brews:` for pre-compiled macOS/Linux binaries.

### 9. Rollout, Migration & Rollback Plan
- Atomic Conventional Commits pushed to `master`; local `~/.jvm/bin/jvm` updated in place.
- Rollback via `git revert <commit>` and rebuilding `~/.jvm/bin/jvm`.

### 10. Open Questions & Human Sign-Off
- **Human Approval:**
  - [x] Approved by `Htay Than Aung` (`git:user.name`) on `2026-12-01`
