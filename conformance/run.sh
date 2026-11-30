#!/usr/bin/env bash
# Runs the MCP conformance scenarios that hold for any server against the MCP
# endpoint URL given as the only argument. See docs/conformance.md.
#
#   CONFORMANCE_TOKEN     bearer token for a protected server; sent through
#                         tokenproxy, never logged or passed as an argument
#   CONFORMANCE_BASELINE  this server's expected-failures file
#   CONFORMANCE_RESULTS   directory for the runner's results (default: results)
set -euo pipefail

if [[ $# -ne 1 ]]; then
  echo "usage: $0 <mcp-endpoint-url>" >&2
  exit 2
fi
target=$1
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
results=${CONFORMANCE_RESULTS:-$here/results}
proxy_addr=127.0.0.1:38590

work=$(mktemp -d)
trap 'kill "${proxy_pid:-}" 2>/dev/null || true; rm -rf "$work"' EXIT

wait_for() {
  local host=${1%:*} port=${1##*:}
  for _ in $(seq 50); do
    if (exec 3<>"/dev/tcp/$host/$port") 2>/dev/null; then
      return 0
    fi
    sleep 0.2
  done
  echo "nothing listens on $1" >&2
  return 1
}

npm ci --prefix "$here" --ignore-scripts --no-audit --no-fund --silent
runner=$here/node_modules/.bin/conformance

# The runner takes one expected-failures file: the checks no server can pass
# without the runner's own fixture, plus this server's entries.
baseline=$work/baseline.yml
{
  echo "server:"
  grep -h '^[[:space:]]*- ' "$here/baselines/untestable.yml" ${CONFORMANCE_BASELINE:+"$CONFORMANCE_BASELINE"}
} >"$baseline"

url=$target
if [[ -n ${CONFORMANCE_TOKEN:-} ]]; then
  base=$(sed -E 's#^(https?://[^/]+).*#\1#' <<<"$target")
  (cd "$here" && go build -buildvcs=false -o "$work/tokenproxy" ./cmd/tokenproxy)
  "$work/tokenproxy" -listen "$proxy_addr" -target "$base" &
  proxy_pid=$!
  wait_for "$proxy_addr"
  url=http://$proxy_addr${target#"$base"}
elif [[ $target =~ ^http://(127\.0\.0\.1|localhost):([0-9]+) ]]; then
  wait_for "${BASH_REMATCH[1]}:${BASH_REMATCH[2]}"
fi

status=0
for list in "$here"/scenarios/*; do
  revision=$(basename "$list")
  while read -r scenario; do
    "$runner" server --url "$url" --scenario "$scenario" --spec-version "$revision" \
      --expected-failures "$baseline" -o "$results/$revision" || status=1
  done <"$list"
done
exit "$status"
