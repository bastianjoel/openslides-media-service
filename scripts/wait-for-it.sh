#!/bin/bash
# Waits until a host:port is reachable. Usage: wait-for-it.sh host:port [timeout-in-seconds]
set -e

HOST_PORT="${1:?usage: wait-for-it.sh host:port [timeout-in-seconds]}"
HOST="${HOST_PORT%%:*}"
PORT="${HOST_PORT##*:}"
TIMEOUT="${2:-60}"

echo "Waiting for $HOST:$PORT ..."
for _ in $(seq 1 "$TIMEOUT"); do
    if (exec 3<>"/dev/tcp/$HOST/$PORT") 2>/dev/null; then
        exec 3>&- 3<&-
        echo "$HOST:$PORT is available"
        exit 0
    fi
    sleep 1
done

echo "Timeout waiting for $HOST:$PORT" >&2
exit 1