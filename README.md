# PySupervisor

Windows supervisor that keeps important scripts alive: Python apps launched
directly (`.py`) or through batch launchers (`.bat`), plus `.vbs` and `.exe`
targets. Successor of the old `script_supervisor.py` from
`C:\_Source\_Python\_Supervisor`.

Written in Go as a single static binary with zero runtime dependencies.
The supervisor itself is protected by two OS-level mechanisms, so it no
longer is a single point of failure:

1. **Windows service + SCM recovery**: if the supervisor process dies,
   the Service Control Manager restarts it (5s / 10s / 60s).
2. **Job Objects per child**: every task runs in its own Job Object with
   kill-on-close. Killing the supervisor (or stopping a task) reliably
   kills the whole `bat → python → ...` tree; no orphans survive a restart.

## MVP features

- Windows service with delayed auto-start, installed by the exe itself
- TOML config with hot-reload (file polled every `reload_interval_sec`)
- Keep-alive mode per task: auto-restart with configurable delay,
  optional exponential backoff, crash-loop detection with cooldown
- Per-task rotating logs (`<name>.log`), supervisor log (`supervisor.log`)
- Admin API on loopback (JSON) shared by the CLI; bearer-token optional
- CLI: `status`, `start`, `stop`, `restart`, `reload`, `check`
- Console mode (`console`) for development and testing

## Build

Requires Go (any recent toolchain):

```bat
cd C:\_Source\_Supervisor
go build -o bin\supervisor.exe .\cmd\supervisor
```

## Install as a service

```bat
:: elevated shell
cd C:\_Source\_Supervisor
copy supervisor.example.toml bin\supervisor.toml   :: then edit
bin\supervisor.exe check                            :: validate config + paths
bin\supervisor.exe install -config bin\supervisor.toml
```

`install` validates the config, registers the `PySupervisor` service
(delayed auto-start, SCM recovery actions) and starts it.

## CLI examples

```bat
bin\supervisor.exe status
bin\supervisor.exe restart tg-bot
bin\supervisor.exe stop oled-webui
bin\supervisor.exe reload
```

The CLI finds the supervisor via `api_addr` / `api_token` from the config
file (default: `supervisor.toml` next to the exe, `-config` overrides).

## Smoke test (no service needed)

```bat
bin\supervisor.exe console -config testdata\smoke.toml
:: second shell
bin\supervisor.exe status -config testdata\smoke.toml
```

`crasher` demonstrates backoff and crash-loop cooldown; `healthy` stays
running. Ctrl+C stops the console instance and both child trees.

## Web dashboard

The supervisor serves a single-file web dashboard at its admin API address
(config `api_addr`, default `http://127.0.0.1:8493`) — open it in a browser;
works in both service and console mode.

**Features:**

- **Live task table** polling every 2 s with colored state badges (running,
  stopped, backoff, cooldown, disabled). For tasks in backoff or cooldown the
  table shows a live countdown to the next restart. Columns include PID,
  uptime, restarts, consecutive crashes, last exit code and last error.
- **Start / Stop / Restart** buttons with confirmation dialogs; per-task
  **Enabled** toggle (checkbox) that writes `enabled = false` to the config
  and stops the runner when the task is running.
- **Add / Edit / Remove** tasks via a modal form. The server validates every
  edit (temp file + full `config.Load`) before atomically replacing
  `supervisor.toml`, then applies it via hot reload. **Edit** replaces the
  entire `[[task]]` block for that task (comments inside the block are not
  preserved). **Add** appends a new `[[task]]` block at the end of the file.
- **Log viewer** per task and for `supervisor.log`. Supports configurable tail
  size, rotated segments (.1 / .2 / .3) and a 2 s follow mode.
- **Header bar** shows version badge, boot mode (service / console), config
  path, and a manual "Reload config" button.

**Config editing semantics:** the Enabled toggle performs a targeted line edit
in `supervisor.toml`, preserving the rest of the file including comments; Add/
Edit replaces that task's generated `[[task]]` block (comments inside that one
block are not preserved). The `[supervisor]` section is read-only in the UI
because it only applies after a service restart.

**Authentication:** when `api_token` is set in the config, the page asks for
the token once (kept in `sessionStorage`) and sends it as a Bearer header on
every request. When no `api_token` is configured, a CSRF origin guard rejects
browser cross-site mutating requests (`Sec-Fetch-Site` / `Origin` checks) while
the CLI and scripts remain unaffected.

**Security note:** the API binds to loopback by default; keep it that way
unless you understand the implications.

## Config reference

See `supervisor.example.toml` — it documents every field. Task states:
`running`, `delayed` (waiting out `start_delay_sec` before the first launch),
`backoff`, `cooldown`, `stopped` (parked by user),
`disabled` (`enabled = false`).

## MVP limitations (planned work)

- `scheduled` mode (run by time window) — planned v1.1
- `on_error` actions (recovery script, Telegram/webhook notification) — v1.1
- Liveness health checks (heartbeat file / TCP port / checker script) — v1.1
- Graceful stop (console event, then kill) — v1.1; MVP terminates the tree
- Crash counters are not persisted; a service restart resets them — v1.1
- Web panel on 127.0.0.1 (shipped in v0.2.0)
- External watchdog task (second line after SCM recovery) — v1.2
- `[supervisor]` settings changes (log_dir, api_addr) need a service restart;
  task sections hot-reload

## Layout

```
cmd/supervisor        CLI entry point and subcommands
internal/config       TOML model, validation (defaults, duplicate names)
internal/core         runner state machine, crash tracker, supervisor registry
internal/proc         Job Object launch (py/bat/vbs/exe), pipes, tree kill
internal/logw         size-capped rotating logs
internal/api          loopback admin HTTP API
internal/runtime      boot orchestration + single-instance mutex
internal/winsvc       service handler, install/uninstall, SCM recovery
testdata              smoke-test config and helper scripts
```
