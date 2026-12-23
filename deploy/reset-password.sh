#!/usr/bin/env bash
# Generate a new admin password and restart the app.
# Run as your normal user; it asks for your sudo password to act as the service user.
# Usage: ./deploy/reset-password.sh
set -euo pipefail

app=adsb-explorer
app_dir=/var/lib/$app-app

[[ $EUID -ne 0 ]] || { echo "error: run without sudo" >&2; exit 1; }

sudo -u "$app" env -C "/var/lib/$app" "$app_dir/$app" -config "$app_dir/config.json" -reset-password
systemctl restart "$app.service"
echo "Restarted $app. The new password is in the file named above."
