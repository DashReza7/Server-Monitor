#!/usr/bin/env bash
# Installs the central server or the agent as a systemd service (Debian/Ubuntu and similar).
# Uses the binaries next to the scripts directory (release) or bin/linux-<arch> (source build).
set -euo pipefail
# Plain "su" on Debian leaves the sbin directories out of PATH; useradd and runuser need them.
export PATH="/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin:$PATH"
fail() { echo "$*" >&2; exit 1; }

[[ $EUID -eq 0 ]] || fail "Run this installer as root."
component="${1:-}"
[[ "$component" == server || "$component" == agent ]] || fail "Usage: sudo bash scripts/install-linux.sh server|agent"
[[ -d /run/systemd/system ]] || fail "systemd is required, but it is not running on this machine."
cd "$(dirname "${BASH_SOURCE[0]}")/.."

install_binary() {
  local source="./$1" arch
  if [[ ! -f "$source" ]]; then
    case "$(uname -m)" in x86_64) arch=amd64 ;; aarch64) arch=arm64 ;; *) fail "Unsupported architecture: $(uname -m)" ;; esac
    source="./bin/linux-$arch/$1"
  fi
  [[ -f "$source" ]] || fail "Missing executable $1. Use a release archive or run scripts/build.sh first."
  install -m 0755 "$source" "/usr/local/bin/$1"
}

start_service() {
  systemctl daemon-reload
  systemctl enable --now "$1"
  sleep 3
  if ! systemctl is-active --quiet "$1"; then
    journalctl -u "$1" -n 20 --no-pager >&2 || true
    fail "$1 did not stay running. See the log above."
  fi
}

data=/var/lib/infmonitor
unit=infmonitor
[[ "$component" == server ]] || unit=infmonitor-agent
[[ ! -f "/etc/systemd/system/$unit.service" ]] || fail "Already installed. Follow the upgrade instructions."

if [[ "$component" == server ]]; then
  port="${INFMONITOR_PORT:-6060}"
  [[ "$port" =~ ^[1-9][0-9]{0,4}$ ]] && ((port <= 65535)) || fail "INFMONITOR_PORT must be a port number."
  if (exec 3<>"/dev/tcp/127.0.0.1/$port") 2>/dev/null; then
    fail "Port $port is already in use. Choose another one: INFMONITOR_PORT=8081 bash scripts/install-linux.sh server"
  fi
  read -r -p 'Dashboard HTTPS origin (https://monitor.example.com): ' origin
  origin="${origin%/}"
  [[ "$origin" =~ ^https://[a-zA-Z0-9.-]+(:[0-9]+)?$ ]] || fail "Enter an HTTPS origin without a path."
else
  [[ -f ./agent.json ]] || fail "Enroll the agent first to create agent.json."
fi

id infmonitor >/dev/null 2>&1 || useradd --system --user-group --home-dir "$data" --shell /usr/sbin/nologin infmonitor
install -d -o infmonitor -g infmonitor -m 0750 "$data"

if [[ "$component" == server ]]; then
  install_binary infmonitor
  database="$data/infmonitor.db"
  initialize() {
    runuser -u infmonitor -- /usr/local/bin/infmonitor --data "$database" --public-url "$origin" --init-only "$@"
  }
  # A database restored here from a backup may still belong to root.
  for file in "$database" "$database-wal" "$database-shm"; do
    if [[ -f "$file" ]]; then chown infmonitor:infmonitor "$file"; chmod 0600 "$file"; fi
  done
  # This succeeds without credentials only when the database already has accounts.
  if [[ -f "$database" ]] && initialize >/dev/null 2>&1; then
    echo "Using the existing database and its accounts: $database"
  else
    read -r -p 'Administrator email: ' email
    while true; do
      read -r -s -p 'Administrator password (12-72 bytes): ' INFMONITOR_ADMIN_PASSWORD; echo
      read -r -s -p 'Repeat the password: ' repeated; echo
      [[ "$INFMONITOR_ADMIN_PASSWORD" != "$repeated" ]] || break
      echo "The passwords do not match. Try again."
    done
    unset repeated
    export INFMONITOR_ADMIN_PASSWORD
    initialize --admin-email "$email"
    unset INFMONITOR_ADMIN_PASSWORD
  fi
  cat > /etc/systemd/system/infmonitor.service <<EOF
[Unit]
Description=InfMonitor central server
After=network-online.target
Wants=network-online.target
[Service]
User=infmonitor
Group=infmonitor
WorkingDirectory=$data
ExecStart=/usr/local/bin/infmonitor --data $database --listen 127.0.0.1:$port --public-url $origin
Restart=on-failure
RestartSec=10
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=$data
UMask=0077
[Install]
WantedBy=multi-user.target
EOF
  start_service infmonitor
  cat <<EOF

InfMonitor is running on 127.0.0.1:$port. To publish it, add this to /etc/caddy/Caddyfile and reload Caddy:

${origin#https://} {
    encode zstd gzip
    reverse_proxy 127.0.0.1:$port
}

EOF
else
  install_binary infmonitor-agent
  install -o infmonitor -g infmonitor -m 0600 ./agent.json "$data/agent.json"
  cat > /etc/systemd/system/infmonitor-agent.service <<EOF
[Unit]
Description=InfMonitor monitoring agent
After=network-online.target
Wants=network-online.target
[Service]
User=infmonitor
Group=infmonitor
WorkingDirectory=$data
ExecStart=/usr/local/bin/infmonitor-agent run --config $data/agent.json
Restart=on-failure
RestartSec=30
NoNewPrivileges=true
UMask=0077
[Install]
WantedBy=multi-user.target
EOF
  start_service infmonitor-agent
fi
echo "Installed. Status: systemctl status $unit    Logs: journalctl -u $unit"
