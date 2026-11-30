# ADR-0002: Multi-Vendor Resolution, Corporate Mirrors & Fail-Closed Supply-Chain Integrity

- **Status:** Accepted (2026-11-27)
- **Date:** 2026-11-27
- **Author:** Htay Than Aung
- **Related Spec:** [SPEC-001](../specs/001-jvm-core.md) (`[REQ-001-01]`, `[REQ-001-03]`, `[REQ-001-04]`, `[REQ-001-05]`, `[REQ-001-06]`, `[REQ-001-10]`)

---

## Context

Unlike Node.js (`nvm`), which pulls from a single distribution (`nodejs.org/dist/`), enterprise Java teams routinely require multiple OpenJDK vendors (**Eclipse Adoptium Temurin**, **Azul Zulu**, **Amazon Corretto**, **GraalVM**) and operate behind corporate HTTP proxies, internal Certificate Authorities (CAs), and Nexus/Artifactory mirrors or air-gapped networks.

Simultaneously, installing JDK binaries executes untrusted archive downloads on developer workstations in a digital banking context, requiring strict fail-closed supply-chain controls per Trellis `docs/standards/security-baseline.md`.

## Decision

1. **Multi-Vendor Provider Architecture (`internal/vendor/`):**
   - Default open-source vendor: **Eclipse Adoptium Temurin (`temurin`)** (overridable via config).
   - Built-in live providers for `temurin`, `zulu`, `corretto`, and `graalvm` normalized to a common `Release{Vendor, Version, Major, OS, Arch, URL, SHA256, Format}` struct.
   - Local disk cache under `~/.jvm/cache/<vendor>-<os>-<arch>.json` with configurable TTL (default `3600s`).
2. **Hybrid Corporate Mirror & Air-Gapped Resolution (`config/jdk-mappings.json`):**
   - Config layers merge in deterministic order: **embedded default** -> **`~/.jvm/config.json`** -> **`$JVM_CONFIG`** -> **environment variables**.
   - **`nvm`-style per-vendor base-URL overrides:** `JVM_TEMURIN_MIRROR`, `JVM_ZULU_MIRROR`, `JVM_CORRETTO_MIRROR`, `JVM_GRAALVM_MIRROR` rewrite provider base URLs to corporate Artifactory/Nexus remote repositories.
   - **Enterprise manifest & air-gapped mode:** `manifest_url` or inline `releases` in `jdk-mappings.json` allows organizations to curate pinned approved JDK builds (`url` + mandatory `sha256`). Setting `"offline_mirror_only": true` disables all public upstream vendor API calls.
   - **Proxy, CA & Auth Hygiene:** Standard `HTTPS_PROXY`/`HTTP_PROXY`/`NO_PROXY` honored automatically; Go `crypto/x509` uses OS native trust stores (macOS Keychain, Windows Cert Store) plus optional `JVM_CA_CERT`/`SSL_CERT_FILE`; mirror auth tokens are read exclusively from `JVM_MIRROR_TOKEN` or `.netrc` and **never** stored in JSON or URLs.
3. **Fail-Closed Supply-Chain Verification (Zero Bypass Flags):**
   - Enforce **HTTPS with TLS >= 1.2** on all metadata and binary transfers, including across HTTP redirects (rejecting any redirect downgrade to `http://`).
   - Require **SHA-256 verification** on every downloaded archive before extraction (and on every `releases` entry in corporate manifests). No `--skip-verify` or `--allow-http` flag exists.
   - Reject **Zip-Slip / Tar-Slip** archive entries (`..`, absolute paths, symlinks resolving outside the staging root) before writing extracted files.
   - Stage downloads and extractions inside `~/.jvm/tmp/<ephemeral>/` and atomically rename into `~/.jvm/versions/<id>` only after verification succeeds.
4. **Automatic Machine OS/Arch Detection (Apple Silicon Native Guidance):**
   - Automatically detect OS and CPU arch (`runtime.GOOS`/`runtime.GOARCH`) so users never need arch flags day-to-day.
   - When a vendor has no native `arm64` macOS build (e.g., `temurin@8`), fail clearly and recommend native open-source `arm64` alternatives (`zulu@8`, `corretto@8`).

## Consequences

- **Positive:**
  - Works seamlessly both for individual open-source developers (live vendor APIs) and locked-down banking/enterprise teams (proxies, custom CAs, Artifactory/Nexus mirrors, air-gapped manifests).
  - Eliminates supply-chain tampering, MITM downgrade, and archive path-traversal attack surfaces by construction.
- **Trade-Offs:**
  - Organizations using internal mirrors without checksums must publish SHA-256 hashes in their mirror or `jdk-mappings.json` manifest (intentional fail-closed security guarantee).
  - Live vendor API schemas may evolve over time; isolated per-vendor adapter packages + contract tests keep maintenance localized.
