#!/usr/bin/env bash
# Install adsb-explorer and its decoder as systemd services.
# Needed once, and again when the repository folder moves or a file in deploy/ changes.
# New code or config only needs: make build && systemctl restart adsb-explorer
# Usage: make build && sudo ./deploy/install.sh
set -euo pipefail

app=adsb-explorer
deploy_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)
repo_dir=$(dirname -- "$deploy_dir")
config=$repo_dir/config.json
old_config=/etc/$app/config.json
old_binary=/usr/local/bin/$app
state_dir=/var/lib/$app
unit_dir=/etc/systemd/system
rules_dir=/etc/polkit-1/rules.d

die() { echo "error: $*" >&2; exit 1; }
warn() { echo "warning: $*" >&2; }

# Print the directory where the service, given this config file, keeps its accounts.
resolve_data_dir() {
  local dir
  dir=$(sed -n 's/.*"data_dir"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' "$1")
  dir=${dir:-data}
  [[ $dir == /* ]] || dir=$state_dir/$dir
  echo "$dir"
}

# Older versions keep the account in auth.json, newer ones in users.json.
has_accounts() {
  [[ -e $1/users.json || -e $1/auth.json ]]
}

# Create config.json from stdin as the owner, without replacing an existing file.
create_config() {
  runuser -u "$owner" -- /bin/sh -c 'umask 077; set -C; cat >"$1"' sh "$config"
}

# Print a file from deploy/ with the placeholders filled in.
render() {
  sed -e "s|@REPO_DIR@|$repo_dir|g" -e "s|@OWNER@|$owner|g" "$deploy_dir/$1"
}

[[ $EUID -eq 0 ]] || die "run with sudo"
# Other characters have a special meaning in unit files or in the substitutions above.
[[ $repo_dir =~ ^/[A-Za-z0-9._/@+-]+$ ]] ||
  die "unsupported characters in the repository path '$repo_dir'; use only letters, digits and . _ / @ + -"

owner=${SUDO_USER:-$(stat -c %U -- "$repo_dir")}
[[ $owner =~ ^[a-z_][a-z0-9_-]*$ ]] || die "unsupported characters in the user name '$owner'"
[[ $(id -u -- "$owner") -ne 0 ]] || die "run with sudo from your normal user, not from a root login"

[[ -x $repo_dir/bin/$app ]] || die "no binary at $repo_dir/bin/$app; run 'make build' first (without sudo)"
[[ -x /usr/bin/dump1090-mutability ]] || die "dump1090-mutability is missing; run: apt install dump1090-mutability rtl-sdr"
getent group plugdev >/dev/null || die "group plugdev does not exist"

# Only one process can own the dongle, and the packaged service would compete for it.
if systemctl is-enabled --quiet dump1090-mutability 2>/dev/null; then
  die "the packaged dump1090-mutability service is enabled; run: systemctl disable --now dump1090-mutability"
fi

if [[ -d /sys/module/dvb_usb_rtl28xxu ]]; then
  warn "kernel driver dvb_usb_rtl28xxu is loaded and can claim the dongle; see 'Hardware setup' in README.md"
fi

if [[ -e $config || -L $config ]]; then
  [[ -f $config ]] || die "$config is not a regular file"
  # A different data_dir would silently start without the accounts.
  data_dir=$(resolve_data_dir "$config")
  current=$state_dir
  if ! has_accounts "$current" && [[ -f $old_config ]]; then
    current=$(resolve_data_dir "$old_config")
  fi
  if has_accounts "$current" && ! has_accounts "$data_dir"; then
    die "$config would keep its data in $data_dir, but the current password is in $current; set \"data_dir\": \"$current\" in it"
  fi
  echo "keeping existing $config"
elif [[ -f $old_config ]]; then
  create_config <"$old_config"
  echo "copied $old_config to $config"
else
  new_config=$(sed "s|\"data_dir\": *\"[^\"]*\"|\"data_dir\": \"$state_dir\"|" "$repo_dir/config.example.json")
  [[ $new_config == *"\"data_dir\": \"$state_dir\""* ]] || die "could not set data_dir in the new config"
  create_config <<<"$new_config"
  echo "created $config"
fi

if ! getent passwd "$app" >/dev/null; then
  useradd --system --user-group --no-create-home --home-dir "$state_dir" --shell /usr/sbin/nologin "$app"
fi

# On a reinstall, a stopped decoder means the owner released the dongle.
running_units=(adsb-decoder adsb-explorer)
if [[ -e $unit_dir/adsb-decoder.service ]]; then
  decoder_state=$(systemctl is-active adsb-decoder.service || true)
  if [[ $decoder_state == inactive || $decoder_state == deactivating ]]; then
    running_units=(adsb-explorer)
  fi
fi

for unit in adsb-decoder adsb-explorer-stage adsb-explorer; do
  content=$(render "$unit.service")
  install -m 0644 /dev/stdin "$unit_dir/$unit.service" <<<"$content"
done

if [[ -d $rules_dir ]]; then
  content=$(render "$app.rules")
  install -m 0644 /dev/stdin "$rules_dir/50-$app.rules" <<<"$content"
  echo "$owner can now start, stop and restart both services without sudo"
else
  warn "$rules_dir does not exist, so restarting the services needs sudo and the web app cannot control the decoder"
fi

systemctl daemon-reload
systemctl enable adsb-decoder.service adsb-explorer.service
systemctl restart "${running_units[@]/%/.service}"

sleep 3
failed=0
for unit in "${running_units[@]}"; do
  if ! systemctl is-active --quiet "$unit"; then
    warn "$unit is not running; see: journalctl -u $unit -n 50"
    failed=1
  fi
done
[[ $failed -eq 0 ]] || exit 1

echo "Installed. Default address: http://<this-host>:8095 (see \"listen\" in $config)"
echo "User: admin. After a first install the password is in: $(resolve_data_dir "$config")/initial-password.txt"
echo "To deploy new code or config: make build && systemctl restart $app"
if [[ ${#running_units[@]} -eq 1 ]]; then
  echo "The decoder was stopped, so it was left stopped. To start it: systemctl start adsb-decoder"
fi
for old in "$old_config" "$old_binary"; do
  if [[ -e $old ]]; then
    echo "$old is no longer used."
  fi
done
