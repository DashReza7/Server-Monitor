# InfMonitor

A self-hosted monitoring dashboard for small Windows Server and Linux fleets. The central service and agent are native Go executables. The React interface is embedded in the server. SQLite is embedded: no database server, Docker, or production Node.js process is required.

## Implemented

- Fleet inventory, tags, status filtering, and per-server views.
- CPU/per-core utilization, RAM, swap/pagefile, disk capacity and throughput, network interfaces and traffic.
- Linux systemd and Windows service status, named-process checks, HTTP, TCP, and DNS probes.
- Selected Caddy metrics and Xray inbound traffic counters through the installed Xray CLI.
- Historical resource charts, disk history, and check duration/success history.
- Disk-growth forecasting to 90% capacity, with cleanup/resize detection and insufficient-data states.
- Administrator, operator, and viewer accounts; invitation links; TOTP two-factor authentication; administrative audit history.
- Single-use enrollment, per-agent credentials and revocation, duplicate protection, and bounded offline buffering.
- NSSM-managed Windows services and Linux systemd installation scripts, consistent SQLite backups, and retention cleanup.

Alerts, email/Telegram notifications, Docker integration, remote commands, and automatic remediation are deliberately excluded. Network probes are HTTP/TCP/DNS; ICMP packet-loss measurement is not implemented. Service integrations expose selected counters, not full application logs or request tracing.

## Build

Requires Go matching `go.mod` (currently 1.26+) and Node.js 24+ for development. Dependencies are pinned by `go.sum` and `web/package-lock.json`.

PowerShell:

```powershell
.\scripts\build.ps1 -AllPlatforms
```

Linux:

```bash
bash scripts/build.sh
```

Outputs: `bin/windows-amd64/`, `bin/linux-amd64/`, and `bin/linux-arm64/`. Each contains `infmonitor` and `infmonitor-agent` (with `.exe` on Windows). Pure-Go SQLite enables builds without a C compiler.

The frontend must be built before compiling the server. Run `npm ci` and `npm run build` inside `web` when building manually.

## Start the central server

First startup requires an email and an initial password of 12–72 bytes. There is no built-in account or default password. The password environment variable is only needed for initial setup; it is ignored once accounts exist.

PowerShell, from a directory containing the Windows binaries:

```powershell
$secret = Read-Host 'Initial administrator password' -AsSecureString
$env:INFMONITOR_ADMIN_PASSWORD = [System.Net.NetworkCredential]::new('', $secret).Password
.\infmonitor.exe --init-only --data .\data\infmonitor.db --admin-email you@example.com
Remove-Item Env:INFMONITOR_ADMIN_PASSWORD
.\infmonitor.exe --data .\data\infmonitor.db --listen 127.0.0.1:8080 --public-url http://localhost:8080
```

Linux:

```bash
chmod +x ./infmonitor ./infmonitor-agent
read -rs -p 'Initial administrator password: ' INFMONITOR_ADMIN_PASSWORD; echo
export INFMONITOR_ADMIN_PASSWORD
./infmonitor --init-only --data ./data/infmonitor.db --admin-email you@example.com
unset INFMONITOR_ADMIN_PASSWORD
./infmonitor --data ./data/infmonitor.db --listen 127.0.0.1:8080 --public-url http://localhost:8080
```

Open `http://localhost:8080`. For deployment, use the exact HTTPS origin as `--public-url` so origin checks and secure cookies work correctly. Do not expose port 8080 publicly. Use local storage for the SQLite database, not an SMB/NFS share. Run one central application instance per database.

## Set up the central server on Debian

Run these steps as root (`su -`, or prefix the commands with `sudo`). The release archive contains ready-to-run executables; Go and Node.js are not needed on the server. Use the `linux-arm64` archive if `uname -m` prints `aarch64`.

1. Point the dashboard's DNS name at the Debian server, and allow inbound TCP ports 80 and 443.
2. Copy the archive to the server, for example `scp releases/infmonitor-0.1.0-linux-amd64.zip you@server:/tmp/`.
3. Unpack it and run the installer. It asks for the HTTPS origin, then for the administrator's email and password:

   ```bash
   apt update && apt install -y unzip caddy
   mkdir -p /opt/infmonitor && cd /opt/infmonitor
   unzip /tmp/infmonitor-0.1.0-linux-amd64.zip
   bash scripts/install-linux.sh server
   ```

   If port 8080 is taken, run `INFMONITOR_PORT=8081 bash scripts/install-linux.sh server` instead.
