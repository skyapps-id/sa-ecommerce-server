#!/bin/sh
# Fills the demo store with the days since the last run, up to yesterday
# (cmd/demo). It never reconciles a bank or closes a month: do that yourself
# in the dashboard.
#
#   scripts/demo-daily.sh                      play up to yesterday
#   scripts/demo-daily.sh -now                 today too, up to this moment
#   scripts/demo-daily.sh -until 2027-01-31    up to and including that day
#   scripts/demo-daily.sh install              run it by itself every morning (macOS)
#   scripts/demo-daily.sh uninstall            stop that
#   scripts/demo-daily.sh status               is it on, and what the last runs did
set -eu
cd "$(dirname "$0")/.."

LABEL=id.sa-ecommerce.demo-daily
PLIST="$HOME/Library/LaunchAgents/$LABEL.plist"
# macOS keeps background programs out of Documents, so the daily run has its
# own copy of the program and of .env here. Install again after changing either.
HOME_DIR="$HOME/Library/Application Support/sa-ecommerce-demo"
LOG="$HOME_DIR/demo.log"

stop() { launchctl bootout "gui/$(id -u)/$LABEL" 2>/dev/null || true; }

mac() {
  [ "$(uname)" = Darwin ] && return
  echo "only for macOS; on Linux add to crontab: 30 6 * * * $(pwd)/scripts/demo-daily.sh" >&2
  exit 1
}

case "${1:-}" in
install)
  mac
  [ -f .env ] || { echo "server/.env is missing" >&2; exit 1; }
  mkdir -p "$HOME_DIR" "$(dirname "$PLIST")"
  chmod 700 "$HOME_DIR"
  stop
  go build -o "$HOME_DIR/demo" ./cmd/demo
  (umask 077 && cp .env "$HOME_DIR/.env" && chmod 600 "$HOME_DIR/.env")
  # At 06:30, or when the Mac wakes up or its user signs in after that.
  cat > "$PLIST" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>$LABEL</string>
  <key>ProgramArguments</key><array><string>$HOME_DIR/demo</string></array>
  <key>WorkingDirectory</key><string>$HOME_DIR</string>
  <key>RunAtLoad</key><true/>
  <key>StartCalendarInterval</key><dict><key>Hour</key><integer>6</integer><key>Minute</key><integer>30</integer></dict>
  <key>StandardOutPath</key><string>$LOG</string>
  <key>StandardErrorPath</key><string>$LOG</string>
</dict>
</plist>
EOF
  launchctl bootstrap "gui/$(id -u)" "$PLIST"
  echo "on: every day at 06:30. See it with: scripts/demo-daily.sh status"
  ;;
uninstall)
  mac
  stop
  rm -f "$PLIST" "$HOME_DIR/demo" "$HOME_DIR/.env" "$LOG"
  rmdir "$HOME_DIR/backups" "$HOME_DIR/uploads" "$HOME_DIR" 2>/dev/null || true
  echo "off"
  ;;
status)
  mac
  if launchctl print "gui/$(id -u)/$LABEL" >/dev/null 2>&1; then echo "daily run: on"; else echo "daily run: off"; fi
  [ ! -f "$LOG" ] || tail -n 15 "$LOG"
  ;;
*)
  exec go run ./cmd/demo "$@"
  ;;
esac
