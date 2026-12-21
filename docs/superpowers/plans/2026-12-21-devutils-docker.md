# devutils (base + Docker helper) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build `devutils`, a Go CLI with an interactive root menu and a Docker helper (live per-container graphs, container/Compose/image/cleanup actions, engine autostart) that works on Linux and Windows.

**Architecture:** Cobra commands and Bubble Tea screens are thin layers over a terminal-agnostic `docker.Service` interface. A hybrid backend uses the official Moby Go SDK for reads, stats and lifecycle, and shells out to the `docker` CLI for Compose, interactive shells and Docker Desktop control. All engine access goes through one resolved endpoint so SDK and CLI always talk to the same engine.

**Tech Stack:** Go 1.27 · `github.com/spf13/cobra` v1.10.2 · `github.com/moby/moby/client` v0.6.4 + `github.com/moby/moby/api` v1.57.1 · `charm.land/bubbletea/v2` v2.4.1 · `charm.land/bubbles/v2` v2.2.2 · `charm.land/lipgloss/v2` v2.1.1 · `charm.land/huh/v2` v2.0.3 · `github.com/pelletier/go-toml/v2` v2.4.3 · `github.com/sahilm/fuzzy` v0.1.3 · `golang.org/x/term` v0.49.0 · `github.com/docker/go-units` v0.5.0

**Spec:** `docs/superpowers/specs/2026-12-21-devutils-docker-design.md`

## Global Constraints

