# ADR-0001: Hybrid Symlink/Junction & Thin Shell Wrapper Switching Architecture

- **Status:** Accepted (2026-11-27)
- **Date:** 2026-11-27
- **Author:** Htay Than Aung
- **Related Spec:** [SPEC-001](../specs/001-jvm-core.md) (`[REQ-001-07]`, `[REQ-001-09]`)

---

## Context

A Java Version Manager must update both `JAVA_HOME` (read by Maven, Gradle, IntelliJ IDEA, VS Code, and JVM tooling) and `PATH` (`java`, `javac`, `keytool`, etc.) reliably across:
- **macOS (`zsh`, `arm64` & `amd64`)**
- **Windows (`PowerShell` & `CMD`, `amd64` & `arm64`)**
- **Linux (`bash`/`zsh`, `amd64` & `arm64`)**

The original prototype had two fatal architectural defects:
1. On Unix, `jvm.sh` executed as a subprocess so `export JAVA_HOME`/`PATH` died on exit.
2. On Windows, `jvm.bat` and `switch_jdk.bat` ran `setx PATH "%JDK_PATH%\bin;%PATH%" /M`, which requires Administrator elevation, duplicates User + System `PATH`, strips `REG_EXPAND_SZ`, and silently truncates Machine `PATH` at 1,024 characters.

## Decision

Adopt a **Hybrid User-Scope Switching Architecture** backed by a single-binary Go CLI (`jvm`):

1. **Global User Default (`jvm default <spec>`) via `~/.jvm/current`:**
   - **macOS / Linux:** Atomic POSIX symlink `~/.jvm/current -> ~/.jvm/versions/<id>[/Contents/Home]`.
   - **Windows:** Native Win32 NTFS Directory Junction `%USERPROFILE%\.jvm\current -> %USERPROFILE%\.jvm\versions\<id>`. NTFS junctions require **zero Administrator privileges** and **zero Windows Developer Mode**.
   - **One-Time User Environment Registration (No `setx /M`):**
     - On macOS (`~/.zshrc`): export `JAVA_HOME="$HOME/.jvm/current"` and prepend `"$HOME/.jvm/bin:$HOME/.jvm/current/bin"` once.
     - On Windows (`HKCU\Environment` via native Go `windows/registry` `REG_EXPAND_SZ` + `WM_SETTINGCHANGE`): set User `JAVA_HOME=%USERPROFILE%\.jvm\current` and prepend `%USERPROFILE%\.jvm\bin;%USERPROFILE%\.jvm\current\bin` once idempotently. No 1,024-char truncation; no Admin rights.
2. **Per-Terminal Session Switching (`jvm use [spec]`) via Thin `jvm init` Wrapper:**
   - `jvm` provides an internal structured env emitter (`jvm __env <shell> use [spec]`) that resolves the target JDK, deduplicates any existing `~/.jvm/*/bin` entries from `PATH`, and outputs shell-specific assignments.
   - **macOS `zsh`:** `jvm init zsh [--auto]` registers a thin `jvm()` function in `~/.zshrc` (plus optional `chpwd` hook when `--auto` is enabled).
   - **Windows PowerShell:** `jvm init powershell [--auto]` registers a thin `function jvm` in `$PROFILE` (plus optional prompt hook when `--auto` is enabled).
   - **Windows CMD:** `jvm init cmd` installs `%USERPROFILE%\.jvm\bin\jvm.cmd` (without `setlocal` around the final `set` statements) that calls `jvm.exe` and evaluates `set "JAVA_HOME=..."` and `set "PATH=..."` directly in the caller's CMD session.
3. **macOS `.jdk` Normalization:**
   - Managed JDK bundles retain their unpacked layout under `~/.jvm/versions/<id>/`, while `current` and `JAVA_HOME` always target the resolved directory containing `bin/java` (automatically resolving `Contents/Home` when present).

## Consequences

- **Positive:**
  - IDEs and newly opened terminals automatically see the global default via `~/.jvm/current` without re-reading `.zshrc` or mutating the Windows Registry on every switch.
  - Developers can run different JDKs side-by-side in separate terminals (`jvm use 8` in Terminal A, `jvm use 21` in Terminal B).
  - Zero Administrator elevation and zero risk of Windows Machine `PATH` corruption.
  - Sub-30ms local switching with zero network I/O and idempotent `PATH` length.
- **Trade-Offs:**
  - Requires one-time shell initialization (`jvm init --apply`), which is mitigated by having the verified bootstrap installers (`install.sh`, `install.ps1`, `install.bat`) run `jvm init --apply` automatically during installation.
