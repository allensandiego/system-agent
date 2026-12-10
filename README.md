# System Agent

A lightweight Go REST service that exposes system metrics (CPU, Memory) and executes remote power commands (Shutdown, Reboot) across **Windows**, **Linux**, and **macOS**. Designed as a drop-in integration for **Home Assistant** and REST clients.

## Features
- **Cross-Platform Single Binary:** Native executables for Windows, Linux, and macOS with zero runtime dependencies.
- **System Monitoring:** Real-time CPU and Memory statistics via `GET /api/v1/system`.
- **Remote Power Control:** Trigger OS-native shutdown (`POST /api/v1/shutdown`) and reboot (`POST /api/v1/reboot`).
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

### Windows 11
- Place `system-agent-windows-amd64.exe` in a folder and add a shortcut to `shell:startup`, or create a Windows Task Scheduler task to run at logon/startup.
- If you want to keep your existing `8080` client config without changing Home Assistant, either pass `--port 8080` or place an `application.properties` file in the same directory with `server.port=8080`.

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
1. **CLI flags:** `--port 8765`, `--host 0.0.0.0`, `--context-path /api/v1`, `--key-file authorizedKey.txt`, `--config application.properties`
2. **Environment variables:** `SERVER_PORT` (or `PORT`), `SERVER_ADDRESS`, `SERVER_SERVLET_CONTEXT_PATH`
3. **`application.properties`** in the working directory:
   ```properties
   server.port=8765
   server.servlet.context-path=/api/v1
   ```
4. **Built-in defaults:** `0.0.0.0:8765`, context path `/api/v1`

---

## Home Assistant Integration

On first run, `system-agent` generates `authorizedKey.txt` in the working directory. Copy that key into your `X-API-KEY` header.

### 1. REST Sensor (Monitoring)
```yaml
sensor:
  - platform: rest
    name: "Desktop CPU Usage"
    resource: http://<PC_IP>:8765/api/v1/system?memoryUnit=gb
    headers:
      X-API-KEY: your_api_key_here
    value_template: "{{ value_json.processor.cpuLoad | round(1) }}"
    unit_of_measurement: "%"
```

### 2. REST Command (Control)
```yaml
rest_command:
  shutdown_desktop:
    url: "http://<PC_IP>:8765/api/v1/shutdown"
    method: POST
    headers:
      X-API-KEY: your_api_key_here
  reboot_desktop:
    url: "http://<PC_IP>:8765/api/v1/reboot"
    method: POST
    headers:
      X-API-KEY: your_api_key_here
```