4. Add the site block that the installer prints to `/etc/caddy/Caddyfile`, then run `caddy validate --config /etc/caddy/Caddyfile && systemctl reload caddy`. Caddy obtains the HTTPS certificate by itself.
5. Open the dashboard's HTTPS address and sign in.

To keep the data of an earlier installation, including a Windows one, put a backup of its database in place **before** running the installer: `install -D -m 0600 backup.db /var/lib/infmonitor/infmonitor.db`. The installer then keeps its accounts and does not ask for a new administrator, and enrolled agents reconnect by themselves if the public address is unchanged.

### Reconnect agents after losing the central database

A new database does not know the old agents, so it rejects them (`agent credential rejected` in the agent log). Create a new token with **Add server** for each one. These commands replace only the credential and keep the configured checks.

Linux, as root (needs `jq`: `apt install -y jq`):

```bash
(
set -e
cd /var/lib/infmonitor
read -rs -p 'Enrollment token: ' INFMONITOR_ENROLLMENT_TOKEN; echo
export INFMONITOR_ENROLLMENT_TOKEN
infmonitor-agent enroll --server https://monitor.example.com --config /root/agent.new.json
jq -s '.[0] + (.[1] | {serverURL, credential, serverID})' agent.json /root/agent.new.json > /root/agent.merged.json
install -o infmonitor -g infmonitor -m 0600 /root/agent.merged.json agent.json
rm /root/agent.new.json /root/agent.merged.json
systemctl restart infmonitor-agent
)
```

Windows, in elevated PowerShell:

```powershell
& {
    $ErrorActionPreference = 'Stop'
    $data = "$env:ProgramData\InfMonitor"
    $secret = Read-Host 'Enrollment token' -AsSecureString
    $env:INFMONITOR_ENROLLMENT_TOKEN = [System.Net.NetworkCredential]::new('', $secret).Password
    & "$env:ProgramFiles\InfMonitor\infmonitor-agent.exe" enroll --server https://monitor.example.com --config "$data\agent.new.json"
    $failed = $LASTEXITCODE -ne 0
    Remove-Item Env:INFMONITOR_ENROLLMENT_TOKEN
    if ($failed) { throw 'Enrollment failed. The existing configuration was not changed.' }
    $old = [IO.File]::ReadAllText("$data\agent.json") | ConvertFrom-Json
    $new = [IO.File]::ReadAllText("$data\agent.new.json") | ConvertFrom-Json
    $old.serverURL = $new.serverURL; $old.credential = $new.credential; $old.serverID = $new.serverID
    [IO.File]::WriteAllText("$data\agent.json", ($old | ConvertTo-Json -Depth 5))
    Remove-Item "$data\agent.new.json"
    Restart-Service InfMonitorAgent
}
```

## Host behind your existing Caddy

Add the block in `deploy/Caddyfile.example` to the existing Caddyfile, replacing the domain. Keep your other sites. The central service must use the same HTTPS origin:

```text
infmonitor --listen 127.0.0.1:8080 --public-url https://monitor.example.com --data /path/to/infmonitor.db
```

Validate your full Caddyfile with `caddy validate --config /path/to/Caddyfile`, then reload through your existing Caddy service workflow. Point the DNS name at the host and allow Caddy's public HTTPS traffic. Agent connections use outbound HTTPS and do not need inbound monitoring ports.

### Sign-in says “Request origin is not permitted”

This is an origin-configuration mismatch, checked before the password. The browser's origin (scheme, hostname, and port) must match the running server's `--public-url`. The default is `http://localhost:8080`; it will reject login through a domain, an IP address, `127.0.0.1`, or a different port.

For a dashboard opened at `https://monitor.example.com`, the central process must start with `--public-url https://monitor.example.com`. Keep `--listen 127.0.0.1:8080` behind Caddy: this internal address is different from the public browser address. Do not put a path or trailing slash in `--public-url`. Alternatively, open the dashboard using the already-configured public origin.

If the process is installed as a service, change its service startup arguments, preserving its existing database and log paths, and restart that service. Updating a shell variable, creating `.env`, or changing a command in a different terminal does not update a running service. The startup log's `publicURL` field shows the value actually in effect. You do not need to recreate the database or reset the administrator password.

