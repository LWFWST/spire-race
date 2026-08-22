#!/bin/sh
set -eu
IFS= read -r relay_secret
if [ "${#relay_secret}" -lt 32 ]; then
    echo "relay secret is too short" >&2
    exit 1
fi
environment_file=/opt/spirerace/.env
temporary_file=$(mktemp /opt/spirerace/.env.XXXXXX)
trap 'rm -f "$temporary_file"' EXIT
grep -v -E '^(STEAM_RELAY_URL|STEAM_RELAY_SECRET)=' "$environment_file" > "$temporary_file"
printf 'STEAM_RELAY_URL=https://107-170-44-203.sslip.io\n' >> "$temporary_file"
printf 'STEAM_RELAY_SECRET=%s\n' "$relay_secret" >> "$temporary_file"
install -m 600 -o root -g root "$temporary_file" "$environment_file"
