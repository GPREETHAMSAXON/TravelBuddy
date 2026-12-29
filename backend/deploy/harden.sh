#!/usr/bin/env bash
# Launch hardening for the one TravelBuddy server. Safe to run again.
#
#   ./harden.sh
#
# It does:
#   1. Firewall (ufw): only SSH (22), HTTP (80) and HTTPS (443) in.
#      Docker publishes only Caddy's 80/443, so Postgres, Valkey, SeaweedFS
#      and the API stay on the private Docker network.
#   2. SSH: keys only (no passwords, no root login), and fail2ban to ban
#      addresses that keep failing.
#   3. Security updates install by themselves every night (unattended-upgrades),
#      with a reboot at 03:30 IST only when an update needs one.
#   4. Database backups every night at 02:15 IST (backup.sh), a restore test
#      every Sunday (restore-test.sh), and a copy off the server when
#      BACKUP_S3_BUCKET is set in .env.
#      ID-document images past their keep period are deleted nightly (purge-kyc).
#   5. Docker keeps its own logs small (already set per container) and the
#      system journal is capped at 200 MB.
set -euo pipefail
cd "$(dirname "$0")"
source ./lib.sh
here="$PWD"

say "1/5 Firewall"
sudo apt-get update -qq
sudo DEBIAN_FRONTEND=noninteractive apt-get install -y -qq ufw fail2ban unattended-upgrades >/dev/null
sudo ufw default deny incoming >/dev/null
sudo ufw default allow outgoing >/dev/null
sudo ufw limit 22/tcp comment 'SSH' >/dev/null
sudo ufw allow 80/tcp comment 'HTTP' >/dev/null
sudo ufw allow 443/tcp comment 'HTTPS' >/dev/null
sudo ufw allow 443/udp comment 'HTTP/3' >/dev/null
sudo ufw --force enable >/dev/null
ok "ufw on: 22 (rate-limited), 80, 443"

say "2/5 SSH and fail2ban"
sudo tee /etc/ssh/sshd_config.d/90-travelbuddy.conf >/dev/null <<'CONF'
PasswordAuthentication no
KbdInteractiveAuthentication no
PermitRootLogin no
MaxAuthTries 4
LoginGraceTime 30
X11Forwarding no
CONF
if sudo sshd -t; then
  sudo systemctl reload ssh 2>/dev/null || sudo systemctl reload sshd
  ok "SSH: keys only, no root login"
else
  sudo rm -f /etc/ssh/sshd_config.d/90-travelbuddy.conf
  warn "SSH settings were not valid here, so they were left as they were"
fi
sudo tee /etc/fail2ban/jail.d/travelbuddy.local >/dev/null <<'CONF'
[sshd]
enabled  = true
backend  = systemd
maxretry = 5
findtime = 10m
bantime  = 1h
CONF
sudo systemctl enable --now fail2ban >/dev/null 2>&1
sudo systemctl restart fail2ban
ok "fail2ban watching SSH (5 failures in 10 minutes = 1 hour ban)"

say "3/5 Automatic security updates"
sudo tee /etc/apt/apt.conf.d/20auto-upgrades >/dev/null <<'CONF'
APT::Periodic::Update-Package-Lists "1";
APT::Periodic::Unattended-Upgrade "1";
APT::Periodic::AutocleanInterval "7";
CONF
sudo tee /etc/apt/apt.conf.d/52travelbuddy-upgrades >/dev/null <<'CONF'
Unattended-Upgrade::Automatic-Reboot "true";
Unattended-Upgrade::Automatic-Reboot-Time "22:00";
Unattended-Upgrade::Remove-Unused-Dependencies "true";
CONF
sudo systemctl enable --now unattended-upgrades >/dev/null 2>&1
ok "Security updates nightly; reboots only when needed, at 22:00 UTC (03:30 IST)"

say "4/5 Backups"
chmod +x backup.sh restore-test.sh
cron="$(mktemp)"
sudo crontab -l 2>/dev/null | grep -v 'travelbuddy-' > "$cron" || true
cat >> "$cron" <<CRON
45 20 * * * $here/backup.sh >> $here/backups/backup.log 2>&1 # travelbuddy-backup
30 21 * * 6 $here/restore-test.sh >> $here/backups/backup.log 2>&1 # travelbuddy-restore-test
15 21 * * * cd $here && docker compose -f docker-compose.prod.yml run --rm --no-deps --entrypoint /usr/local/bin/admin api purge-kyc >> $here/backups/privacy.log 2>&1 # travelbuddy-purge-kyc
CRON
sudo crontab "$cron"; rm -f "$cron"
mkdir -p backups
ok "Backup nightly at 02:15 IST, restore test Sundays at 03:00 IST (log: backups/backup.log)"
ok "ID document images past their keep period are deleted nightly at 02:45 IST (log: backups/privacy.log)"
if [ -n "$(getval BACKUP_S3_BUCKET 2>/dev/null || true)" ]; then
  ok "Off-server copies go to s3://$(getval BACKUP_S3_BUCKET)"
else
  warn "Backups stay on this server only. For off-server copies, see 'Off-server backups' in README.md"
fi

say "5/5 Logs"
sudo mkdir -p /etc/systemd/journald.conf.d
printf '[Journal]\nSystemMaxUse=200M\n' | sudo tee /etc/systemd/journald.conf.d/travelbuddy.conf >/dev/null
sudo systemctl restart systemd-journald
ok "System journal capped at 200 MB; each container's log at 3 × 10 MB"

say "Running the first backup and restore test now"
./backup.sh
./restore-test.sh

echo
ok "Hardening done. Also check in the AWS console: the security group should allow only 22, 80 and 443."
if [ -f /var/run/reboot-required ]; then
  warn "This server needs a restart for updates it already has: run  sudo reboot  (the app comes back by itself in about a minute)"
fi
