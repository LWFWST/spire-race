#!/bin/sh
set -eu
IFS= read -r relay_secret
if [ "${#relay_secret}" -lt 32 ]; then
    echo "relay secret is too short" >&2
    exit 1
fi
temporary_file=$(mktemp /etc/spirerace-auth-relay.env.XXXXXX)
trap 'rm -f "$temporary_file"' EXIT
printf 'SPIRE_RACE_RELAY_ADDR=127.0.0.1:8081\n' > "$temporary_file"
printf 'SPIRE_RACE_RELAY_SECRET=%s\n' "$relay_secret" >> "$temporary_file"
install -m 600 -o root -g root "$temporary_file" /etc/spirerace-auth-relay.env
