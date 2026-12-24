# System Agent

A lightweight Go REST service that exposes system metrics (CPU, Memory) and executes remote power commands (Shutdown, Reboot) across **Windows**, **Linux**, and **macOS**. Designed as a drop-in integration for **Home Assistant** and REST clients.

## Features
- **Cross-Platform Single Binary:** Native executables for Windows, Linux, and macOS with zero runtime dependencies.
- **System Monitoring:** Real-time CPU and Memory statistics via `GET /api/v1/system`.
- **Remote Power Control:** Trigger OS-native shutdown (`POST /api/v1/shutdown`) and reboot (`POST /api/v1/reboot`).
- **Command & Script Execution:** Run applications, commands, or inline scripts synchronously or in the background (`POST /api/v1/run`) with an optional command allowlist.
- **Process Management:** List running processes (`GET /api/v1/processes`) and terminate processes by PID (`POST /api/v1/processes/{pid}/terminate`).
- **API Key Security:** Protected by `X-API-KEY` header authentication with constant-time comparison and auto-generated `authorizedKey.txt`.
- **Flexible Configuration:** Defaults to port `8765`, with overrides via `--port`, `PORT` / `SERVER_PORT`, or an `application.properties` file.

---

## Installation

### Recommended: GitHub Releases
Download the pre-compiled binary for your OS from the [Releases](https://github.com/allensandiego/system-agent/releases) page:
- Windows: `system-agent-windows-amd64.exe` (or `arm64`)
- Linux: `system-agent-linux-amd64` (or `arm64`)
- macOS: `system-agent-darwin-arm64` (or `amd64`)

Run it directly:
```bash
# Windows
.\system-agent-windows-amd64.exe

# Linux / macOS
chmod +x system-agent-linux-amd64
./system-agent-linux-amd64
```

### Build from Source (Go 1.22+)
```bash
git clone https://github.com/allensandiego/system-agent.git
cd system-agent
go build -o system-agent ./cmd/system-agent
```

Cross-compile for another OS:
```bash
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o system-agent-windows-amd64.exe ./cmd/system-agent
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o system-agent-linux-amd64 ./cmd/system-agent
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -o system-agent-darwin-arm64 ./cmd/system-agent
```

---

## Running in the Background

### Windows 10 / 11 (Clone, Build & Run at Startup)

1. **Prerequisites:** Install [Git for Windows](https://git-scm.com/download/win) and [Go](https://go.dev/dl/).

2. **Clone and build** into `C:\system-agent` (PowerShell):
   ```powershell
   git clone https://github.com/allensandiego/system-agent.git
   cd system-agent
   New-Item -ItemType Directory -Force -Path C:\system-agent | Out-Null
   # -H=windowsgui hides the console window when running in the background
   go build -ldflags="-H=windowsgui" -o C:\system-agent\system-agent.exe ./cmd/system-agent
   ```
   *(Omit `-ldflags="-H=windowsgui"` if you want a visible console window for debugging.)*

3. **Allow through Windows Firewall (if needed for Home Assistant on another device):**
   Run in an elevated PowerShell:
   ```powershell
   New-NetFirewallRule -DisplayName "System Agent" -Direction Inbound -Protocol TCP -LocalPort 8765 -Action Allow
   ```
   *(If you want to keep an existing `8080` client config, pass `--port 8080` or create `C:\system-agent\application.properties` with `server.port=8080`, and open port `8080` instead.)*

4. **Run in the background at Windows startup:**

   **Option A: Task Scheduler (Recommended — starts at boot before login)**
   Run in an **Administrator PowerShell**:
   ```powershell
   $action = New-ScheduledTaskAction -Execute "C:\system-agent\system-agent.exe" -WorkingDirectory "C:\system-agent"
   $trigger = New-ScheduledTaskTrigger -AtStartup
   $principal = New-ScheduledTaskPrincipal -UserId "SYSTEM" -LogonType ServiceAccount -RunLevel Highest
   Register-ScheduledTask -TaskName "SystemAgent" -Action $action -Trigger $trigger -Principal $principal -Description "System Agent REST Service"
   Start-ScheduledTask -TaskName "SystemAgent"
   ```

   **Option B: Startup Folder (runs at user logon, no admin required)**
   - Press `Win + R`, type `shell:startup`, and press **Enter**.
   - Create a shortcut to `C:\system-agent\system-agent.exe` and set **Start in** to `C:\system-agent`.

5. **Get your API key:**
   Once started, `C:\system-agent\authorizedKey.txt` is generated automatically. Use its contents for the `X-API-KEY` header in Home Assistant.

### Linux (`systemd`)
Create `/etc/systemd/system/system-agent.service`:
```ini
[Unit]
Description=System Agent REST Service
After=network.target

[Service]
WorkingDirectory=/opt/system-agent
ExecStart=/opt/system-agent/system-agent
Restart=always
RestartSec=10

[Install]
WantedBy=multi-user.target
```
> **Note:** On Linux and macOS, `shutdown` and `reboot` commands typically require root privileges (running as a `systemd` / `launchd` service or configuring passwordless `sudo`).

---

## Configuration

Configuration precedence (highest to lowest):
1. **CLI flags:** `--port 8765`, `--host 0.0.0.0`, `--context-path /api/v1`, `--key-file authorizedKey.txt`, `--config application.properties`, `--allowed-commands` (comma-separated allowlist; empty allows all commands)
2. **Environment variables:** `SERVER_PORT` (or `PORT`), `SERVER_ADDRESS`, `SERVER_SERVLET_CONTEXT_PATH`, `AGENT_ALLOWED_COMMANDS`
3. **`application.properties`** in the working directory:
   ```properties
   server.port=8765
   server.servlet.context-path=/api/v1
   # Optional: restrict POST /run to specific commands/executables (executable paths only, no quotes or args)
   # agent.allowed-commands=python3,notepad.exe,C:\Program Files (x86)\cloudflared\cloudflared.exe

   # Optional: managed apps exposed at /api/v1/apps (command is automatically allowed for POST /run)
   # agent.apps.cloudflared.name=Cloudflared
   # agent.apps.cloudflared.command=C:\Program Files (x86)\cloudflared\cloudflared.exe
   # agent.apps.cloudflared.args=tunnel,run,--token-file,C:\ProgramData\cloudflared\token
   # agent.apps.cloudflared.match=cloudflared.exe
   ```
   Supported fields per app: `name`, `command`, `args` (comma-separated), `working-dir` (optional; defaults to the command's directory when absolute), and `match` (optional process/cmdline match string; defaults to the command filename).
4. **Built-in Web UI:** Open `http://<PC_IP>:8765/` (or `/ui`) and enter your API key from `authorizedKey.txt` to add/edit/delete managed apps and allowed commands. Saving calls `PUT /api/v1/config`, rewrites `application.properties`, and reloads immediately without a restart.
5. **Built-in defaults:** `0.0.0.0:8765`, context path `/api/v1`

---

## Home Assistant Integration

On first run, `system-agent` generates `authorizedKey.txt` in the working directory. Copy that key into your Home Assistant `secrets.yaml` (recommended) or directly into your `X-API-KEY` header:

```yaml
# secrets.yaml
desktop_agent_api_key: "your_api_key_here"
```

Add the following to your Home Assistant `configuration.yaml`, then reload YAML configuration (**Developer Tools → YAML**) or restart Home Assistant.

### 1. REST Sensors (Monitoring)
Using the `rest` integration lets Home Assistant fetch all metrics in a **single** HTTP request per `scan_interval` instead of polling once per sensor:

```yaml
rest:
  - resource: http://<PC_IP>:8765/api/v1/system?memoryUnit=gb
    scan_interval: 30
    headers:
      X-API-KEY: !secret desktop_agent_api_key
    sensor:
      - name: "Desktop CPU Usage"
        value_template: "{{ value_json.processor.cpuLoad | round(1) }}"
        unit_of_measurement: "%"
        state_class: measurement
        icon: mdi:cpu-64-bit
      - name: "Desktop CPU Temperature"
        value_template: "{{ value_json.processor.temp | round(1) }}"
        unit_of_measurement: "°C"
        device_class: temperature
        state_class: measurement
      - name: "Desktop Memory Used"
        value_template: "{{ value_json.memory.used | round(2) }}"
        unit_of_measurement: "GB"
        device_class: data_size
        state_class: measurement
      - name: "Desktop Memory Available"
        value_template: "{{ value_json.memory.available | round(2) }}"
        unit_of_measurement: "GB"
        device_class: data_size
        state_class: measurement
      - name: "Desktop Memory Total"
        value_template: "{{ value_json.memory.total | round(2) }}"
        unit_of_measurement: "GB"
        device_class: data_size
```

### 2. REST Commands (Power & Script Control)
```yaml
rest_command:
  shutdown_desktop:
    url: "http://<PC_IP>:8765/api/v1/shutdown"
    method: POST
    headers:
      X-API-KEY: !secret desktop_agent_api_key
  reboot_desktop:
    url: "http://<PC_IP>:8765/api/v1/reboot"
    method: POST
    headers:
      X-API-KEY: !secret desktop_agent_api_key
  run_desktop_script:
    url: "http://<PC_IP>:8765/api/v1/run"
    method: POST
    headers:
      X-API-KEY: !secret desktop_agent_api_key
      Content-Type: "application/json"
    payload: '{"command": "{{ command }}", "background": true}'
```

### 3. Power Switch (Optional, with Wake-on-LAN)
Pair `wake_on_lan` with `rest_command.shutdown_desktop` to get a single on/off switch in your dashboard:

```yaml
wake_on_lan:

switch:
  - platform: wake_on_lan
    name: "Desktop"
    mac: "AA:BB:CC:DD:EE:FF"
    host: "<PC_IP>"
    turn_off:
      action: rest_command.shutdown_desktop
```

---

## API Reference

All endpoints require the `X-API-KEY` header.

### Run Application or Script (`POST /api/v1/run`)

Run a command synchronously (returns `200 OK` with `stdout`, `stderr`, `exitCode`, `durationMs`, `pid`):
```bash
curl -X POST http://<PC_IP>:8765/api/v1/run \
  -H "X-API-KEY: your_api_key_here" \
  -H "Content-Type: application/json" \
  -d '{"command":"python3","args":["script.py"],"timeoutSeconds":30}'
```

Run an inline script or launch an application in the background (returns `202 Accepted` with `pid`):
```bash
curl -X POST http://<PC_IP>:8765/api/v1/run \
  -H "X-API-KEY: your_api_key_here" \
  -H "Content-Type: application/json" \
  -d '{"command":"notepad.exe","background":true}'
```

Inline scripts use `script` (and optional `shell`, e.g., `sh`, `bash`, `cmd`, `powershell`, `pwsh`):
```json
{
  "script": "echo hello from server",
  "shell": "bash"
}
```

### List Processes (`GET /api/v1/processes`)

List running processes, optionally filtered by name:
```bash
curl "http://<PC_IP>:8765/api/v1/processes?name=python" \
  -H "X-API-KEY: your_api_key_here"
```

### Terminate a Process (`POST /api/v1/processes/{pid}/terminate`)

Gracefully terminate (`SIGTERM` on Linux/macOS, `taskkill /PID` on Windows) or force-kill (`force: true` / `?force=true`):
```bash
curl -X POST http://<PC_IP>:8765/api/v1/processes/12345/terminate \
  -H "X-API-KEY: your_api_key_here" \
  -H "Content-Type: application/json" \
  -d '{"force":false}'
```


---

## Endpoint Responses

The responses below were captured from a live build of the service on Windows (`curl` against a local instance). Values are examples from that run. Every `/api/v1` response is `Content-Type: application/json` unless noted. Errors use `{"error": "<message>"}`, except where marked otherwise.

> **Not captured:** `POST /shutdown` and `POST /reboot` were deliberately **not executed** because they would power off the host. Per the handler code they return an empty `200 OK` on success and an empty `500` on failure.

### Authentication errors (all `/api/v1` routes)

Missing or wrong `X-API-KEY`:
```
HTTP/1.1 401 Unauthorized
{"error":"Invalid authorization key."}
```

### `GET /api/v1/system`

Optional query: `memoryUnit=gb` returns memory in GiB; the default is bytes. `gpus` is only present when `nvidia-smi` is available.

Default (bytes):
```json
{
  "processor": {"name": "", "family": "", "model": "", "vendor": "", "cpuLoad": 12, "temp": 0},
  "memory": {"available": 7533064192, "total": 34278346752, "used": 26745282560},
  "gpus": [
    {"index": 0, "name": "NVIDIA GeForce RTX 5060 Ti", "temp": 47.7, "utilization": 1,
     "memoryUsed": 16039018496, "memoryAvailable": 1064304640, "memoryTotal": 17103323136},
    {"index": 1, "name": "NVIDIA GeForce RTX 3060", "temp": 78.91, "utilization": 100,
     "memoryUsed": 12659458048, "memoryAvailable": 225443840, "memoryTotal": 12884901888}
  ]
}
```

`?memoryUnit=gb` (GPU and system memory both in GiB):
```json
{
  "processor": {"name": "", "family": "", "model": "", "vendor": "", "cpuLoad": 28.41726618705036, "temp": 0},
  "memory": {"available": 7.002376556396484, "total": 31.924198150634766, "used": 24.92182159423828},
  "gpus": [
    {"index": 0, "name": "NVIDIA GeForce RTX 5060 Ti", "temp": 47.67, "utilization": 1,
     "memoryUsed": 14.9375, "memoryAvailable": 0.9912109375, "memoryTotal": 15.9287109375}
  ]
}
```

GPU fields: `memoryUsed` is allocated VRAM, `memoryAvailable` is `memoryTotal - memoryUsed`, `utilization` is a percentage, `temp` is in °C. `processor.name`/`family`/`model`/`vendor` came back empty on the test machine.

### `POST /api/v1/run`

| Case | Status | Body |
|---|---|---|
| Foreground command `{"command":"cmd.exe","args":["/c","echo hello"]}` | `200` | `{"pid":15648,"background":false,"exitCode":0,"stdout":"hello\r\n","durationMs":24}` |
| Inline script `{"script":"echo hi","shell":"cmd"}` | `200` | `{"pid":43436,"background":false,"exitCode":0,"stdout":"hi\r\n","durationMs":37}` |
| Background `{"command":"ping.exe","args":["-n","40","127.0.0.1"],"background":true}` | `202` | `{"pid":42612,"background":true}` |
| Body is not JSON | `400` | `{"error":"invalid JSON request body"}` |
| Body `{}` | `400` | `{"error":"invalid command request: either command or script is required"}` |

Other statuses defined in code but not triggered in this run: `403` (command not in the allowlist) and `413` (body over 1 MiB).

### `GET /api/v1/processes`

Optional query `name=` filters by process name.
```json
{"processes":[{"pid":42612,"name":"PING.EXE","cmdline":"ping.exe -n 40 127.0.0.1"}]}
```
No matches: `{"processes":[]}`.

### `POST /api/v1/processes/{pid}/terminate`

| Case | Status | Body |
|---|---|---|
| `?force=true` on a running process | `200` | `{"pid":43736,"terminated":true,"force":true}` |
| Graceful (no force) on a background console process (Windows) | `500` | `{"error":"failed to terminate process"}` |
| Unknown pid | `404` | `{"error":"process not found"}` |
| Non-numeric pid (`abc`) | `400` | `{"error":"invalid pid: must be a positive integer"}` |
| The agent's own pid | `400` | `{"error":"cannot terminate self process"}` |

### Apps

Apps are defined in `application.properties` (`agent.apps.<id>.*`) or via `PUT /config`.

`GET /api/v1/apps` (sorted by `id`):
```json
{"apps":[{"id":"pingdemo","name":"Ping Demo","running":false,"pids":[]}]}
```

`GET /api/v1/apps/{id}`:
```json
{"id":"pingdemo","name":"Ping Demo","running":true,"pids":[42028,42612]}
```
`running` and `pids` come from matching `match` (or the command's file name) against running process names and command lines.

`POST /api/v1/apps/{id}/start` → `202`:
```json
{"id":"pingdemo","pid":42028,"started":true}
```

`POST /api/v1/apps/{id}/stop` → `200`:
```json
{"id":"pingdemo","stopped":true,"stoppedPids":[42028,42612]}
```

Unknown id on any of the above: `404` `{"error":"app not found"}`.

### Config: `GET` / `PUT /api/v1/config`

`GET` and a successful `PUT` both return `200`:
```json
{
  "configFile": "C:\\path\\to\\application.properties",
  "allowedCommands": [],
  "apps": {
    "pingdemo": {"id": "pingdemo", "name": "Ping Demo", "command": "ping.exe",
                 "args": ["-n", "40", "127.0.0.1"], "match": "ping.exe"}
  }
}
```

`PUT` body (replaces the allowlist and app list, and rewrites `application.properties`):
```json
{"allowedCommands":[],"apps":{"pingdemo":{"id":"pingdemo","name":"Ping Demo","command":"ping.exe","args":["-n","40","127.0.0.1"],"match":"ping.exe"}}}
```
Invalid JSON: `400` `{"error":"invalid JSON request body"}`.

### Web UI

`GET /` and `GET /ui` return `200` with `Content-Type: text/html; charset=utf-8` (the embedded page, ~16 KB). Enter the API key from `authorizedKey.txt` to manage:
- **Allowed Commands:** enter executable paths only (no quotes or arguments).
- **Managed Apps:** set `name`, `command` (no quotes), comma-separated `args`, optional `working-dir`, and optional `match`. Adding a managed app also allows its `command` for `POST /api/v1/run`.

Changes saved in the UI call `PUT /api/v1/config`, persist to `application.properties`, and apply live without restarting.
