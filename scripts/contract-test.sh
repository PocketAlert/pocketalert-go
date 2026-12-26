#!/usr/bin/env bash
# Runs the contract tests against a Prism mock of spec/openapi.json.
# PORT overrides the mock port (default 4013).
set -euo pipefail

cd "$(dirname "$0")/.."

PORT="${PORT:-4013}"
PRISM_URL="http://127.0.0.1:${PORT}"
LOG="$(mktemp -t prism.XXXXXX)"

# Job control gives Prism its own process group, so cleanup also stops the
# node process npx spawns.
set -m
npx -y @stoplight/prism-cli@5 mock --errors -h 127.0.0.1 -p "$PORT" spec/openapi.json >"$LOG" 2>&1 &
PRISM_PID=$!
set +m

cleanup() {
  kill -- "-$PRISM_PID" 2>/dev/null || kill "$PRISM_PID" 2>/dev/null || true
  wait "$PRISM_PID" 2>/dev/null || true
  rm -f "$LOG"
}
trap cleanup EXIT

for _ in $(seq 1 240); do
  if ! kill -0 "$PRISM_PID" 2>/dev/null; then
    echo "Prism exited before becoming ready:" >&2
    cat "$LOG" >&2
    exit 1
  fi
  status="$(curl -s -o /dev/null -w '%{http_code}' "$PRISM_URL/v1/devices" || true)"
  if [ "$status" != "000" ]; then
    break
  fi
  sleep 0.5
done

if [ "${status:-000}" = "000" ]; then
  echo "Prism did not start on port $PORT:" >&2
  cat "$LOG" >&2
  exit 1
fi

echo "Prism is up at $PRISM_URL"
if ! PRISM_URL="$PRISM_URL" go test -count=1 -run '^TestContract$' -v ./...; then
  echo "--- Prism log ---" >&2
  cat "$LOG" >&2
  exit 1
fi
