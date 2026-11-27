# SPEC-001: JVM v0.1.0 Cross-Platform Go Java Version Manager

- **Spec ID:** `SPEC-001`
- **Title:** JVM v0.1.0 Cross-Platform Go Java Version Manager
- **Author:** Htay Than Aung (`git:user.name`)
- **Date:** 2026-11-27
- **Task Cost Class:** `Class L: Full Spec` (per `trellis_budget`)
- **AI Boundary Tier:** `Tier 2: Human Approval Required`
- **Data Classification:** `Public` (verified via `trellis_classify`)
- **Status:** `IMPLEMENTED` (approved by Htay Than Aung on 2026-11-27; verified Red -> Green on `feat/jvm-go-cli`)

---

## Part A: Core Micro-Spec

### 1. Problem, Goals & Non-Goals

- **Problem Statement:** The initial JVM prototype relies on unvalidated Bash and Windows Batch scripts with critical defects:
  1. `jvm.bat` and `switch_jdk.bat` execute `setx PATH "%JDK_PATH%\bin;%PATH%" /M`, which merges User and System `PATH`, duplicates entries on every switch, silently truncates Windows Machine `PATH` at 1,024 characters, and fails without Administrator elevation.
  2. `jvm.sh` runs in a subshell (so `export JAVA_HOME`/`PATH` never updates the caller terminal), calls relative `./install.sh`, and checks `~/.jvm/jdk-$VERSION` while Adoptium tarballs extract to versioned release folders (`jdk-21.0.x+y`), causing infinite ~200 MB re-downloads.
  3. `install.sh` hardcodes `linux/x64` (breaking macOS Intel/Apple Silicon and ARM64), omits `set -euo pipefail` and `curl -f`, skips SHA-256 verification, and interpolates unvalidated `$VERSION` into URLs and CWD filenames.
  4. `.jvmrc`, `config/jdk-mappings.json`, and `install.bat` are empty 0-byte placeholders; automated tests, CI, and documentation do not exist.
- **Goals:**
  1. Deliver a single-binary Go CLI (`jvm`, `CGO_ENABLED=0`) with thin shell integration supporting **macOS (`zsh`, `arm64`/`amd64`)** and **Windows (`PowerShell` & `CMD`, `amd64`/`arm64`)** as mandatory `v0.1.0` targets (plus Linux `amd64`/`arm64`).
  2. Provide zero-friction onboarding: verified bootstrap installers (`install.sh`, `install.ps1`, `install.bat`) automatically wire `jvm init` so `jvm ls`, `jvm ls-remote`, `jvm install <spec>`, and `jvm use <spec>` work immediately.
  3. Support multi-vendor open-source JDKs (**Eclipse Adoptium Temurin** [default], **Azul Zulu**, **Amazon Corretto**, **GraalVM**) plus `nvm`-style per-vendor mirror env overrides, enterprise `config/jdk-mappings.json` manifests (including air-gapped mode), corporate HTTP(S) proxies, and custom CA trust stores.
  4. Enforce strict fail-closed banking-grade supply-chain security (HTTPS TLS 1.2+, mandatory SHA-256, Zip/Tar-Slip rejection, strict `.jvmrc` allowlist, zero Admin elevation, zero `--skip-verify` bypasses).
  5. Automate cross-platform CI testing and GoReleaser distribution (`SHA256SUMS`, GitHub Releases, Homebrew tap formula, Windows Scoop manifest).
- **Non-Goals (Out of Scope for `v0.1.0`):**
  - Building or compiling OpenJDK from source.
  - Managing non-JDK runtimes/build tools (Maven, Gradle, Node, Python).
  - System-wide Windows Machine (`HKLM`) registry edits or Admin/sudo elevation.
  - Providing `--skip-verify`, `--skip-checksum`, or `--allow-http` security bypass flags.

---

### 2. Numbered Requirements & Testable Acceptance Criteria (`[REQ-001-XX]`)

- **`[REQ-001-01]` Version Specifier & Alias Resolution:** Parse `[vendor@]version` specifiers (`21`, `17.0.13`, `temurin@21`, `zulu@8`, `corretto@17`, `graalvm@21`) and named aliases (`lts`, custom aliases) using layered config (`bundled config/jdk-mappings.json -> ~/.jvm/config.json -> $JVM_CONFIG`), defaulting to `temurin` when vendor is omitted.
  - **Given** a valid layered configuration with `"default_vendor": "temurin"` and alias `"lts": "temurin@21"`,
  - **When** the parser resolves `"21"`, `"zulu@8"`, `"corretto@17.0.13"`, and `"lts"`,
  - **Then** each resolves deterministically to its canonical `{Vendor, Version, IsExact}` struct, and unknown/malformed inputs return a typed validation error.

