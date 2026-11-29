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

## Config reference

See `supervisor.example.toml` — it documents every field. Task states:
`running`, `backoff`, `cooldown`, `stopped` (parked by user),
`disabled` (`enabled = false`).

## MVP limitations (planned work)

- `scheduled` mode (run by time window) — planned v1.1
- `on_error` actions (recovery script, Telegram/webhook notification) — v1.1
- Liveness health checks (heartbeat file / TCP port / checker script) — v1.1
- Graceful stop (console event, then kill) — v1.1; MVP terminates the tree
- Crash counters are not persisted; a service restart resets them — v1.1
- Web panel on 127.0.0.1 — v1.2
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