## Enroll an agent

1. Sign in as an administrator or operator and select **Add server**.
2. Give it a name and optional comma-separated tags.
3. Copy its token. It expires after 15 minutes and can be used once.
4. Place the matching native agent executable on the VPS and run enrollment.

Linux:

```bash
chmod +x ./infmonitor-agent
read -rs -p 'Enrollment token: ' INFMONITOR_ENROLLMENT_TOKEN; echo
export INFMONITOR_ENROLLMENT_TOKEN
./infmonitor-agent enroll --server https://monitor.example.com --config agent.json
unset INFMONITOR_ENROLLMENT_TOKEN
./infmonitor-agent run --config agent.json
```

PowerShell:

```powershell
$secret = Read-Host 'Enrollment token' -AsSecureString
$env:INFMONITOR_ENROLLMENT_TOKEN = [System.Net.NetworkCredential]::new('', $secret).Password
.\infmonitor-agent.exe enroll --server https://monitor.example.com --config agent.json
Remove-Item Env:INFMONITOR_ENROLLMENT_TOKEN
.\infmonitor-agent.exe run --config agent.json
```

Enrollment creates `agent.json`. It refuses to overwrite an existing configuration. Protect this file: it contains a credential that can upload metrics for this server. Only localhost development permits unencrypted HTTP.

### Connect an agent through a proxy

If an agent cannot reach the center directly, it can use an HTTP or SOCKS5 proxy, such as a local Xray inbound. Test the proxy first: `curl -x socks5h://127.0.0.1:10808 https://monitor.example.com/api/health`.

- New agent: add `--proxy socks5://127.0.0.1:10808` to the `enroll` command. It is saved in the configuration.
- Enrolled agent: add `"proxyURL": "socks5://127.0.0.1:10808"` next to `serverURL` in `agent.json`, then restart the agent. When reconnecting it with a new token, also pass `--proxy` to `enroll`.

Supported schemes are `http://`, `https://`, `socks5://`, and `socks5h://`, with an optional `user:password@`. The port is required. The proxy resolves the center's host name. Only traffic to the center uses `proxyURL`; checks do not. HTTPS certificates are still verified through the proxy.

## Run as a native service

Copy the appropriate executable and the `scripts` directory to an installation directory. Run the installer from that directory. The scripts install persistent services; review them before running on a production host.

Linux with systemd:

```bash
sudo bash scripts/install-linux.sh server
# For an agent, enroll first so ./agent.json exists:
sudo bash scripts/install-linux.sh agent
```

The server installer prompts for the HTTPS origin and, unless a database with accounts already exists, the initial administrator. Services use the `infmonitor` system account, data in `/var/lib/infmonitor`, and executables in `/usr/local/bin`. Logs are available through `journalctl -u infmonitor` and `journalctl -u infmonitor-agent`.