- **`[REQ-001-02]` `.jvmrc` & `.java-version` Discovery:** Walk up parent directories from CWD to locate `.jvmrc` (falling back to `.java-version`), ignoring blank lines and `#` comments, strictly validated via allowlist regex (`^[a-zA-Z0-9._@+-]{1,64}$`) without ever sourcing or executing file contents.
  - **Given** a nested project subdirectory where an ancestor directory contains `.jvmrc` with `# team jdk\ntemurin@21\n`,
  - **When** `jvm use` (no args) or `jvm current` resolves the local version,
  - **Then** it selects `temurin@21` from that `.jvmrc`; if `.jvmrc` is absent and `.java-version` exists, it falls back to `.java-version`; if contents contain shell metacharacters or path traversal (`;`, `|`, `&`, `$()`, `..`), resolution fails closed with non-zero exit.

- **`[REQ-001-03]` Automatic OS & CPU Architecture Detection:** Detect OS (`darwin`, `windows`, `linux`) and CPU architecture (`arm64`, `amd64`) automatically so users need zero arch flags in normal usage; on Apple Silicon (`darwin/arm64`) when a requested vendor+version has no native `arm64` build (e.g., `temurin@8`), fail cleanly with an actionable hint suggesting native open-source `arm64` builds (`zulu@8`, `corretto@8`).
  - **Given** a `darwin/arm64` host requesting `temurin@21` vs. `temurin@8`,
  - **When** metadata is resolved without any `--arch` flag,
  - **Then** `temurin@21` selects `darwin/arm64` automatically, while `temurin@8` returns a clear non-zero error recommending `jvm install zulu@8` or `jvm install corretto@8` (never silently downloading an emulated binary).

- **`[REQ-001-04]` Multi-Vendor Live Metadata & Local TTL Cache (`ls-remote`):** Query official metadata endpoints for Temurin, Zulu, Corretto, and GraalVM, normalize into a unified `Release` model, and cache responses under `~/.jvm/cache/` with configurable TTL (default `3600s`).
  - **Given** mocked HTTPS endpoints for Temurin, Zulu, Corretto, and GraalVM,
  - **When** `jvm ls-remote` is invoked twice within `cache_ttl_seconds`,
  - **Then** the first call populates `~/.jvm/cache/` and returns sorted releases; the second call serves from cache with zero upstream HTTP requests (and `--refresh` bypasses cache).

- **`[REQ-001-05]` Corporate Mirrors, Air-Gapped Mode & Proxy/CA Support:** Support `nvm`-style per-vendor base-URL mirror env overrides (`JVM_TEMURIN_MIRROR`, `JVM_ZULU_MIRROR`, `JVM_CORRETTO_MIRROR`, `JVM_GRAALVM_MIRROR`), enterprise `jdk-mappings.json` release manifests (`manifest_url` or inline `releases`), strict air-gapped mode (`offline_mirror_only: true`), standard `HTTPS_PROXY`/`HTTP_PROXY`/`NO_PROXY`, OS native trust store + `JVM_CA_CERT`/`SSL_CERT_FILE`, and env-only auth (`JVM_MIRROR_TOKEN` / `.netrc`).
  - **Given** `JVM_TEMURIN_MIRROR=https://mirror.corp.test/adoptium` or `offline_mirror_only: true` with an enterprise manifest,
  - **When** `jvm ls-remote` and `jvm install 21` run,
  - **Then** requests route exclusively to the configured mirror/manifest using TLS 1.2+ and configured CA/proxy/bearer token, zero public internet hosts are contacted in air-gapped mode, and any config containing embedded URL credentials (`https://user:pass@host`) is rejected.

- **`[REQ-001-06]` Fail-Closed Supply-Chain Integrity & Safe Extraction (`install`):** Download archives over HTTPS TLS 1.2+ into an isolated temp directory (`~/.jvm/tmp/`), verify SHA-256 checksum strictly before extraction, reject Zip/Tar-Slip path escapes (`../`, leading `/`, symlink escaping target root), normalize macOS `Contents/Home`, install atomically into `~/.jvm/versions/<vendor>-<version>`, and guard concurrent installs with per-version lock files.
  - **Given** a valid signed/hashed mock `.tar.gz` (with macOS `Contents/Home` or standard root) or `.zip` archive,
  - **When** `jvm install <spec>` executes,
  - **Then** the SHA-256 digest is verified prior to unpack, temp files are removed on both success and error, the installed `java_home` contains `bin/java` (or `bin/java.exe`), and re-running `jvm install <spec>` is idempotent with zero re-download.

