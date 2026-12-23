#!/usr/bin/env bash
# Install or upgrade adsb-explorer and its decoder as systemd services.
# Usage: make build && sudo ./deploy/install.sh [path-to-binary]
set -euo pipefail

app=adsb-explorer
deploy_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
binary=${1:-$deploy_dir/../bin/$app}
config=/etc/$app/config.json
state_dir=/var/lib/$app

die() { echo "error: $*" >&2; exit 1; }
warn() { echo "warning: $*" >&2; }

[[ $EUID -eq 0 ]] || die "run with sudo"
[[ -f $binary && -x $binary ]] || die "no binary at $binary; run 'make build' first (without sudo)"
[[ -x /usr/bin/dump1090-mutability ]] || die "dump1090-mutability is missing; run: apt install dump1090-mutability rtl-sdr"
getent group plugdev >/dev/null || die "group plugdev does not exist"

# Only one process can own the dongle, and the packaged service would compete for it.
if systemctl is-enabled --quiet dump1090-mutability 2>/dev/null; then
  die "the packaged dump1090-mutability service is enabled; run: systemctl disable --now dump1090-mutability"
fi

if [[ -d /sys/module/dvb_usb_rtl28xxu ]]; then
  warn "kernel driver dvb_usb_rtl28xxu is loaded and can claim the dongle; see 'Hardware setup' in README.md"
fi

if ! getent passwd "$app" >/dev/null; then
  useradd --system --user-group --no-create-home --home-dir "$state_dir" --shell /usr/sbin/nologin "$app"
fi

install -m 0755 "$binary" "/usr/local/bin/$app"
install -d -m 0755 "/etc/$app"
if [[ -e $config ]]; then
  echo "keeping existing $config"
else
  new_config=$(sed "s|\"data_dir\": *\"[^\"]*\"|\"data_dir\": \"$state_dir\"|" "$deploy_dir/../config.example.json")
  [[ $new_config == *"\"data_dir\": \"$state_dir\""* ]] || die "could not set data_dir in the new config"
  install -m 0640 -o root -g "$app" /dev/stdin "$config" <<<"$new_config"
fi

install -m 0644 "$deploy_dir/adsb-decoder.service" "$deploy_dir/adsb-explorer.service" /etc/systemd/system/
systemctl daemon-reload
systemctl enable adsb-decoder.service adsb-explorer.service
systemctl restart adsb-decoder.service adsb-explorer.service

sleep 3
failed=0
for unit in adsb-decoder adsb-explorer; do
  if ! systemctl is-active --quiet "$unit"; then
    warn "$unit is not running; see: journalctl -u $unit -n 50"
    failed=1
  fi
done
[[ $failed -eq 0 ]] || exit 1

echo "Installed. Default address: http://<this-host>:8095 (see \"listen\" in $config)"
echo "User: admin. After a first install the password is in: $state_dir/initial-password.txt"
