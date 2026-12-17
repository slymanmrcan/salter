# Security Policy

## Security Guarantees

Salter manages local macOS background services and applications, so safety invariants are enforced in code:

- **Single mutation gate:** Every start/stop/disable/enable action passes through `internal/action.Executor`. Providers only generate pure plans and never execute commands directly.
- **No `sudo`, no force-kill:** Salter never invokes `sudo` and never force-kills processes or apps (apps are quit gracefully via Apple Events; OrbStack never uses `-f`).
- **Protected & self-protected targets:** `com.apple.*`, `/System/*`, `/Library/LaunchAgents`, app-loaded agents, and the host terminal/parent process chain are locked and read-only.
- **Command injection protection:** Service names, launchd labels, and bundle IDs are validated against a strict allowlist before constructing commands.
- **Symlink & plist validation:** `launchctl bootstrap` only accepts regular `.plist` files directly inside `~/Library/LaunchAgents` whose `Label` matches the target item.

## Reporting a Vulnerability

If you discover a security vulnerability (for example, a protection bypass, command injection vector, or unsafe state/plist handling):

1. **Do not** open a public GitHub issue with exploit details.
2. Use GitHub's **Private Vulnerability Reporting** ("Security" tab → "Report a vulnerability") on this repository.
3. Include reproduction steps, affected command/flag, and macOS/Go versions.

We aim to acknowledge reports within 72 hours and release a fix as quickly as possible.
