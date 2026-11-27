# Security Policy

## Security Architecture Guarantees

`jvm` enforces fail-closed supply-chain and workstation protections:

1. **Transport Security:** All metadata and JDK downloads require HTTPS with TLS >= 1.2. Redirect downgrades to plaintext HTTP are rejected.
2. **Mandatory Integrity Verification:** Every downloaded binary (both `jvm` via bootstrap installers and JDK archives via `jvm install`) is verified against its expected SHA-256 digest before extraction. There are no `--skip-verify` or `--allow-http` flags.
3. **Archive Containment:** `.tar.gz` and `.zip` extractors reject directory traversal (`..`), absolute paths, Windows drive prefixes, and symlinks/hardlinks escaping the staging directory.
4. **Input Validation:** CLI specifiers, `.jvmrc`, and `.java-version` files are strictly allowlist-parsed and are never executed or sourced.
5. **Credential Hygiene:** Embedded URL credentials (`https://user:pass@host`) in configuration files are rejected; mirror tokens are accepted only via `JVM_MIRROR_TOKEN` and redacted from logs and errors.
6. **Least Privilege:** All operations execute in user space (`~/.jvm` / `HKCU\Environment`); `jvm` never requires Administrator/sudo rights and never invokes `setx /M`.

## Reporting a Vulnerability

Please report suspected security issues privately via GitHub Security Advisories on `https://github.com/h-t-a/JVM/security/advisories/new` with:

- Affected `jvm` version (`jvm version`) and OS/architecture
- Reproduction steps or minimal proof of concept
- Impact assessment (supply-chain tampering, path escape, privilege escalation, or token leakage)
