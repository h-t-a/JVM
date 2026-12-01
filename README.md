# JVM — Cross-Platform Java Version Manager

A single-binary, fail-closed **Java Version Manager** built in Go for **macOS (`zsh`, Apple Silicon & Intel)**, **Windows (`PowerShell` & `CMD`, zero Admin required)**, and **Linux**.

## Highlights

- **Zero-Admin Hybrid Switching:** Uses a user-scope symlink (`~/.jvm/current`) on macOS/Linux and a native Win32 NTFS directory junction (`%USERPROFILE%\.jvm\current`) on Windows for `jvm default` (never calls `setx /M` and never truncates Windows `PATH`), plus a thin `jvm init` shell hook for instant per-terminal `jvm use`.
- **Multi-Vendor Open-Source JDKs:** Supports **Eclipse Adoptium Temurin** (default), **Azul Zulu**, **Amazon Corretto**, and **GraalVM** with local TTL metadata caching.
- **Enterprise & Corporate Ready:** Supports `nvm`-style per-vendor mirror env overrides (`JVM_TEMURIN_MIRROR`, `JVM_ZULU_MIRROR`, `JVM_CORRETTO_MIRROR`, `JVM_GRAALVM_MIRROR`), custom `config/jdk-mappings.json` manifests, strict air-gapped mode (`offline_mirror_only`), `HTTPS_PROXY`, OS/custom CA certificates (`JVM_CA_CERT`), and env-only auth tokens (`JVM_MIRROR_TOKEN`).
- **Fail-Closed Supply-Chain Security:** Mandatory HTTPS TLS 1.2+, mandatory SHA-256 verification before extraction, Zip/Tar-Slip path escape rejection, strict `.jvmrc` allowlist parsing (never sourced), and zero `--skip-verify` bypass flags.
- **Pre-Installed OS JDK Awareness:** `jvm ls` discovers existing macOS (`/Library/Java/JavaVirtualMachines`) and Windows (`C:\Program Files\*`) JDKs alongside `~/.jvm/versions/`, `jvm import` registers external JDKs without copying files, and `jvm uninstall` never deletes external system JDKs.

---

## Quickstart Installation

### macOS (`zsh`) & Linux
```sh
curl --proto '=https' --tlsv1.2 -fsSL https://raw.githubusercontent.com/h-t-a/JVM/master/install.sh | sh
```
Or via Homebrew:
```sh
brew install --cask h-t-a/tap/jvm
jvm init zsh --apply
```

### Windows (PowerShell / CMD — No Administrator Required)
```powershell
irm https://raw.githubusercontent.com/h-t-a/JVM/master/install.ps1 | iex
```
Or via Scoop:
```powershell
scoop bucket add h-t-a https://github.com/h-t-a/scoop-bucket
scoop install jvm
```

Both bootstrap installers verify the release binary's SHA-256 checksum against `SHA256SUMS` and automatically run `jvm init --apply` so `jvm ls` and `jvm install` work immediately in your next terminal.

---

## CLI Reference

| Command | Description |
| :--- | :--- |
| `jvm ls` / `jvm list` | List managed (`~/.jvm/versions`), imported, and detected OS JDKs |
| `jvm ls-remote [--vendor V] [--refresh]` | Browse available downloadable JDKs for your OS & CPU architecture |
| `jvm install <spec>` (alias `i`) | Download, verify SHA-256, extract safely, and install a JDK (`21`, `17.0.13`, `zulu@8`, `corretto@17`, `graalvm@21`, `lts`) |
| `jvm use [spec] [--install]` | Switch JDK in the current terminal (reads `.jvmrc` or `.java-version` if omitted) |
| `jvm default <spec>` | Update user-scope global default (`~/.jvm/current`) for IDEs and new shells |
| `jvm current` | Show active JDK, vendor, `JAVA_HOME`, and resolution source |
| `jvm uninstall <spec>` (alias `rm`) | Safely remove a managed JDK (refuses to delete system/imported JDKs) |
| `jvm import <path> [--alias name]` | Register an existing OS JDK path without copying files |
| `jvm init [zsh\|bash\|powershell\|cmd] [--auto] [--apply]` | Print or idempotently apply shell hooks (pass `--auto` for automatic `.jvmrc` switching on `cd`) |
| `jvm doctor` | Verify `JAVA_HOME`, `PATH`, `~/.jvm/current`, config schema, and proxy/CA setup |
| `jvm config` | Print merged effective configuration |
| `jvm version` | Print `jvm` version, commit, and detected OS/arch |

---

## Project-Pinned Versions (`.jvmrc`)

Add a `.jvmrc` file to any repository root (comments starting with `#` are ignored; `.java-version` is supported as fallback):

```text
# Pinned LTS JDK for this service
temurin@21
```

Run `jvm use` inside any subdirectory, or enable automatic switching on `cd` with `jvm init zsh --auto --apply`.

---

## Enterprise Mirrors, Proxies & Air-Gapped Mode

Configuration merges in order: embedded `config/jdk-mappings.json` -> `~/.jvm/config.json` -> `$JVM_CONFIG` -> environment variables.

- **Per-vendor proxy mirrors (`nvm`-style):**
  - `JVM_TEMURIN_MIRROR=https://artifactory.corp.internal/adoptium`
  - `JVM_ZULU_MIRROR=https://artifactory.corp.internal/zulu`
  - `JVM_CORRETTO_MIRROR=https://artifactory.corp.internal/corretto`
  - `JVM_GRAALVM_MIRROR=https://artifactory.corp.internal/graalvm`
- **Air-gapped / pinned corporate manifest (`~/.jvm/config.json`):**
  ```json
  {
    "schema_version": 1,
    "default_vendor": "temurin",
    "offline_mirror_only": true,
    "aliases": { "banking-lts": "temurin@21" },
    "manifest_url": "https://nexus.corp.internal/jdk/manifest.json"
  }
  ```
- **Proxies, Corporate CA & Auth:** Honors `HTTPS_PROXY`, `HTTP_PROXY`, `NO_PROXY`, OS native trust stores (macOS Keychain & Windows Cert Store), optional `JVM_CA_CERT` / `SSL_CERT_FILE`, and env-only bearer auth `JVM_MIRROR_TOKEN` (credentials in config URLs are strictly rejected).

---

## Architecture & Documentation

- [SPEC-001: JVM v0.1.0 Full Specification](docs/specs/001-jvm-core.md)
- [ADR-0001: Hybrid Symlink/Junction & Thin Shell Wrapper Architecture](docs/decisions/0001-shell-and-switching-architecture.md)
- [ADR-0002: Multi-Vendor Resolution, Corporate Mirrors & Fail-Closed Integrity](docs/decisions/0002-multi-vendor-mirrors-and-integrity.md)
- [SECURITY.md](SECURITY.md) | [CONTRIBUTING.md](CONTRIBUTING.md)
