#!/usr/bin/env bash
# Run from the unpacked release directory, with binaries in the current directory.
set -euo pipefail
[[ $EUID -eq 0 ]] || { echo "Run this installer as root." >&2; exit 1; }
component="${1:-}"
[[ "$component" == server || "$component" == agent ]] || { echo "Usage: sudo bash scripts/install-linux.sh server|agent"; exit 1; }
id infmonitor >/dev/null 2>&1 || useradd --system --home-dir /var/lib/infmonitor --shell /usr/sbin/nologin infmonitor
install -d -o infmonitor -g infmonitor -m 0750 /var/lib/infmonitor
if [[ "$component" == server ]]; then
  [[ ! -f /etc/systemd/system/infmonitor.service ]] || { echo "Already installed. Follow the upgrade instructions."; exit 1; }
  install -m 0755 ./infmonitor /usr/local/bin/infmonitor
  read -r -p 'Dashboard HTTPS origin (https://monitor.example.com): ' origin
  [[ "$origin" =~ ^https://[a-zA-Z0-9.-]+(:[0-9]+)?$ ]] || { echo "Enter an HTTPS origin without a path."; exit 1; }
  read -r -p 'Administrator email: ' email
  read -r -s -p 'Administrator password (12–72 bytes): ' INFMONITOR_ADMIN_PASSWORD; echo
  export INFMONITOR_ADMIN_PASSWORD
  /usr/local/bin/infmonitor --data /var/lib/infmonitor/infmonitor.db --public-url "$origin" --admin-email "$email" --init-only
  unset INFMONITOR_ADMIN_PASSWORD
  chown infmonitor:infmonitor /var/lib/infmonitor/infmonitor.db*
  cat > /etc/systemd/system/infmonitor.service <<EOF
[Unit]
Description=InfMonitor central server
After=network-online.target
Wants=network-online.target
[Service]
User=infmonitor
Group=infmonitor
WorkingDirectory=/var/lib/infmonitor
ExecStart=/usr/local/bin/infmonitor --data /var/lib/infmonitor/infmonitor.db --listen 127.0.0.1:8080 --public-url $origin
Restart=on-failure
RestartSec=10
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=/var/lib/infmonitor
UMask=0077
[Install]
WantedBy=multi-user.target
EOF
  systemctl daemon-reload
  systemctl enable --now infmonitor
else
  [[ ! -f /etc/systemd/system/infmonitor-agent.service ]] || { echo "Already installed. Follow the upgrade instructions."; exit 1; }
  [[ -f ./agent.json ]] || { echo "Enroll the agent first to create agent.json."; exit 1; }
  install -m 0755 ./infmonitor-agent /usr/local/bin/infmonitor-agent
  install -o infmonitor -g infmonitor -m 0600 ./agent.json /var/lib/infmonitor/agent.json
  cat > /etc/systemd/system/infmonitor-agent.service <<'EOF'
[Unit]
Description=InfMonitor monitoring agent
After=network-online.target
Wants=network-online.target
[Service]
User=infmonitor
Group=infmonitor
WorkingDirectory=/var/lib/infmonitor
ExecStart=/usr/local/bin/infmonitor-agent run --config /var/lib/infmonitor/agent.json
Restart=on-failure
RestartSec=30
NoNewPrivileges=true
UMask=0077
[Install]
WantedBy=multi-user.target
EOF
  systemctl daemon-reload
  systemctl enable --now infmonitor-agent
fi
echo "Installed. Check status with systemctl and logs with journalctl."