Windows uses [NSSM](https://www.nssm.cc/download) to manage both components. For Windows Server 2016 and newer, use **2.24-101 or a newer build**, as advised on NSSM's download page; the older 2.24 release has a console-related startup issue on modern Windows. Extract its Windows x64 executable to a **permanent, administrator-controlled directory**, for example `C:\Tools\nssm\win64\nssm.exe`. NSSM is a separate prerequisite and is not bundled or downloaded by the installer. Do not move or delete it after installation: Windows runs the service through that executable. LocalService needs read/execute access to this directory and the application executables.

From the extracted InfMonitor Windows release, in an elevated PowerShell:

```powershell
.\scripts\install-windows.ps1 -Component server -NssmPath C:\Tools\nssm\win64\nssm.exe -PublicUrl https://monitor.example.com -AdminEmail you@example.com
# For an agent, enroll first so .\agent.json exists:
.\scripts\install-windows.ps1 -Component agent -NssmPath C:\Tools\nssm\win64\nssm.exe
```

You can omit `-NssmPath` if `nssm.exe` is on PATH. Services are named `InfMonitor` and `InfMonitorAgent`. They start automatically and run as `LocalService`, with executables under `%ProgramFiles%\InfMonitor` and restricted data under `%ProgramData%\InfMonitor`. Use `-InstallDirectory` and `-DataDirectory` to customize those locations. NSSM restarts a stopped/crashed application after a 30-second delay; an explicit service stop keeps it stopped. Graceful shutdown gets 15 seconds before fallback termination. Application logs (`server.log` and `agent.log`) rotate at 5 MiB, keeping three old files. No machine-wide execution policy is changed by the installer.

### Windows settings and service management

In elevated PowerShell (adjust the NSSM path if needed):

```powershell
$nssm = 'C:\Tools\nssm\win64\nssm.exe'
& $nssm edit InfMonitor
# Save your changes in the editor, then restart:
& $nssm restart InfMonitor
& $nssm status InfMonitor
Get-Content "$env:ProgramData\InfMonitor\server.log" -Tail 50
```

In NSSM's **Application** tab, **Arguments** contains the central server settings: `--data`, `--listen`, `--public-url`, and `--log-file`. Keep the existing flags when editing. Set `--public-url` to the exact HTTPS origin you use in your browser, without a trailing slash, to avoid `Request origin is not permitted`. Keep `--listen 127.0.0.1:8080` when Caddy is on the same host. There is no `.env` file. The agent's monitoring settings remain in `%ProgramData%\InfMonitor\agent.json`; edit that file and restart `InfMonitorAgent`. Replace the service name above to manage the agent. See [NSSM's usage reference](https://nssm.cc/usage) for the editor options.

For an existing NSSM installation, use the editor to change settings. For an application upgrade, back up the database, stop the affected service with `& $nssm stop InfMonitor`, replace its InfMonitor executable, and start it with `& $nssm start InfMonitor`. Preserve the data directory, agent configuration, and NSSM executable. Do not rerun the installer over an existing service.

### Migrating an existing Windows service

For an installation made with the previous direct Windows-service installer, first back up the database as described below. Record the existing paths and options with `Get-CimInstance Win32_Service -Filter "Name='InfMonitor'" | Select-Object -ExpandProperty PathName`. Then remove **only the service registration**, in elevated PowerShell:

```powershell
Stop-Service InfMonitor
sc.exe delete InfMonitor
if ($LASTEXITCODE -ne 0) { throw 'Service removal failed; do not continue installation.' }
```

Close Services/NSSM editor windows if Windows says the service is marked for deletion, and wait until `Get-Service InfMonitor -ErrorAction SilentlyContinue` returns no service. Run the new server installer with the same `-InstallDirectory`, `-DataDirectory`, and `-PublicUrl` as before. It reuses `infmonitor.db` and existing administrator accounts without prompting for a new password. Preserve the database and its WAL/SHM files together; do not delete or move them for this migration. If your previous service used a different database filename or extra custom flags, adapt the installer/settings before starting it (the installer uses `infmonitor.db` and binds to `127.0.0.1:8080`).

For the agent, follow the same steps with service name `InfMonitorAgent`, then run the agent installer with the original directories. An existing `agent.json` in the data directory is reused, so re-enrollment is unnecessary. After migration, verify sign-in and fresh agent metrics.

Some counters and individual services have additional OS access requirements. Grant only the required read permissions to the service identity. An unavailable collector or denied service check should be investigated through the dashboard and agent logs; do not default to running every agent as an administrator.

## Configure service and network checks

Edit the generated agent configuration; retain its credential and server ID. Copy relevant entries from `deploy/agent.example.json` into its `checks` array. Do not replace the generated credentials with the placeholders. Restart the agent after changing configuration.

| Kind | Target | Notes |
| --- | --- | --- |
| `service` | `caddy`, `xray`, `EventLog` | Uses systemd on Linux and the Service Control Manager on Windows. Use service names, not display names. |
| `process` | `caddy` or `caddy.exe` | Exact process name, case-insensitive. |
| `http` | `https://example.com/health` | 2xx/3xx accepted by default; optional `expectedStatus`. Verifies TLS certificates. |
| `tcp` | `example.com:443` | Measures connection establishment. |
| `dns` | `example.com` | Uses the agent's resolver. |
| `caddy` | `http://127.0.0.1:2019/metrics` | Enable Caddy metrics; keep its admin/metrics endpoint local. |
| `xray` | `127.0.0.1:10085` | Set `executable` to the local Xray binary; enable its StatsService and inbound traffic statistics. |

Xray collection invokes `xray api statsquery --server=... -pattern inbound>>> -reset=false`. No shell is used. It reads cumulative inbound counters without resetting them. Match configuration to your installed Xray version. Caddy metrics aggregate the selected counters across labels; they are not a per-site analytics view.

Check duration reflects the agent's perspective and, for services, includes the local status query. HTTP availability is different from a running service. Historical success percentages exclude periods with no samples and must not be interpreted as guaranteed uptime. Traffic totals can include loopback and virtual interfaces; inspect per-interface values for attribution.

## Retention and resource controls

- Default collection interval: 30 seconds; supported range: 10–60 seconds.
- Dashboard polls every 30 seconds while visible. Forecasts are cached for five minutes.
- Offline/stale status: 90 seconds without fresh contact/data.
- Raw resource, disk, and check records: 7 days.
- Minute resource summaries: 90 days; hourly summaries: 365 days.
- CPU summaries preserve average, minimum, maximum, and valid sample count. Other resource charts use averages.
- Cleanup runs in bounded batches every minute. SQLite reuses freed pages; the database file does not immediately shrink.
- Four SQLite connections, a 4 MiB page-cache budget per connection, and four concurrent ingestion slots.
- A 128 MiB Go runtime soft memory limit for the server and 64 MiB for the agent. These are garbage-collector targets, **not hard process-memory caps**.
- Agent offline buffer: at most 16 MiB or 2,000 samples, whichever limit is reached first. Oldest samples are discarded if full. Buffered samples older than seven days are discarded.
- Exponential retry backoff up to five minutes. An invalid/revoked credential stops the agent.

Disk forecasts require at least 24 hourly observations spanning 24 hours, except a disk already at the threshold. Resizes and large cleanups restart the observation window. Weak trends return an uncertain result; positive forecasts beyond a year are shown separately. Forecasts are estimates, not notifications.

## Back up and restore

Use the built-in SQLite snapshot command, rather than copying only the live `.db` file while WAL writes are active:

```text
infmonitor --data /path/to/infmonitor.db --backup /path/to/backups/infmonitor-2026-12-03.db
```

The output path must not already exist and its directory must exist. Keep an off-host copy: backups include accounts, TOTP secrets, agent credential hashes, and monitoring history. Protect them accordingly. A backup contains credential hashes, so enrolled agents can reconnect after restoration without exposing their plaintext credentials in the database.

To restore: stop the central service, preserve the old database and any matching `-wal`/`-shm` files together in a separate recovery directory, copy the snapshot into the configured database path, restore ownership/permissions, and start the service. Verify sign-in, server inventory, and new metrics. Never leave old WAL sidecars next to a restored database.

For upgrades: make a backup, stop the relevant service, replace only its executable, and restart it. Preserve the data directory and agent configuration. Database setup is idempotent; future schema migrations must be backed up before application updates. To roll back a schema-changing release, restore the matching pre-upgrade database as well as the executable.

## Development and validation

```text
go test ./... -count=1 -v
go vet ./...
```

Tests cover enrollment and revocation, authorization, cross-origin protection, TOTP verification, forecast resets, replay/deduplication, weighted rollups, retention, snapshot restoration, offline buffering, connectivity checks, and concurrent ingestion from twenty simulated agents. CI is configured for Windows and Linux.

For frontend development, start the backend with `--public-url http://localhost:5173`, then run `npm run dev` in `web` and open `http://localhost:5173`. Vite proxies `/api` to port 8080. Do not use the development server for deployment.

`scripts/smoke.mjs` populates an **empty disposable loopback instance** with twenty explicitly labeled synthetic servers and enrolls a local test agent. It requires an administrator named `preview@infmonitor.test` and the password in `INFMONITOR_TEST_PASSWORD`; it refuses non-loopback URLs and populated fleets. Test output goes under the ignored `.local-test` directory. Do not use this fixture database for production.

See `docs/VALIDATION.md` for the actual checks performed during implementation and their limits.

## Repository layout

```text
cmd/server       Central executable
cmd/agent        Monitoring executable
internal/agent   Collection, service adapters, probes, buffering
internal/server  Auth, API, forecasting, authorization
internal/store   SQLite schema, ingestion, summaries, retention
internal/daemon  Windows service / Unix signal lifecycle
internal/webui   Embedded compiled dashboard
web/src          React dashboard
deploy           Caddy and agent configuration examples
scripts          Builds, native installation, local smoke fixture
```