- Module path: `github.com/bmunoz-dev/devutils` (active `gh` account; easy to rename later). Binary name: `devutils`.
- `go.mod` declares `go 1.27`; the machine has Go 1.22.2, so every `go` command runs with `GOTOOLCHAIN=auto` (default) and downloads go1.27.x on first use. If a command fails with "requires go >=", prefix it with `GOTOOLCHAIN=go1.27.5`.
- No cgo. `GOOS=windows GOARCH=amd64 go build ./cmd/devutils` must succeed after every task that touches non-test code.
- Code identifiers and comments in English. Everything the user sees (help text, messages, TUI labels, errors) in Spanish.
- Data on stdout, messages/progress/errors on stderr. `--json` output is a stable contract (snake_case keys).
- Colors only when stdout is a TTY and `NO_COLOR` is unset; `FORCE_COLOR` forces them; `TERM=dumb` disables them.
- Exit codes: `0` ok, `1` general error, `2` usage error (bad flags, ambiguous name), `130` interrupted (SIGINT).
- Destructive actions (rm container/image, clean, compose down) require confirmation unless `--yes`; without a TTY and without `--yes` they fail with exit code 2 and say to add `--yes`.
- Config file: `os.UserConfigDir()/devutils/config.toml`. State file: `os.UserCacheDir()/devutils/projects.json`. Env prefix `DEVUTILS_`.
- Engine autostart timeout: 90 s. Stats sparkline window: 60 samples. Default refresh interval: 1 s.
- Windows containers: metrics that don't exist render as `n/d` (never a fake 0).
- TUI tests drive models directly (`Update` with `tea.KeyPressMsg` / custom msgs, assert on state and `View().Content`); no teatest dependency (it has no tagged release).
- Commit after every task with a conventional message ending in `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.

## Review Focus

1. **Engine not running / socket missing** (Docker Desktop off, which is this machine's normal state): every command and the panel must autostart or fail with a Spanish message and exit 1, never a raw Go dial error or a hang beyond 90 s. → Task 5 tests `TestEnsureRunning_Timeout` and Task 9 test `TestPs_EngineDownNoStart`.
2. **Ambiguous or unknown partial container name in a script** (no TTY): exit 2 listing candidates, never act on the first match. → Task 6 `TestResolve_Ambiguous`, Task 9 `TestStop_AmbiguousNoTTY`.
3. **Piping `--json` while autostart prints progress**: progress must go to stderr only so `devutils docker ps --json | jq` stays valid. → Task 9 `TestPs_JSONStdoutClean`.
4. **Named volumes during cleanup**: never included by default or by `--volumes`; only `--named-volumes` or explicit wizard selection. → Task 8 `TestBuildCleanPlan_NamedVolumesExcluded`.
5. **Container stops or disappears while its stats stream is open in the panel**: stream ends, the row shows stopped, no goroutine leak, no panic on nil stats. → Task 13 `TestPanel_StatsStreamEndsOnStop`.

---

## File Structure

```
cmd/devutils/main.go                 entry: run cli.Execute, map error → exit code
internal/exitcode/exitcode.go        typed errors (UsageError, Interrupted) + Code(err) int
internal/output/printer.go           Printer: JSON vs human, TTY + color detection
internal/output/format.go            Bytes(), Percent(), Rate(), Table rendering for human output
internal/config/config.go            Config struct, Load() with precedence
internal/docker/types.go             Container, Project, Image, Volume, StatsSample, CleanPlan… (plain structs)
internal/docker/service.go           Service interface
internal/docker/endpoint.go          ResolveEndpoint (DOCKER_HOST > active context > platform default)
internal/docker/enginectl.go         EngineController: Status/Start/Stop/EnsureRunning
internal/docker/runner.go            Runner interface for exec'ing the docker CLI (+ real impl)
internal/docker/stats.go             pure metric math (CPU%, mem, rates) + Ring buffer
internal/docker/match.go             partial-name resolution
internal/docker/projects.go          Compose project discovery + registry (projects.json)
internal/docker/compose.go           compose argv building + execution via Runner
internal/docker/clean.go             cleanup plan + execution
internal/docker/engine.go            Moby SDK implementation of Service
internal/docker/dockertest/fake.go   in-memory fake Service for tests
internal/cli/root.go                 root cmd, global flags, menu launch, version, completion
internal/cli/docker_*.go             one file per docker subcommand group
internal/tui/theme.go                lipgloss styles/palette
internal/tui/components/*.go         sparkline, helpbar, confirm, palette, spinner screen
internal/tui/menu.go                 root utility menu
internal/tui/dockerui/*.go           panel, tabs, logs view, inspect view, wizards
README.md
```

---

### Task 1: Project skeleton, exit codes, output printer

**Files:**
- Create: `go.mod`, `cmd/devutils/main.go`, `internal/exitcode/exitcode.go`, `internal/output/printer.go`, `internal/output/format.go`, `internal/cli/root.go`, `.gitignore`
- Test: `internal/exitcode/exitcode_test.go`, `internal/output/printer_test.go`, `internal/output/format_test.go`, `internal/cli/root_test.go`

**Interfaces:**
- Produces:
  - `exitcode.UsageError{Msg string}` (implements `error`), `exitcode.ErrInterrupted`, `exitcode.Code(err error) int`
  - `output.Mode` (`ModeHuman`, `ModeJSON`); `output.New(stdout, stderr io.Writer, json bool) *output.Printer`
  - `(*Printer).JSON(v any) error`, `(*Printer).Infof(format string, a ...any)` (stderr), `(*Printer).Errorf(...)` (stderr), `(*Printer).Table(headers []string, rows [][]string)` (stdout), `(*Printer).ColorEnabled() bool`, `(*Printer).IsTTY() bool`, `(*Printer).Out() io.Writer`
  - `output.Bytes(n uint64) string` (go-units `BytesSize`, e.g. "312MiB"), `output.Percent(p float64) string` ("12.3%"), `output.Rate(bytesPerSec float64) string` ("1.2 MB/s"), `output.NA = "n/d"`
  - `cli.NewRootCmd(deps cli.Deps) *cobra.Command`; `cli.Deps{Stdout, Stderr io.Writer; Stdin io.Reader; Env func(string) string; Version string}`; `cli.Execute(ctx context.Context, deps cli.Deps) error`

- [ ] **Step 1:** `go mod init github.com/bmunoz-dev/devutils`, set `go 1.27`, `.gitignore` with `/devutils`, `/devutils.exe`, `/dist/`.
- [ ] **Step 2: Write failing tests**
  - `TestCode`: `Code(nil)==0`, `Code(errors.New("x"))==1`, `Code(&UsageError{"x"})==2`, `Code(fmt.Errorf("w: %w", &UsageError{}))==2`, `Code(ErrInterrupted)==130`, `Code(context.Canceled)==130`.
  - `TestPrinter_ColorDetection`: with a `bytes.Buffer` (not TTY) → `ColorEnabled()==false`; env `FORCE_COLOR=1` → true; `NO_COLOR=1` + `FORCE_COLOR=1` → false. (Printer takes an env lookup func via `output.NewWithEnv(stdout, stderr, json, env func(string) string)`; `New` uses `os.Getenv`.)
  - `TestPrinter_InfoGoesToStderr`: `Infof("hola")` writes to stderr buffer, stdout stays empty.
  - `TestPrinter_JSON`: `JSON(map[string]int{"a":1})` writes `{"a":1}\n` (compact, one line) to stdout.
  - `TestFormat`: `Bytes(327155712)=="312MiB"` (go-units `BytesSize`, base 1024); `Percent(12.345)=="12.3%"`; `Rate(1258291)=="1.2MiB/s"`.
  - `TestRoot_Version`: run root with args `version` → stdout `devutils <Version>\n`.
  - `TestRoot_UnknownFlagIsUsageError`: args `--nope` → returned error satisfies `Code(err)==2`.
- [ ] **Step 3:** Run `go test ./...` → FAIL (undefined symbols).
- [ ] **Step 4: Implement.** Root command: `Use: "devutils"`, `Short` in Spanish, `SilenceUsage/SilenceErrors: true`, `SetFlagErrorFunc` wrapping into `UsageError`. Global persistent flags: `--json`, `--no-color`, `-q/--quiet`, `-v/--verbose`, `--yes/-y`, `--no-start`. Subcommands: `version`, `completion [bash|zsh|fish|powershell]` (Cobra generators). Root `RunE` with no args: placeholder that prints the help for now (Task 16 replaces it with the menu). `main.go`: `signal.NotifyContext(ctx, os.Interrupt)`, call `cli.Execute`, print error via stderr `Error: <msg>` unless interrupted, `os.Exit(exitcode.Code(err))`. Version injected with `-ldflags "-X main.version=…"`, default `dev`.
- [ ] **Step 5:** `go test ./... && go vet ./... && GOOS=windows go build ./cmd/devutils` → PASS.
- [ ] **Step 6:** Commit `feat: project skeleton with exit codes and output printer`.

### Task 2: Configuration

**Files:**
- Create: `internal/config/config.go`
- Test: `internal/config/config_test.go`

**Interfaces:**
- Produces:
```go
type Config struct {
    Engine  EngineConfig  `toml:"engine"`
    Compose ComposeConfig `toml:"compose"`
    UI      UIConfig      `toml:"ui"`
}
type EngineConfig  struct { Autostart bool `toml:"autostart"` }            // default true
type ComposeConfig struct { Projects map[string]string `toml:"projects"` } // name → folder
type UIConfig      struct { RefreshInterval Duration `toml:"refresh_interval"`; Theme string `toml:"theme"`; Shell string `toml:"shell"` } // 1s, "default", "" (auto bash→sh)
type Duration struct{ time.Duration } // TOML text "2s"
func Default() Config
func DefaultPath() (string, error)             // os.UserConfigDir()/devutils/config.toml
func Load(path string, env func(string) string) (Config, error)
```

- [ ] **Step 1: Write failing tests**
  - `TestLoad_MissingFileReturnsDefaults`: nonexistent path → `Default()`, nil error; `Engine.Autostart==true`, `UI.RefreshInterval==1s`.
  - `TestLoad_FileOverridesDefaults`: TOML with `[engine] autostart=false`, `[compose.projects] odoo="/srv/odoo"`, `[ui] refresh_interval="2s"` → values applied.
  - `TestLoad_EnvOverridesFile`: file autostart=false, env `DEVUTILS_ENGINE_AUTOSTART=true` → true; `DEVUTILS_UI_REFRESH_INTERVAL=500ms` → 500ms.
  - `TestLoad_InvalidTOMLMentionsPath`: malformed file → error whose message contains the path.
- [ ] **Step 2:** Run → FAIL.
- [ ] **Step 3: Implement** with go-toml/v2. Flags override env/file at the CLI layer (Task 9 maps `--no-start` onto `Engine.Autostart=false`). Supported env vars: `DEVUTILS_ENGINE_AUTOSTART`, `DEVUTILS_UI_REFRESH_INTERVAL`, `DEVUTILS_UI_THEME`, `DEVUTILS_UI_SHELL`.
- [ ] **Step 4:** Run → PASS.
- [ ] **Step 5:** Commit `feat: config loading with flags > env > file > defaults precedence`.

### Task 3: Domain types, Service interface and fake

**Files:**
- Create: `internal/docker/types.go`, `internal/docker/service.go`, `internal/docker/dockertest/fake.go`
- Test: `internal/docker/dockertest/fake_test.go`

**Interfaces:**
- Produces (all JSON tags snake_case; these structs are the `--json` contract):
```go
type ContainerState string // "running","exited","paused","created","restarting","dead"
type Container struct {
    ID, Name, Image string; State ContainerState; Status string
    Project, Service string            // from compose labels, "" if standalone
    Ports []Port; Created time.Time; Labels map[string]string `json:"-"`
    Platform string                    // "linux" | "windows"
}
type Port struct { HostIP string; HostPort, ContainerPort uint16; Proto string }
type ContainerDetail struct { Container; Env []EnvVar; Mounts []Mount; Networks []string; Command string }
type EnvVar struct { Key, Value string; Secret bool } // Secret ⇒ Value is masked "••••" when rendered
type Mount  struct { Type, Source, Destination string; ReadOnly bool }
type StatsSample struct {
    At time.Time
    CPUPercent float64; CPUAvailable bool
    MemUsage, MemLimit uint64; MemAvailable bool
    NetRxBytes, NetTxBytes uint64
    BlkReadBytes, BlkWriteBytes uint64; BlkAvailable bool
}
type Image  struct { ID string; Tags []string; Size int64; Created time.Time; Containers int64; Dangling bool }
type Volume struct { Name string; Anonymous bool; Size int64; InUse bool }
type LogOptions struct { Follow bool; Since string; Tail string; Grep string }
type Service interface {
    Ping(ctx context.Context) error
    ListContainers(ctx context.Context, all bool) ([]Container, error)
    InspectContainer(ctx context.Context, id string) (ContainerDetail, error)
    StartContainer(ctx context.Context, id string) error
    StopContainer(ctx context.Context, id string) error
    RestartContainer(ctx context.Context, id string) error
    RemoveContainer(ctx context.Context, id string, force bool) error
    Logs(ctx context.Context, id string, opts LogOptions) (io.ReadCloser, error) // demultiplexed, plain text lines
    StatsStream(ctx context.Context, id string) (<-chan StatsSample, error)       // closes on ctx done / container stop
    StatsOnce(ctx context.Context, id string) (StatsSample, error)
    ListImages(ctx context.Context) ([]Image, error)
    RemoveImage(ctx context.Context, id string, force bool) error
    PullImage(ctx context.Context, ref string, progress io.Writer) error
    ListVolumes(ctx context.Context) ([]Volume, error)
    RemoveVolume(ctx context.Context, name string) error
    PruneContainers(ctx context.Context) (reclaimed uint64, err error)
    PruneImages(ctx context.Context, all bool) (uint64, error)  // all=false ⇒ dangling only
    PruneNetworks(ctx context.Context) error
    PruneBuildCache(ctx context.Context) (uint64, error)
    DiskUsage(ctx context.Context) (DiskUsage, error)
}
type DiskUsage struct { BuildCacheSize int64 }
```
  - `dockertest.Fake` struct with exported slices/maps (`Containers`, `Images`, `Volumes`, `Stats map[string][]StatsSample`, `PingErr error`, `Calls []string`) implementing `docker.Service`; every mutating method appends `"<Method> <arg>"` to `Calls`.

- [ ] **Step 1: Write failing test** `TestFakeImplementsService` (`var _ docker.Service = (*dockertest.Fake)(nil)`) and `TestFake_RecordsCalls`: `StopContainer(ctx,"abc")` → `Calls==["StopContainer abc"]`; `StatsStream` replays `Stats["abc"]` then closes.
- [ ] **Step 2:** Run → FAIL.
- [ ] **Step 3:** Implement types, interface, fake.
- [ ] **Step 4:** Run → PASS. Commit `feat: docker domain types, Service interface and test fake`.

### Task 4: Endpoint resolution

**Files:**
- Create: `internal/docker/endpoint.go`
- Test: `internal/docker/endpoint_test.go`

**Interfaces:**
- Produces:
```go
type Endpoint struct {
    Host        string // e.g. unix:///home/u/.docker/desktop/docker.sock, npipe:////./pipe/dockerDesktopLinuxEngine
    ContextName string // "" when from DOCKER_HOST or platform default
    Source      string // "env" | "context" | "default"
    IsDesktop   bool   // context name starts with "desktop-" or Metadata.Description == "Docker Desktop"
}
func ResolveEndpoint(env func(string) string, dockerConfigDir string, goos string) (Endpoint, error)
func DefaultDockerConfigDir(env func(string) string) string // $DOCKER_CONFIG or ~/.docker
func (e Endpoint) CLIEnv() []string // ["DOCKER_HOST=<Host>"] — appended to every docker CLI exec
```
- Algorithm: `DOCKER_HOST` set → Source env. Else `DOCKER_CONTEXT` env or `currentContext` from `<dir>/config.json`; if non-empty and not `default`, read `<dir>/contexts/meta/<sha256hex(name)>/meta.json` → `Endpoints.docker.Host`. Else platform default: linux `unix:///var/run/docker.sock`, windows `npipe:////./pipe/docker_engine`. With context `default` on Windows and Docker Desktop installed, `docker_engine` is what Desktop serves.

- [ ] **Step 1: Write failing tests** (temp dir fixtures; one meta.json copied from this machine's shape: `{"Name":"desktop-linux","Metadata":{"Description":"Docker Desktop"},"Endpoints":{"docker":{"Host":"unix:///home/u/.docker/desktop/docker.sock"}}}`):
  - `TestResolve_EnvWins`: `DOCKER_HOST=tcp://x:2375` + context file present → Host tcp, Source "env".
  - `TestResolve_ActiveContext`: config.json `{"currentContext":"desktop-linux"}` → Host from meta, Source "context", IsDesktop true.
  - `TestResolve_DockerContextEnvOverridesConfig`.
  - `TestResolve_DefaultLinux` / `TestResolve_DefaultWindows` (goos param).
  - `TestResolve_MissingMetaIsError`: currentContext points to an unknown name → error mentioning the context name in Spanish ("contexto de Docker «x» no encontrado").
- [ ] **Step 2:** Run → FAIL. **Step 3:** Implement. **Step 4:** Run → PASS.
- [ ] **Step 5:** Commit `feat: resolve docker endpoint from env, active context or default`.

### Task 5: CLI runner and engine controller (autostart)

**Files:**
- Create: `internal/docker/runner.go`, `internal/docker/enginectl.go`
- Test: `internal/docker/enginectl_test.go`

**Interfaces:**
- Consumes: `Endpoint` (Task 4), `Service.Ping` (Task 3).
- Produces:
```go
type Runner interface {
    Run(ctx context.Context, dir string, args []string, stdout, stderr io.Writer) error // runs "docker <args...>" with Endpoint.CLIEnv()
    LookPath() error                                                                     // nil if docker CLI is on PATH
    RunRaw(ctx context.Context, name string, args ...string) error                       // other binaries (systemctl)
    Command(ctx context.Context, dir string, args ...string) *exec.Cmd                   // prepared "docker <args>" (env set, stdio unset) for tea.ExecProcess / interactive use
}
func NewExecRunner(ep Endpoint) Runner
type EngineStatus string // "running" | "stopped" | "unknown"
type EngineController struct {
    Endpoint Endpoint; Runner Runner; Pinger interface{ Ping(context.Context) error }
    GOOS string; Timeout time.Duration /* 90s */; PollEvery time.Duration /* 1s */
    Progress func(msg string) // nil-safe; CLI writes to stderr, TUI forwards to spinner
}
func (c *EngineController) Status(ctx context.Context) EngineStatus
func (c *EngineController) Start(ctx context.Context) error
func (c *EngineController) Stop(ctx context.Context) error
func (c *EngineController) EnsureRunning(ctx context.Context, autostart bool) error
var ErrEngineDown        // "Docker no está corriendo"
var ErrNeedsManualStart  // wraps hint "Ejecuta: sudo systemctl start docker"
```
- Start strategy: `IsDesktop` → `docker desktop start --detach`, then poll Ping every `PollEvery` until `Timeout`; if `docker desktop start` fails and GOOS==linux → `RunRaw("systemctl","--user","start","docker-desktop")`. Not desktop on linux → return `ErrNeedsManualStart` (never run sudo). Stop: desktop → `docker desktop stop`; otherwise `ErrNeedsManualStart` with `sudo systemctl stop docker`. Progress messages (Spanish): "Iniciando Docker Desktop…", "Esperando al motor de Docker… (Ns)", "Docker listo".

- [ ] **Step 1: Write failing tests** with a fake runner (records argv, configurable errors) and a fake pinger (fails N times then succeeds):
  - `TestEnsureRunning_AlreadyUp`: pinger ok → no runner calls.
  - `TestEnsureRunning_AutostartDesktop`: pinger fails 3× → runner got `["desktop","start","--detach"]`, returns nil, Progress received "Docker listo".
  - `TestEnsureRunning_NoAutostart`: autostart=false, ping fails → `errors.Is(err, ErrEngineDown)`, no runner calls.
  - `TestEnsureRunning_Timeout`: pinger always fails, Timeout 50ms, PollEvery 10ms → `ErrEngineDown`, finishes < 500ms.
  - `TestStart_FallbackSystemctl`: desktop start errors on linux → RunRaw `systemctl --user start docker-desktop`.
  - `TestStart_NativeEngineNeedsManual`: IsDesktop=false linux → `ErrNeedsManualStart`, message contains `sudo systemctl start docker`.
- [ ] **Step 2:** Run → FAIL. **Step 3:** Implement (exec runner uses `exec.CommandContext`, `cmd.Env = append(os.Environ(), ep.CLIEnv()...)`). **Step 4:** Run → PASS.
- [ ] **Step 5:** Commit `feat: engine controller with Docker Desktop autostart`.

### Task 6: Metric math and partial-name matching

**Files:**
- Create: `internal/docker/stats.go`, `internal/docker/match.go`
- Test: `internal/docker/stats_test.go`, `internal/docker/match_test.go`

**Interfaces:**
- Produces:
```go
// Raw counters as reported by the engine, decoupled from the SDK struct.
type RawStats struct {
    Read time.Time
    CPUTotal, PreCPUTotal, SystemCPU, PreSystemCPU uint64; OnlineCPUs uint32
    MemUsage, MemCache, MemLimit uint64
    NetRx, NetTx, BlkRead, BlkWrite uint64
    Windows bool
}
func SampleFromRaw(r RawStats) StatsSample                 // docker CLI formula; Windows ⇒ CPUAvailable/MemAvailable/BlkAvailable per spec ("n/d")
type Rates struct { NetRx, NetTx, BlkRead, BlkWrite float64 } // bytes/s
func RatesBetween(prev, cur StatsSample) Rates             // 0 when dt<=0 or counter went backwards (restart)
type Ring[T any] struct{ /* fixed cap */ }
func NewRing[T any](capacity int) *Ring[T]
func (r *Ring[T]) Push(v T); func (r *Ring[T]) Values() []T  // oldest→newest, len<=cap
type MatchResult struct { Match *Container; Candidates []Container }
func ResolveContainer(all []Container, query string) (MatchResult, error)
var ErrNoMatch // "ningún contenedor coincide con «q»"
```
- CPU% formula (docker CLI): `cpuDelta = CPUTotal-PreCPUTotal; sysDelta = SystemCPU-PreSystemCPU; if sysDelta>0 && cpuDelta>0 { pct = cpuDelta/sysDelta * OnlineCPUs * 100 }`. Mem used = `MemUsage - MemCache` (cache = `inactive_file` on cgroup v2).
- Match order: exact ID or ID prefix (≥3 chars) → exact name → exact `Service` within compose → case-insensitive substring of name. First tier with ≥1 hit wins; exactly one hit → `Match`; several → `Candidates` and nil error (caller decides prompt vs exit 2); none → `ErrNoMatch`.

- [ ] **Step 1: Write failing tests**
  - `TestSampleFromRaw_CPU`: CPUTotal 2_000_000, Pre 1_000_000, System 20_000_000, PreSystem 10_000_000, OnlineCPUs 4 → `CPUPercent==40.0`.
  - `TestSampleFromRaw_MemSubtractsCache`: usage 500MiB, cache 100MiB → MemUsage 400MiB.
  - `TestSampleFromRaw_WindowsMarksUnavailable`: Windows=true → `BlkAvailable==false`, `MemAvailable` false when limit 0.
  - `TestRatesBetween`: rx 1000→3000 over 2s → NetRx 1000; counter reset (3000→100) → 0.
  - `TestRing`: cap 3, push 1..5 → `[3 4 5]`.
  - `TestResolve_ExactNameBeatsSubstring`: containers `api`, `api-worker`; query `api` → `api`.
  - `TestResolve_ServiceName`: `nexus_soft-api-1` with Service `api`; query `api` → that one.
  - `TestResolve_Ambiguous`: `nexus_soft-api-1`, `portfolio-api-1` (services `api` both) query `api` → 2 Candidates, Match nil.
  - `TestResolve_IDPrefix` and `TestResolve_NoMatch`.
- [ ] **Step 2:** FAIL → **Step 3:** implement → **Step 4:** PASS.
- [ ] **Step 5:** Commit `feat: container metric math, ring buffer and name matching`.

### Task 7: Compose projects (discovery, registry, argv)

**Files:**
- Create: `internal/docker/projects.go`, `internal/docker/compose.go`
- Test: `internal/docker/projects_test.go`, `internal/docker/compose_test.go`

**Interfaces:**
- Consumes: `Container` (labels), `Runner` (Task 5), `config.ComposeConfig`.
- Produces:
```go
type ProjectState string // "running" | "partial" | "stopped" | "down" (down = no containers at all)
type Project struct {
    Name, WorkingDir string; ConfigFiles []string
    State ProjectState; Containers []Container
    Source string // "labels" | "registry" | "config"
}
type Registry struct{ Path string } // projects.json
func DefaultRegistryPath() (string, error)               // os.UserCacheDir()/devutils/projects.json
func (r Registry) Load() ([]Project, error)              // missing file ⇒ empty, nil
func (r Registry) Save(ps []Project) error               // atomic: write temp + rename
func DiscoverProjects(containers []Container, reg []Project, cfg map[string]string) []Project // merged, sorted by name; also returns standalone containers grouping via GroupContainers
func GroupContainers(containers []Container) (projects map[string][]Container, standalone []Container)
func ProjectFromDir(dir string) (Project, error)          // finds compose.yaml|compose.yml|docker-compose.yaml|docker-compose.yml (+ matching override), name = sanitized base dir
type ComposeAction string // "up","down","restart","build","logs"
func ComposeArgs(p Project, action ComposeAction, opts ComposeOpts) []string
type ComposeOpts struct { Build bool; Follow bool; Detach bool /* up default true */ }
type Compose struct { Runner Runner; Registry Registry }
func (c Compose) Run(ctx context.Context, p Project, action ComposeAction, opts ComposeOpts, stdout, stderr io.Writer) error
func (c Compose) Remember(ps []Project) error            // merge into registry (dedupe by name, update dir/files)
```
- Labels: `com.docker.compose.project`, `com.docker.compose.project.working_dir`, `com.docker.compose.project.config_files` (comma-separated), `com.docker.compose.service`.
- `ComposeArgs`: `["compose","-p",name,"-f",f1,"-f",f2,…, action, …]`; up → `up -d` (+`--build`); logs → `logs` (+`-f`); dir passed to Runner = `WorkingDir`. Config entries (`name → folder`) go through `ProjectFromDir`; a folder without a compose file is reported, not fatal.

- [ ] **Step 1: Write failing tests**
  - `TestGroupContainers`: two containers with project label `nexus_soft`, one without → map has `nexus_soft` (2), standalone (1).
  - `TestDiscover_RegistryKeepsDownProjects`: registry has `odoo` with no running containers → in result with State "down".
  - `TestDiscover_StateFromContainers`: 2 running → "running"; 1 running 1 exited → "partial"; all exited → "stopped".
  - `TestDiscover_ConfigFilesFromLabel`: label `"/a/docker-compose.yml,/a/docker-compose.override.yml"` → ConfigFiles both.
  - `TestComposeArgs_UpWithOverride`: expect `[]string{"compose","-p","odoo","-f","/a/docker-compose.yml","-f","/a/docker-compose.override.yml","up","-d","--build"}`.
  - `TestRegistry_RoundTripAndMissingFile`.
  - `TestProjectFromDir_FindsOverride` (temp dir with both files).
  - `TestComposeRun_UsesWorkingDir`: fake runner records `dir == p.WorkingDir`.
- [ ] **Step 2:** FAIL → **Step 3:** implement → **Step 4:** PASS.
- [ ] **Step 5:** Commit `feat: compose project discovery, registry and command building`.

### Task 8: Cleanup plan

**Files:**
- Create: `internal/docker/clean.go`
- Test: `internal/docker/clean_test.go`

**Interfaces:**
- Consumes: `Service` (Task 3).
- Produces:
```go
type CleanOptions struct { Images, Volumes, NamedVolumes, BuildCache bool; SelectedVolumes []string }
type CleanCategory string // "containers","dangling_images","unused_images","networks","build_cache","anonymous_volumes","named_volumes"
type CleanItem struct { Category CleanCategory; ID, Name string; Size int64 }
type CleanPlan struct { Items []CleanItem; TotalSize int64; Categories []CleanCategory }
func BuildCleanPlan(ctx context.Context, svc Service, o CleanOptions) (CleanPlan, error)
func ExecuteCleanPlan(ctx context.Context, svc Service, p CleanPlan) (reclaimed uint64, err error)
```
- Default (all flags false): stopped containers + dangling images + unused networks + build cache. `BuildCache` flag exists for explicit selection in the wizard; it's included in default too (spec: default includes build cache). `Images` → unused (no container) images instead of only dangling. `Volumes` → anonymous unused volumes. Named volumes only via `NamedVolumes` (all unused named) or `SelectedVolumes` (exact names). Execution removes named volumes one by one with `RemoveVolume`, never via prune.

- [ ] **Step 1: Write failing tests** against `dockertest.Fake`:
  - `TestBuildCleanPlan_DefaultIsSafe`: fake with 1 exited container, 1 dangling image, 1 unused tagged image, 1 anonymous + 1 named unused volume → categories `containers, dangling_images, networks, build_cache`; no volume items; unused tagged image absent.
  - `TestBuildCleanPlan_NamedVolumesExcluded`: `Volumes:true` → anonymous volume present, named absent.
  - `TestBuildCleanPlan_SelectedNamedVolume`: `SelectedVolumes:["pgdata"]` → only `pgdata` named item.
  - `TestBuildCleanPlan_InUseNeverIncluded`: in-use volume never in plan even with `NamedVolumes`.
  - `TestExecuteCleanPlan_NamedViaRemove`: plan with named volume → fake `Calls` contains `RemoveVolume pgdata` and no `PruneVolumes`.
- [ ] **Step 2:** FAIL → **Step 3:** implement → **Step 4:** PASS.
- [ ] **Step 5:** Commit `feat: conservative cleanup plan`.

### Task 9: Direct container commands (ps, logs, start/stop/restart/rm, stats, shell, engine)

**Files:**
- Create: `internal/cli/docker.go` (group + `dockerEnv` wiring), `internal/cli/docker_containers.go`, `internal/cli/docker_engine.go`, `internal/cli/prompt.go`
- Modify: `internal/cli/root.go` (register `docker`), `cli.Deps` gains factories
- Test: `internal/cli/docker_containers_test.go`, `internal/cli/docker_engine_test.go`, golden files in `internal/cli/testdata/*.golden`

**Interfaces:**
- Consumes: Tasks 1–6.
- Produces:
```go
// cli.Deps additions (tests inject fakes):
NewService  func(ep docker.Endpoint) (docker.Service, error)
NewRunner   func(ep docker.Endpoint) docker.Runner
ResolveEP   func() (docker.Endpoint, error)
IsTTY       func() bool
ConfigPath  string
// prompt.go
func confirm(d Deps, question string) (bool, error)                 // huh confirm when TTY; error UsageError("añade --yes …") when not TTY
func pickContainer(d Deps, cands []docker.Container) (docker.Container, error) // huh select when TTY; UsageError listing names otherwise
// docker.go
func (e *dockerEnv) ready(ctx context.Context) (docker.Service, error) // load config, resolve endpoint, EngineController.EnsureRunning(autostart && !--no-start), progress → stderr
```
- `ps`: table `NOMBRE  PROYECTO  ESTADO  IMAGEN  PUERTOS` (human) or JSON array of `Container`. `--all` includes stopped.
- `logs <ctr> [-f] [--since] [--tail 200] [--grep]`: copy `Service.Logs` to stdout, filtering lines containing `--grep` (case-insensitive).
- `start|stop|restart <ctr...>`; `rm <ctr...> [--force]` asks confirmation listing names. Each prints `✓ <accion> <name>` to stderr.
- `stats [ctr...] [--json]`: one `StatsOnce` per running container, table `NOMBRE CPU MEM NET↓ NET↑`.
- `shell <ctr> [--cmd]`: requires TTY; runs `Runner.Command(ctx, "", "exec","-it",id,cmd)` with os stdio attached; default cmd: config `UI.Shell` or try `bash`, fall back to `sh` when bash exits 126/127.
- `engine status|start|stop`: status prints `running`/`stopped` + endpoint (`--json` → `{"status":…, "host":…, "context":…}`); start/stop ignore autostart.

- [ ] **Step 1: Write failing tests** (root cmd built with fake service/runner, non-TTY buffers):
  - `TestPs_Human` (golden `ps.golden`) and `TestPs_JSON` (decode JSON, assert names).
  - `TestPs_JSONStdoutClean`: fake pinger fails twice then ok (autostart path) → stdout is valid JSON, progress text only in stderr.
  - `TestPs_EngineDownNoStart`: `--no-start`, ping fails → exit code 1, stderr contains "Docker no está corriendo" and `devutils docker engine start`.
  - `TestStop_Partial`: `stop api` → fake Calls `StopContainer <id>`.
  - `TestStop_AmbiguousNoTTY`: two matches → `Code(err)==2`, message lists both names, no Calls.
  - `TestRm_NoTTYWithoutYes`: → exit 2 "añade --yes"; with `--yes` → `RemoveContainer`.
  - `TestLogs_Grep`: fake log "a\nERROR x\nb\n", `--grep error` → stdout `ERROR x\n`.
  - `TestShell_RequiresTTY`: non-TTY → exit 2.
  - `TestEngineStatus_JSON`.
- [ ] **Step 2:** FAIL → **Step 3:** implement → **Step 4:** PASS (`go test ./internal/cli/ -update` flag regenerates goldens; review them before committing).
- [ ] **Step 5:** Commit `feat: direct docker container and engine commands`.

### Task 10: Moby SDK implementation of Service

**Files:**
- Create: `internal/docker/engine.go`, `internal/docker/engine_convert.go`
- Test: `internal/docker/engine_convert_test.go`, `internal/docker/engine_integration_test.go` (`//go:build integration`)

**Interfaces:**
- Consumes: `Endpoint`, `SampleFromRaw`, types.
- Produces: `func NewEngine(ep Endpoint) (*Engine, error)` (client via `client.New(client.WithHost(ep.Host), client.WithAPIVersionNegotiation())`), `*Engine` implements `Service`; `Close() error`.
- Notes for the implementer: v0.6 client methods take an options struct and return a `…Result` struct (e.g. `ContainerList(ctx, client.ContainerListOptions{All: all}) (ContainerListResult, error)`). Logs are multiplexed when the container has no TTY → demux with `github.com/moby/moby/api/pkg/stdcopy.StdCopy` through an `io.Pipe`. Stats: `ContainerStats(ctx, id, ContainerStatsOptions{Stream:true})` → JSON decoder loop over `Body` into `container.StatsResponse`, convert via `rawFromAPI` → `SampleFromRaw`; goroutine closes the channel on decode error/EOF/ctx done and closes `Body`. Secret env detection: key matches (case-insensitive) `PASS|SECRET|TOKEN|KEY|PWD|CREDENTIAL`. Platform from `OSType` in stats (`"windows"`).
- [ ] **Step 1: Write failing tests** for pure converters: `TestContainerFromSummary` (labels → Project/Service, ports mapped, name without leading `/`), `TestRawFromAPI` (cgroup v2 `inactive_file` used as cache; sums all network interfaces; sums blkio read/write ops entries `read`/`write` case-insensitive), `TestEnvSecretMasking` (`DB_PASSWORD` secret, `PORT` not).
- [ ] **Step 2:** FAIL → **Step 3:** implement → **Step 4:** PASS. Integration test (`go test -tags integration ./internal/docker/`): run `alpine sleep 30` via SDK, assert it lists, streams ≥2 stats samples, logs, stops, removes. Run it once with Docker Desktop started.
- [ ] **Step 5:** Wire real `NewService` in `cmd/devutils/main.go`; manual check `go run ./cmd/devutils docker ps` (Docker Desktop off → autostarts). Commit `feat: Moby SDK backed docker service`.

### Task 11: Direct image, compose and clean commands

**Files:**
- Create: `internal/cli/docker_images.go`, `internal/cli/docker_compose.go`, `internal/cli/docker_clean.go`
- Test: matching `_test.go` + goldens

**Interfaces:**
- Consumes: Tasks 7, 8, 9.
- Behaviour:
  - `images [--json]`: table `REPOSITORIO:TAG  ID(12)  TAMAÑO  CREADA  EN USO`. `images rm <img...> [--force]` with confirmation. `images pull <ref>` streams progress to stderr.
  - `compose ls [--json]`: table `PROYECTO ESTADO CONTENEDORES CARPETA`; also `Remember()`s discovered projects.
  - `compose up|down|restart|build|logs <proyecto> [--build] [-f]`: resolve project by exact or unique prefix (ambiguous → exit 2); `down` asks confirmation; requires docker CLI (`Runner.LookPath` error → Spanish message "Se necesita el comando docker en el PATH para Compose", exit 1).
  - `compose add <carpeta>`: `ProjectFromDir` + `Remember`; prints `✓ Proyecto «name» registrado`.
  - `clean [--images] [--volumes] [--named-volumes] [--build-cache] [--dry-run] [--yes]`: prints plan grouped by category with sizes and total ("Se liberarán ~X"); `--dry-run` stops there (exit 0); otherwise confirm (named volumes get a second, separate confirmation listing each name) then execute and print reclaimed.
- [ ] **Step 1: Write failing tests**: `TestImages_Human` (golden), `TestComposeLs_IncludesRegistryDown`, `TestComposeUp_Args` (fake runner argv equals `ComposeArgs` output, dir = WorkingDir), `TestComposeDown_NeedsYesNoTTY`, `TestComposeAdd_Registers` (temp dir + temp registry path), `TestClean_DryRunNoCalls` (no mutating Calls, stdout lists categories), `TestClean_NamedVolumesSecondConfirmNoTTY` (`--yes --named-volumes` executes; without `--yes` → exit 2).
- [ ] **Step 2:** FAIL → **Step 3:** implement → **Step 4:** PASS.
- [ ] **Step 5:** Commit `feat: image, compose and clean commands`.

### Task 12: TUI theme and reusable components

**Files:**
- Create: `internal/tui/theme.go`, `internal/tui/components/sparkline.go`, `helpbar.go`, `confirm.go`, `palette.go`, `waitscreen.go`
- Test: `internal/tui/components/*_test.go`

**Interfaces:**
- Produces:
```go
// theme.go
type Theme struct { Accent, Muted, OK, Warn, Danger, Border lipgloss.Style; /* …titles, selected row */ }
func NewTheme(name string, color bool) Theme // "default"; color=false ⇒ plain styles
// sparkline.go
func Sparkline(values []float64, width int, max float64) string // ▁▂▃▄▅▆▇█; right-aligned newest; max<=0 ⇒ auto from data; empty ⇒ spaces
// helpbar.go
type KeyHint struct { Key, Label string }
func HelpBar(hints []KeyHint, width int, t Theme) string        // "l logs · r reiniciar · …", wraps to 2 lines max
// confirm.go — modal yes/no
type Confirm struct { Title string; Body []string; Danger bool; /* focused button */ }
func NewConfirm(title string, body []string, danger bool) Confirm
func (c Confirm) Update(msg tea.Msg) (Confirm, ConfirmResult) // ConfirmPending|ConfirmYes|ConfirmNo; keys: y/s, n/esc, ←/→, enter
func (c Confirm) View(t Theme, width int) string
// palette.go — "/" fuzzy action search
type PaletteItem struct { Label string; Action string; Target string }
type Palette struct{ /* textinput + filtered list */ }
func NewPalette(items []PaletteItem) Palette
func (p Palette) Update(msg tea.Msg) (Palette, *PaletteItem, bool) // selected item when enter; closed=true on esc
func (p Palette) View(t Theme, width, height int) string
// waitscreen.go — spinner + message used while engine starts
type WaitScreen struct{ /* bubbles spinner */ }
func NewWaitScreen(msg string) WaitScreen; Update/View
```
- [ ] **Step 1: Write failing tests**
  - `TestSparkline`: `Sparkline([]float64{0,50,100},3,100)=="▁▄█"`; width 5 with 3 values → 2 leading spaces; all zeros → `"▁▁▁"`.
  - `TestHelpBar_Truncates`: width 20 with 5 hints → output lines ≤ 20 cells (use `lipgloss.Width`), max 2 lines.
  - `TestConfirm_Keys`: `y` → Yes; `esc` → No; `enter` with default focus "No" when Danger → No (destructive defaults to No).
  - `TestPalette_FuzzyFilter`: items "Reiniciar nexus_soft-api", "Reiniciar portfolio-api", "Ver logs nexus_soft-api"; typing `reini nexus` → first item ranked first; enter returns it.
- [ ] **Step 2:** FAIL → **Step 3:** implement (palette uses `sahilm/fuzzy` over `Label`, bubbles `textinput`) → **Step 4:** PASS.
- [ ] **Step 5:** Commit `feat: TUI theme and reusable components`.

### Task 13: Docker panel — containers tab with live stats

**Files:**
- Create: `internal/tui/dockerui/panel.go` (root model, tabs, layout), `containers.go` (tree list + detail pane), `stats.go` (stats subscription manager), `msgs.go`, `keys.go`
- Test: `internal/tui/dockerui/panel_test.go`, `stats_test.go`

**Interfaces:**
- Consumes: `docker.Service`, `docker.Compose`, `DiscoverProjects`, `Ring`, `RatesBetween`, components.
- Produces:
```go
type Deps struct {
    Svc docker.Service; Compose docker.Compose; Runner docker.Runner
    Registry []docker.Project; ConfigProjects map[string]string
    Refresh time.Duration; Theme tui.Theme
}
func NewPanel(d Deps) *Panel   // tea.Model; View() sets AltScreen=true, MouseMode=tea.MouseModeCellMotion
// msgs.go
type containersLoadedMsg struct{ list []docker.Container; err error }
type statsMsg struct{ id string; sample docker.StatsSample; ok bool } // ok=false ⇒ stream ended
type actionDoneMsg struct{ label string; err error }
type tickMsg time.Time
```
- Behaviour: on Init load containers + start ticking every `Refresh` (reload list). Stats manager keeps one stream per *running* container (`context.WithCancel` per id), reading via a `tea.Cmd` that waits on the channel and returns `statsMsg` then re-issues itself; cancels streams for containers that disappeared/stopped; per-container `Ring[StatsSample](60)`. Tree rows: project header (▼/▶, collapsible with enter/space/click), container rows with state dot `●` running / `○` stopped and CPU%; "sueltos" group last. Detail pane: name, state, CPU/MEM/NET/DISK sparklines + numbers (`n/d` when unavailable), ports, image. Keys: `↑/↓/k/j`, `tab`/`shift+tab` or `1/2/3` switch tabs, `q`/`ctrl+c` quit (cancels all streams), `?` toggles full help overlay. Mouse: click selects row / tab, wheel scrolls. Bottom HelpBar always visible with context hints. Errors appear in a status line (Spanish), not as a crash.
- [ ] **Step 1: Write failing tests** (fake service, call `Update` directly, run returned cmds synchronously in a helper `drain(cmd)` that executes up to N levels and feeds msgs back):
  - `TestPanel_GroupsByProject`: fake with `nexus_soft-api-1`/`nexus_soft-db-1` (project nexus_soft) and `redis` → View contains "nexus_soft" before "sueltos", and "redis" after "sueltos".
  - `TestPanel_Navigation`: `down` key moves selection; detail pane shows selected name.
  - `TestPanel_StatsUpdateSparkline`: feed 3 `statsMsg` for selected id → detail contains a non-empty sparkline and CPU text from last sample.
  - `TestPanel_StatsStreamEndsOnStop`: `statsMsg{ok:false}` then reload with container exited → no stream registered for id (`p.stats.active(id)==false`), view shows `○`, no panic.
  - `TestPanel_WindowsContainerShowsNA`: sample with `BlkAvailable=false` → "n/d" in DISK line.
  - `TestPanel_QuitCancelsStreams`: `q` → returns `tea.Quit` and all stream contexts are cancelled.
  - `TestPanel_MouseClickSelectsRow`.
- [ ] **Step 2:** FAIL → **Step 3:** implement → **Step 4:** PASS.
- [ ] **Step 5:** Wire `devutils docker` (no subcommand, TTY) → `ready()` then `tea.NewProgram(dockerui.NewPanel(…)).Run()`; without TTY print `ps` instead. Manual check with a running project. Commit `feat: interactive docker panel with live per-container graphs`.

### Task 14: Panel actions — logs, inspect, shell, lifecycle

**Files:**
- Create: `internal/tui/dockerui/logsview.go`, `inspectview.go`, `actions.go`
- Modify: `panel.go`, `containers.go`, `keys.go`
- Test: `internal/tui/dockerui/actions_test.go`, `logsview_test.go`

**Interfaces:**
- Consumes: `Service.Logs/InspectContainer/Start/Stop/Restart/Remove`, `Runner`, `components.Confirm`.
- Behaviour:
  - `l` → full-screen logs view (bubbles viewport): follows live (`Follow:true, Tail:"500"`), `space` pause/resume, `/` filter text (case-insensitive, highlights matches), `G` jump to end, `esc` back (cancels the log stream).
  - `i` → inspect view: ports, env (secrets masked `••••`, `v` reveals the selected one), mounts, networks, command; `esc` back.
  - `s` → `tea.ExecProcess(Runner.Command(ctx, "", "exec","-it",id,shell), …)`; on return reload. Missing docker CLI → status line message.
  - `r` restart, `x` stop / start toggle (by state), `D` remove — restart/stop show Confirm (Danger=false, default Yes); remove shows Confirm (Danger=true, default No). Result shown in status line `✓ Reiniciado nexus_soft-api-1` or error.
- [ ] **Step 1: Write failing tests**: `TestRestart_ConfirmThenCall` (`r`, then `y` → fake Calls `RestartContainer id`; `n` → no call), `TestRemove_DefaultsToNo` (`D`, `enter` → no call), `TestLogsView_FilterAndPause` (feed lines msg, set filter "err" → only matching lines in view; space toggles paused flag), `TestInspect_MasksSecrets` (`DB_PASSWORD=x` shown as `••••`), `TestShell_NoDockerCLI` (runner LookPath error → status contains "Se necesita el comando docker").
- [ ] **Step 2:** FAIL → **Step 3:** implement → **Step 4:** PASS.
- [ ] **Step 5:** Commit `feat: panel logs, inspect, shell and lifecycle actions`.

### Task 15: Images & cleanup tabs, compose wizards, palette, engine wait screen

**Files:**
- Create: `internal/tui/dockerui/images.go`, `cleanup.go`, `wizards.go`, `palette.go`
- Modify: `panel.go`, `internal/cli/docker.go` (TUI path uses wait screen while `EnsureRunning`)
- Test: `internal/tui/dockerui/images_test.go`, `cleanup_test.go`, `wizards_test.go`, `palette_test.go`

**Interfaces:**
- Consumes: Tasks 7, 8, 12, 13.
- Behaviour:
  - **Imágenes tab**: table (repo:tag, size, created, in-use count), `D` remove with Confirm (Danger), `p` pull prompt (huh input) streaming progress into status line.
  - **Limpieza tab**: shows `BuildCleanPlan(default)` totals per category; `enter` opens cleanup wizard (huh): multi-select categories (default = safe set), optional named-volume multi-select (each listed with size, none preselected), summary screen "Se borrará: … Total ~X", final confirm (Danger). Named volumes, if any selected, get a separate confirmation step. Then `ExecuteCleanPlan`, status "✓ Liberados X".
  - **Compose**: on a project header `u` opens up-wizard (confirm `--build`? yes/no, "¿Seguir logs al terminar?") → `tea.ExecProcess(Runner.Command(ctx, p.WorkingDir, ComposeArgs(p, up, opts)...))` so output is visible, then optionally opens logs; `d` down → Confirm (Danger) → run; `R` restart project; `b` build. Projects with State "down" appear under their name dimmed with "(bajado)" and only offer `u`. After any compose action call `Compose.Remember`.
  - **Palette** (`/`): items built from current state: for each container "Ver logs X", "Reiniciar X", "Detener/Iniciar X", "Abrir shell en X", "Inspeccionar X"; for each project "Levantar P", "Bajar P"; globals "Limpieza", "Ir a imágenes". Selecting dispatches the same code path as the key.
  - **Wait screen**: when `devutils docker` runs on a TTY and the engine is down, show `WaitScreen` with live progress messages from `EngineController.Progress` until ready, then switch to the panel; on failure show the Spanish error and the hint, `q` exits with code 1.
- [ ] **Step 1: Write failing tests**: `TestImagesTab_RemoveConfirm`, `TestCleanupWizard_DefaultSelectionSafe` (wizard's initial category selection equals safe set, no named volumes preselected), `TestCleanupWizard_NamedVolumeNeedsSecondConfirm`, `TestComposeDownProject_ShownAndOnlyUp` (down project row hints include `u` but not `d`), `TestPalette_DispatchRestart` (select "Reiniciar nexus_soft-api-1" → Confirm modal opens for that container), `TestWaitScreen_ThenPanel` (progress msgs then ready msg → model is panel).
- [ ] **Step 2:** FAIL → **Step 3:** implement (huh `*Form` embedded: forward msgs, type-assert `Update` result back to `*huh.Form`, check `form.State == huh.StateCompleted`) → **Step 4:** PASS.
- [ ] **Step 5:** Commit `feat: images and cleanup tabs, compose wizards, palette, engine wait screen`.

### Task 16: Root menu, README, cross-compile and end-to-end verification

**Files:**
- Create: `internal/tui/menu.go`, `README.md`, `Makefile`
- Modify: `internal/cli/root.go`
- Test: `internal/tui/menu_test.go`

**Interfaces:**
- Produces: `tui.NewMenu(items []MenuItem) Menu`; `MenuItem{Title, Desc string; Enabled bool; ID string}`; returns selected ID on enter.
- Behaviour: `devutils` with TTY opens the menu: "Docker" (enabled), "Markdown → HTML", "Generador de tests", "Monitor de rendimiento", "Analizador de logs" (disabled, label "próximamente"; selecting shows a status note). Choosing Docker runs the same flow as `devutils docker`. Without TTY, `devutils` prints help.
- README (Spanish): install (`go install github.com/bmunoz-dev/devutils/cmd/devutils@latest` or `make build`), Windows build, first run, the Docker Desktop note ("desactiva *Open Docker Dashboard when Docker Desktop starts* en Settings → General para que el autoarranque no abra la ventana"), command reference, config example, keys cheat-sheet.
- Makefile: `build`, `build-windows` (`GOOS=windows GOARCH=amd64 go build -o dist/devutils.exe ./cmd/devutils`), `test`, `test-integration`, `lint` (`go vet ./...` + `staticcheck ./...` via `go run honnef.co/go/tools/cmd/staticcheck@latest`).
- [ ] **Step 1: Write failing tests**: `TestMenu_DisabledItemsNotSelectable`, `TestMenu_EnterOnDockerReturnsID`.
- [ ] **Step 2:** FAIL → **Step 3:** implement → **Step 4:** PASS.
- [ ] **Step 5: Verify end to end** (spec "Verificación"):
  - `make lint test build build-windows` → all succeed.
  - With Docker Desktop stopped: `./devutils docker ps` → stderr shows autostart progress, then table; `./devutils docker engine stop` → stopped.
  - `./devutils docker ps --json | jq length` → number.
  - `./devutils docker clean --dry-run` → plan, no deletions.
  - `make test-integration` with Docker running → PASS.
  - Bring up one real project (e.g. `./devutils docker compose up nexus_soft` if it has been seen, or `compose add ~/personal/nexus_soft` first) and in `./devutils docker`: graphs move, `l` logs, `s` shell and back, `r` restart with confirm.
  - Windows check (step 5 of the spec) is bmunoz's, on his PC with `dist/devutils.exe`; list it in the final report as pending.
- [ ] **Step 6:** Commit `feat: root menu, README and build tooling`.