- **`[REQ-001-07]` Hybrid User-Scope Switching (`default`, `use`, `current`):** `jvm default <spec>` atomically updates user-scope `~/.jvm/current` (POSIX symlink on macOS/Linux; native Win32 NTFS directory junction on Windows — zero Admin rights, zero `setx /M`); `jvm use [spec]` emits shell-safe `JAVA_HOME` and deduplicated `PATH` updates evaluated by the `jvm init` wrapper for immediate per-terminal switching, failing fast with hint (`Run: jvm install <spec>`) when uninstalled unless `--install` is passed.
  - **Given** two installed JDKs (`temurin@17`, `temurin@21`),
  - **When** the user runs `jvm default 21` and `jvm use 17`,
  - **Then** `~/.jvm/current` points to `temurin@21`'s `java_home`, the current terminal session exports `JAVA_HOME` for `temurin@17` with prior `~/.jvm/*/bin` entries deduplicated from `PATH`, `jvm current` reports `temurin@17 (session)`, and running `jvm use 11` (not installed) exits non-zero printing `Run: jvm install 11`.

- **`[REQ-001-08]` Managed + OS System JDK Listing, Import & Safe Uninstall (`ls`, `import`, `uninstall`):** `jvm ls`/`list` displays managed JDKs (`~/.jvm/versions/`), imported external paths (`~/.jvm/imports.json`), and auto-discovered OS JDKs (`/Library/Java/JavaVirtualMachines` on macOS, `C:\Program Files\{Java,Eclipse Adoptium,AdoptOpenJDK,Zulu,Amazon Corretto,Microsoft,BellSoft,OpenLogic}` on Windows); `jvm import <path>` validates `bin/java` and records metadata without copying files; `jvm uninstall <spec>` deletes only managed JDKs inside `~/.jvm/versions/` and refuses to delete OS/imported JDKs.
  - **Given** one managed JDK and one external OS JDK directory,
  - **When** `jvm ls`, `jvm import`, and `jvm uninstall` are executed,
  - **Then** `jvm ls` distinguishes `[managed]`, `[imported]`, and `[system]` entries and marks active/default; `jvm uninstall` removes the managed directory (clearing `current` safely if it pointed there) and rejects uninstalling `[system]`/`[imported]` targets without touching disk.

- **`[REQ-001-09]` Shell Integration, Auto-Init Bootstrap & Diagnostics (`init`, `doctor`, `install.*`):** `jvm init <zsh|powershell|cmd> [--auto]` prints clean shell hooks (plus `jvm init --apply` for idempotent profile wiring and Windows User `HKCU\Environment` `REG_EXPAND_SZ` update); `install.sh` (macOS/Linux), `install.ps1` and `install.bat` (Windows) download the release binary, verify SHA-256 against `SHA256SUMS`, and automatically invoke `jvm init --apply`; `jvm doctor` verifies `JAVA_HOME`, `PATH` ordering/duplication, `~/.jvm/current` target validity, config schema, and proxy/TLS reachability.
  - **Given** a clean `$HOME` / `%USERPROFILE%` sandbox,
  - **When** `jvm init zsh --apply` (or `powershell`/`cmd`) runs twice,
  - **Then** shell profile entries are added idempotently (no duplicate blocks), `jvm.cmd` is written on Windows without `setlocal` leakage, and `jvm doctor` exits `0` reporting all checks healthy.

