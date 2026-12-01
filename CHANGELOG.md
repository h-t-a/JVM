# Changelog

All notable changes to **JVM** are documented in this file.
Format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [0.1.0] - 2026-12-01

### Added
- Single-binary `CGO_ENABLED=0` Go CLI (`jvm`) supporting macOS (`arm64`/`amd64`), Windows (`amd64`/`arm64`), and Linux (`amd64`/`arm64`).
- Hybrid user-scope switching (`~/.jvm/current` POSIX symlink on Unix, native Win32 NTFS directory junction on Windows with zero Admin privileges) plus thin `jvm init` hooks (`zsh`, `bash`, `powershell`, `cmd` `jvm.cmd`) with optional `--auto` `.jvmrc` directory switching.
- Multi-vendor open-source JDK resolution (**Eclipse Adoptium Temurin**, **Azul Zulu**, **Amazon Corretto**, **GraalVM**) with local TTL metadata cache.
- Enterprise mirror & proxy support: `JVM_<VENDOR>_MIRROR` base-URL overrides, `config/jdk-mappings.json` custom manifests, strict `offline_mirror_only` air-gapped mode, `HTTPS_PROXY`, OS/custom CA certificates (`JVM_CA_CERT`), `JVM_MIRROR_TOKEN`, and host-matched `.netrc` / `_netrc` credentials.
- Non-destructive OS JDK discovery (`/Library/Java/JavaVirtualMachines` on macOS, `C:\Program Files\*` on Windows, `/usr/lib/jvm` on Linux), `jvm import`, and managed-only `jvm uninstall`.
- Bounded HTTP connection pooling and capped exponential backoff with full jitter on transient `429`/`502`/`503`/`504` responses.
- SHA-256-verified bootstrap installers (`install.sh`, `install.ps1`, `install.bat`), GitHub Actions CI matrix, GoReleaser `SHA256SUMS`, Homebrew Cask (`h-t-a/homebrew-tap`), and Scoop manifest (`h-t-a/scoop-bucket`).
- Hot-path Go benchmarks verifying `< 30 ms` local switching and `< 100 ms` `jvm ls` SLAs.

### Security
- Mandatory HTTPS TLS >= 1.2 with redirect downgrade and cross-origin credential-leak protection.
- Mandatory streaming SHA-256 verification before archive extraction (zero `--skip-verify` or `--allow-http` bypass flags).
- Zip-Slip / Tar-Slip directory traversal, absolute path, and escaping symlink rejection.
- Strict allowlist parsing of CLI specifiers, `.jvmrc`, and `.java-version` (never sourced or executed).
- Removed legacy `jvm.sh`, `jvm.bat`, and `switch_jdk.bat` scripts containing destructive `setx /M` calls.
