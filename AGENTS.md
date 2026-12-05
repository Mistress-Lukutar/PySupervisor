# AGENTS.md — PySupervisor

## Project

PySupervisor keeps Python apps (`.py` directly or `.bat` launchers, plus `.vbs`/`.exe`)
alive on Windows: runs as a service `PySupervisor`, auto-restarts tasks (backoff +
crash-loop cooldown), isolates each task in a Job Object, TOML config with hot-reload,
loopback admin API + CLI. Written in Go as a single static binary.

## Commands

`go` is NOT on PATH — call it by full path (Git Bash): `"/c/Program Files/Go/bin/go.exe"`
(Go 1.27.4, installed via winget 2026-11-30).

```bash
cd /c/_Source/_Supervisor
"/c/Program Files/Go/bin/go.exe" build -o bin/supervisor.exe ./cmd/supervisor
"/c/Program Files/Go/bin/go.exe" vet ./...
"/c/Program Files/Go/bin/go.exe" test ./...
"/c/Program Files/Go/bin/go.exe" fmt ./...
```

Smoke test (console mode, no service):

```bash
./bin/supervisor.exe console -config testdata/smoke.toml   # background
./bin/supervisor.exe status -config testdata/smoke.toml    # second shell
```

`testdata/smoke.toml`: `crasher` shows backoff → cooldown, `healthy` stays running;
logs in `testdata/smoke_logs/`. The web dashboard is available while the smoke console
runs at http://127.0.0.1:8494. Kill the console with
`taskkill //F //IM supervisor.exe`.

Validate a config without starting anything: `./bin/supervisor.exe check -config <path>`
(TOML parse + defaults + task path existence; exit code 1 on problems).
Note: the running service locks `bin/supervisor.exe` — build to another name to
iterate while the service is up, and swap the binary at a service restart.

## Layout & dependency direction

- `cmd/supervisor` — CLI dispatch, service/console commands, API client.
- `internal/config` — TOML model + validation. Durations are `*_sec` numbers; pointer
  fields distinguish "omitted" (apply default) from zero.
- `internal/core` — Runner state machine (one goroutine per task), CrashTracker/NextDelay
  (pure logic, unit-tested), Supervisor registry, diff-based Reload.
- `internal/proc` — CreateProcess + per-task Job Object (kill-on-close), pipe drains,
  task → command line (py/bat/vbs/exe dispatch).
- `internal/logw` — size-capped rotating writer (mutex-safe, idempotent Close).
- `internal/api` — loopback admin HTTP API; `Backend` interface. Imports `core`,
  `config` and `webui`.
- `internal/runtime` — Boot orchestration: config → single-instance mutex → core → API →
  auto-reload ticker; implements api.Backend. Imports `api`, `config`, `core`, `version`.
- `internal/webui` — embedded single-file dashboard served at `GET /{$}`; imports
  nothing but stdlib (`embed`, `net/http`).
- `internal/version` — shared version string (`const Version`).
- `internal/winsvc` — svc.Handler, install/uninstall, SCM recovery actions.

Imports flow: `cmd → runtime/winsvc → core/api/config/proc/logw/webui/version`;
`api` imports `core`, `config` and `webui`. No cycles: Boot lives in `runtime`, not
`core`, for exactly this reason.

## Critical behaviors (do not break)

- **Runner.Loop must never return except via ctx cancellation.** "Parked" is the
  StateStopped/StateDisabled select branch, NOT a loop exit. Early returns once made
  start-after-stop hang forever — regression tests exist (internal/core/runner_test.go).
- Launch order is fixed: create process SUSPENDED → AssignProcessToJobObject
  (KILL_ON_JOB_CLOSE) → ResumeThread. This is what guarantees whole-tree kill
  (bat → python → …) and zero orphans. Do not replace with os/exec (no hThread to resume).
- Every request() must be answered via its buffered `done` channel or aborted by ctx.
- Stale exit reports are filtered by `rep.proc == r.current`; stop of a running task
  relies on the exit report to flip state to stopped.
- API config edits go through `config.ApplyEdit` (write temp file → `config.Load`
  validate → atomic rename) followed by an explicit `Reload`; the single-instance mutex
  name is pinned by a unit test (`internal/runtime/runtime_test.go`) because a "cosmetic"
  rename would break mixed-version mutual exclusion.

## Windows gotchas

- In PowerShell, `sc` is an alias for `Set-Content`: `sc query PySupervisor` silently
  creates a file named `query` containing "PySupervisor" instead of querying the
  service. Use `sc.exe` (and do not commit the stray files this creates).
- x/sys/windows: `SetInformationJobObject(job, class, uintptr(&info), size)` returns
  `(int, error)`; field is `StartupInfo.StdErr` (not StdError).
- Batch files need **CRLF** — LF-only `.bat` breaks `goto` labels; testdata bats are CRLF.
- `cmd /c` with quoted paths needs the outer-quote trick: `cmd.exe /c ""C:\a b\x.bat" arg"`.
- Race detector works: use the 64-bit WinLibs gcc (installed via winget 2026-11-30).
  The old 32-bit gcc in `C:\MinGW\bin` shadows PATH, so prepend the WinLibs one:
  `%LOCALAPPDATA%\Microsoft\WinGet\Packages\BrechtSanders.WinLibs.POSIX.UCRT_Microsoft.Winget.Source_8wekyb3d8bbwe\mingw64\bin`,
  then `CGO_ENABLED=1 go test -race ./...`.
- `install` requires elevation and registers a real Windows service — never run it from
  an agent session without explicit user confirmation.

## Conventions

- Every .go file starts with a header comment: `File / Brief / Author: Mistress-Lukutar /
  Date (YYYY-MM-DD) / Version`. Bump the patch version when meaningfully editing a file.
- Comments, doc comments (required on all exported symbols) and README are English;
  code is gofmt-formatted.
- No `fmt.Println` outside `cmd/` (entry point only). Runtime events go through
  supervisor.log / task-log writers (`eventf` / `logf`). Wrap errors with `%w` + context;
  never swallow silently — if a failure is genuinely non-actionable (writing to the
  failing log itself), say so in a comment.
- Conventional Commits: imperative subject ≤50 chars, lowercase, no trailing period.
- Git-ignored: `.agents/`, `bin/`, `logs/`, `smoke_logs/`, `supervisor.toml`, `*.log`.

## Config semantics

`max_restarts` (0 = unlimited) crashes within `restart_window_sec` → `cooldown_sec`
pause; uptime ≥ `stable_after_sec` resets the counter; `restart_delay_sec` base delay,
optional `restart_backoff_mult` (1 = fixed) capped by `restart_max_delay_sec`.
`[supervisor]` settings (log_dir, api_addr) apply only after a service restart; task
sections hot-reload every `reload_interval_sec` (added → start, removed → stop,
changed → restart). The admin API can add/update/remove tasks and toggle `enabled`
(targeted edits preserving comments outside the affected block; see
`internal/config/edit.go`). Roadmap and MVP limitations: README.md → "MVP limitations".