- **`[REQ-001-10]` Benign Negative Security Controls (`[REQ-SEC-01]..[REQ-SEC-07]`):** Enforce negative tests for every trust boundary from the STRIDE threat model:
  - `[REQ-SEC-01]` Reject HTTP URLs and HTTPS -> HTTP downgrade redirects; reject SHA-256 mismatch before extraction.
  - `[REQ-SEC-02]` Reject malicious `.jvmrc` and CLI args containing `;`, `|`, `&`, `` ` ``, `$()`, `\n`, `\r`, or `..`.
  - `[REQ-SEC-03]` Reject synthetic `.tar.gz` and `.zip` archives with `../escape`, `/abs/path`, or escaping symlink entries without writing outside temp dir.
  - `[REQ-SEC-04]` HTTP 404/500 or missing JDK returns non-zero exit code and never prints `"Now using..."` or mutates `current`.
  - `[REQ-SEC-05]` Reject URLs with embedded credentials (`user:pass@host`) in config/manifest and redact auth tokens from all logs/errors.
  - `[REQ-SEC-06]` Repeated `jvm use` switches produce idempotent `PATH` length (zero duplicate JDK bin entries) and zero network calls when cached.
  - `[REQ-SEC-07]` Full Windows junction & `HKCU` env setup passes under an unprivileged non-Admin account without invoking `setx /M`.

- **`[REQ-001-11]` Legacy Cleanup, Repo Hygiene, CI & GoReleaser Distribution:** Delete destructive legacy scripts (`jvm.sh`, `jvm.bat`, `switch_jdk.bat`), add `.gitignore`, `.gitattributes`, `README.md`, `LICENSE`, `SECURITY.md`, GitHub Actions CI (`macos`, `windows`, `ubuntu`), and `.goreleaser.yaml` producing cross-compiled binaries (`darwin`/`windows`/`linux` x `amd64`/`arm64`), `SHA256SUMS`, Homebrew tap formula, and Scoop manifest.
  - **Given** the repository root,
  - **When** CI workflows and `goreleaser check` / `go test -race ./...` run,
  - **Then** legacy destructive scripts are absent, `.gitattributes` enforces LF on `*.sh` and CRLF on `*.bat`, `go test ./...` passes on macOS/Windows/Linux, and release configuration validates cleanly.

---

### 3. Security, Privacy & AI-Boundary Check

- [x] **No Tier 3 Violations:** Zero production secrets, real customer PII/PANs, production deployments, or test-weakening in scope.
- **Tier 2 Human Review Areas Touched:** Input Validation (`.jvmrc`, CLI specifiers, config parser), Supply-Chain & Crypto Verification (TLS 1.2+, SHA-256, Zip/Tar-Slip), OS/Environment Integration (Windows `HKCU` registry + NTFS junction, shell hooks), CI/CD & Release Pipeline (GitHub Actions, GoReleaser, bootstrap installers).
- **Mandatory Controls Enforced:** Zero `--skip-verify` / `--allow-http` flags; credentials read solely from env vars (`JVM_MIRROR_TOKEN`) or `.netrc` and redacted from logs; zero `setx /M` calls.

---

### 4. Traceability & Test Plan

| Requirement ID | Test Level | Target Test File & Test Function(s) |
| :--- | :--- | :--- |
| `[REQ-001-01]` | Unit | `internal/spec/spec_test.go :: TestReq001_01_ParseSpecAndAliases`, `internal/config/config_test.go :: TestReq001_01_LayeredConfigMerge` |
| `[REQ-001-02]` | Unit / Security | `internal/spec/jvmrc_test.go :: TestReq001_02_WalkParentDirsAndFallback`, `TestReq001_02_RejectMaliciousJvmrc` |
| `[REQ-001-03]` | Unit | `internal/platform/platform_test.go :: TestReq001_03_DetectOSArch`, `internal/vendor/vendor_test.go :: TestReq001_03_AppleSiliconMissingArm64Hint` |
| `[REQ-001-04]` | Integration (Mock HTTP) | `internal/vendor/vendor_test.go :: TestReq001_04_MultiVendorFetchAndCache` |
| `[REQ-001-05]` | Integration (Mock HTTPS) | `internal/vendor/mirror_test.go :: TestReq001_05_PerVendorMirrorEnvOverride`, `TestReq001_05_AirGappedManifestMode`, `internal/download/client_test.go :: TestReq001_05_CustomCAAndAuthHeader` |
| `[REQ-001-06]` | Integration / Security | `internal/download/download_test.go :: TestReq001_06_SHA256AndTLS`, `internal/extract/extract_test.go :: TestReq001_06_TarZipNormalizeMacOSHome`, `internal/store/store_test.go :: TestReq001_06_AtomicInstallAndLocking` |
| `[REQ-001-07]` | Integration (macOS & Windows) | `internal/store/link_test.go :: TestReq001_07_CurrentSymlinkAndJunction`, `internal/shell/shell_test.go :: TestReq001_07_ExportAndPathDeduplication`, `internal/cli/use_test.go :: TestReq001_07_FailFastAndOptInInstall` |
| `[REQ-001-08]` | Integration | `internal/discover/discover_test.go :: TestReq001_08_SystemDiscoveryAndImport`, `internal/cli/uninstall_test.go :: TestReq001_08_RefuseSystemUninstall` |
| `[REQ-001-09]` | Integration / E2E | `internal/shell/init_test.go :: TestReq001_09_IdempotentProfileInit`, `internal/cli/doctor_test.go :: TestReq001_09_DoctorDiagnostics` |
| `[REQ-001-10]` | Security (Benign Negative) | `internal/security/defense_test.go :: TestReqSec01_HTTPDowngradeAndBadSHA256`, `TestReqSec02_InjectionInputs`, `TestReqSec03_ZipAndTarSlip`, `TestReqSec05_RejectEmbeddedCreds` |
| `[REQ-001-11]` | Contract / CI | `.github/workflows/ci.yml`, `.goreleaser.yaml`, `internal/cli/cli_test.go :: TestReq001_11_EndToEndSmoke` |

---

## Part B: Extended Architecture & Operational Specification

### 5. Context & Architecture Background

- **Linked ADRs:**
  - [ADR-0001: Hybrid Symlink/Junction & Thin Shell Wrapper Architecture](../decisions/0001-shell-and-switching-architecture.md)
  - [ADR-0002: Multi-Vendor Resolution, Corporate Mirrors & Fail-Closed Integrity](../decisions/0002-multi-vendor-mirrors-and-integrity.md)
- **Package Layout (`module github.com/h-t-a/jvm`):**
  - `cmd/jvm/main.go`: Minimal entry point wiring CLI flags, version metadata (`ldflags`), exit codes.
  - `internal/cli/`: Subcommand handlers (`ls`, `ls-remote`, `install`, `use`, `default`, `current`, `uninstall`, `import`, `init`, `doctor`, `config`, `version`).
  - `internal/config/`: Layered config loader (`//go:embed` default `config/jdk-mappings.json`, `~/.jvm/config.json`, `$JVM_CONFIG`) and strict schema/credential validation.
  - `internal/spec/`: `[vendor@]version` parser, alias expander, upward `.jvmrc`/`.java-version` resolver.
  - `internal/platform/`: OS/arch detection, macOS `Contents/Home` locator, canonical paths (`~/.jvm`).
  - `internal/vendor/`: Provider interface + implementations (`temurin`, `zulu`, `corretto`, `graalvm`, `manifest`) + TTL disk cache.
  - `internal/download/`: TLS 1.2+ HTTP client (OS cert pool + `JVM_CA_CERT`), proxy & env-auth support, streaming SHA-256 verification, redirect scheme guard.
  - `internal/extract/`: Safe `.tar.gz` and `.zip` extractors with path-containment and symlink-escape checks.
  - `internal/store/`: Managed JDK store (`~/.jvm/versions`), lock files, imports registry, cross-platform atomic `current` link (`link_unix.go` symlink, `link_windows.go` Win32 NTFS junction).
  - `internal/discover/`: OS JDK scanner (`discover_darwin.go`, `discover_windows.go`, `discover_linux.go`).
  - `internal/shell/`: Hook generators (`zsh`, `powershell`, `cmd`), idempotent profile applier (`~/.zshrc`, `$PROFILE`, `jvm.cmd`, Windows `HKCU\Environment` `REG_EXPAND_SZ` updater), and `PATH` deduplicator.
- **Dependency Policy:** Pure Go standard library + `golang.org/x/sys` (official Go team package for Windows `HKCU` registry / `WM_SETTINGCHANGE` / junction syscalls and Unix `flock`). Zero heavy CLI frameworks required (`flag` + clean subcommand dispatch keeps binary size small and supply-chain surface minimal).

---

### 6. Edge Cases, Concurrency & Failure Modes

- **Concurrent Installs:** Acquire a per-version exclusive lock file (`~/.jvm/locks/<vendor>-<version>.lock`) before downloading; second concurrent process waits or exits clearly without corrupting `~/.jvm/versions/<id>`.
- **Interrupted Downloads / Partial Extractions:** All downloads stream to `~/.jvm/tmp/<random>/archive` and unpack to `~/.jvm/tmp/<random>/unpacked`. Only after SHA-256 verification and `bin/java` validation does `os.Rename` atomically move the directory into `~/.jvm/versions/<id>`. `defer os.RemoveAll(tmpDir)` guarantees zero leftover files.
- **macOS `.jdk` Bundle Layout:** Adoptium, Zulu, Corretto, and GraalVM macOS archives may contain `<top>/Contents/Home/bin/java` or `<top>/bin/java`. `store` detects `Contents/Home` and points `~/.jvm/current` (and `JAVA_HOME`) directly at the directory containing `bin/java`.
- **Windows Path & Junction Semantics:** Windows NTFS junctions require absolute paths without trailing backslashes and work without Admin privileges. Replacing an existing junction removes only the reparse point (`os.Remove`, never `os.RemoveAll` on a symlink/junction!) before creating the new junction.
- **Network / Proxy / Offline Failures:** All HTTP requests enforce connect/header timeouts (`30s`) and non-200 failure handling. If upstream is unreachable and an expired cache exists, `ls-remote` surfaces a clear network error (or explicit `--offline` cached read).
- **Deleting Active Version:** If `jvm uninstall` deletes the version currently targeted by `~/.jvm/current`, `current` is cleanly removed and a warning instructs the user to run `jvm default <other>`.

---

### 7. Performance SLA & Complexity Constraints

| Operation | Target Latency (p95) | Complexity & I/O Ceiling |
| :--- | :---: | :--- |
| `jvm use <installed>` / `jvm current` | `< 30 ms` | $O(1)$ local `stat` + stdout emit; **0 network calls** |
| `jvm default <installed>` | `< 50 ms` | $O(1)$ symlink/junction swap; **0 network calls** |
| `jvm ls` | `< 100 ms` | $O(V + D)$ shallow directory scan (no recursive tree walks) |
| `jvm ls-remote` (cached) | `< 50 ms` | $O(R)$ local JSON read; **0 network calls** |
| `jvm install <spec>` (streaming) | Bounded by network | Streaming download + single-pass SHA-256 (`O(1)` RAM buffer, `32 KB` chunks) |

---

### 8. Design Notes & Alternatives Considered

- **Chosen Direct Approach:** Single-binary Go CLI (`CGO_ENABLED=0`) with Hybrid `~/.jvm/current` (symlink/junction) + thin `jvm init` shell hooks (`zsh`, PowerShell, `jvm.cmd`).
- **Alternatives Rejected:**
  1. *Hardening Bash + Batch scripts:* Batch lacks native JSON parsing, safe quoting, and reliable SHA-256/zip handling; maintaining twin Unix/Windows script implementations doubles defect risk.
  2. *Rust CLI:* Strong memory safety, but heavier cross-compilation matrix (MSVC/Windows linking) and third-party crates for HTTP/TLS/tar/zip vs. Go's built-in stdlib and single-command cross-build.
  3. *Shim executables (`~/.jvm/shims/java`):* Requires shimming every JDK tool (`java`, `javac`, `keytool`, `jps`, etc.) and still needs a shell hook to expose `JAVA_HOME` to Maven/Gradle/IDEs.

---

### 9. Rollout, Migration & Rollback Plan

- **Migration from Legacy Prototype:**
  1. Legacy `jvm.sh`, `jvm.bat`, and `switch_jdk.bat` are removed in the same PR so no developer can execute `setx /M`.
  2. Existing `install.sh` and `install.bat` are replaced with SHA-256-verified bootstrap installers (+ new `install.ps1`).
  3. Any JDK directories previously unpacked under `~/.jvm/` remain untouched; users can discover or register them via `jvm import`.
- **Release Rollout:** Tag `v0.1.0` triggers `.github/workflows/release.yml` (GoReleaser) -> builds macOS (`arm64`/`amd64`), Windows (`amd64`/`arm64`), Linux (`amd64`/`arm64`), emits `SHA256SUMS`, updates Homebrew formula & Scoop manifest.
- **Rollback Procedure:** If a `jvm` release has a defect, users downgrade via `JVM_VERSION=v0.1.x` in the bootstrap installer or remove the `# >>> jvm init >>> ... # <<< jvm init <<<` marker block from `~/.zshrc` / PowerShell `$PROFILE` and remove `~/.jvm/current/bin` from User `PATH`.

---

### 10. Open Questions & Human Sign-Off

- **Resolved Questions:** All 10 architectural branches were resolved during `/grill-me` (Go language, macOS `zsh` + Windows PowerShell/CMD mandatory targets, hybrid switching with auto-wired `jvm init`, multi-vendor + corporate mirrors/proxies, fail-closed security, GoReleaser + Homebrew/Scoop).
- **Local Dev Prerequisite:** Go is not yet installed on this macOS workstation; after plan approval, we will install Go (e.g., via Homebrew or official Go installer) or verify your preferred Go installation method before running `go test`.
- **Human Approval:**
  - [x] Approved by `Htay Than Aung` (`git:user.name`) on `2026-11-27`
