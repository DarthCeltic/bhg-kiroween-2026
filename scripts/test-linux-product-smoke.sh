#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$repo_root"
tmp_root="$(mktemp -d)"
server_pid=""
cleanup() {
  if [[ -n "$server_pid" ]] && kill -0 "$server_pid" 2>/dev/null; then
    kill -TERM "$server_pid" 2>/dev/null || true
    wait "$server_pid" 2>/dev/null || true
  fi
  rm -rf "$tmp_root"
}
trap cleanup EXIT INT TERM

mkdir -p "$tmp_root/config"
port="$(python3 - <<'PY'
import socket

with socket.socket() as listener:
    listener.bind(("127.0.0.1", 0))
    print(listener.getsockname()[1])
PY
)"
base_url="http://127.0.0.1:${port}"

go build -buildvcs=false -o "$tmp_root/bhg" ./cmd/bhg

(
  export HOME="$tmp_root"
  export XDG_CONFIG_HOME="$tmp_root/config"
  export BHG_LISTEN_ADDR="127.0.0.1:${port}"
  export BHG_UI_ORIGINS="$base_url"
  exec "$tmp_root/bhg"
) >"$tmp_root/server.log" 2>&1 &
server_pid=$!

ready=false
for _ in $(seq 1 60); do
  if curl --silent --show-error --fail --max-time 2 "$base_url/healthz" -o "$tmp_root/health.json" 2>/dev/null; then
    ready=true
    break
  fi
  if ! kill -0 "$server_pid" 2>/dev/null; then
    break
  fi
  sleep 0.25
done
if [[ "$ready" != true ]]; then
  cat "$tmp_root/server.log" >&2
  echo "BHG Linux smoke server did not become ready on ${base_url}." >&2
  exit 1
fi

curl --silent --show-error --fail --max-time 5 "$base_url/api/v1/security-boundary" -o "$tmp_root/security.json"
python3 - "$tmp_root/health.json" "$tmp_root/security.json" <<'PY'
import json
import sys

with open(sys.argv[1], encoding="utf-8") as stream:
    health = json.load(stream)
with open(sys.argv[2], encoding="utf-8") as stream:
    boundary = json.load(stream)

if health.get("provider_dispatch") != "disabled":
    raise SystemExit(f"provider dispatch must remain disabled: {health!r}")
if boundary.get("runtime_mode") != "unpackaged-development":
    raise SystemExit(f"expected an explicitly unpackaged local runtime: {boundary!r}")
if boundary.get("host_capabilities", {}).get("host_os") != "linux":
    raise SystemExit(f"host capabilities did not report Linux: {boundary!r}")
if boundary.get("provider_writes_enabled") is not False:
    raise SystemExit(f"provider writes must remain disabled: {boundary!r}")
PY

workbench_status="$(curl --silent --show-error --max-time 5 -o "$tmp_root/workbench.json" -w '%{http_code}' "$base_url/api/v1/workbench")"
if [[ "$workbench_status" != 409 ]] || ! grep -Fq "same-user process isolation" "$tmp_root/workbench.json"; then
  echo "protected Workbench returned ${workbench_status}; expected a clear fail-closed 409." >&2
  cat "$tmp_root/workbench.json" >&2
  exit 1
fi

app_url="$base_url/commitments/"
curl --silent --show-error --fail --max-time 5 "$app_url" -o "$tmp_root/index.html"
grep -Fq '<title>BHG Commitments</title>' "$tmp_root/index.html"
js_asset="$(sed -nE 's/.*src="([^"]+\.js)".*/\1/p' "$tmp_root/index.html" | head -n 1)"
css_asset="$(sed -nE 's/.*href="([^"]+\.css)".*/\1/p' "$tmp_root/index.html" | head -n 1)"
if [[ -z "$js_asset" || -z "$css_asset" ]]; then
  echo "embedded Commitments HTML did not identify its JavaScript and CSS assets." >&2
  exit 1
fi
js_asset="${js_asset#./}"
css_asset="${css_asset#./}"
curl --silent --show-error --fail --max-time 5 "$app_url$js_asset" -o "$tmp_root/commitments.js"
curl --silent --show-error --fail --max-time 5 "$app_url$css_asset" -o "$tmp_root/commitments.css"
grep -Fq "CURRENT ACCESS BOUNDARY" "$tmp_root/commitments.js"
test -s "$tmp_root/commitments.css"

echo "Linux product smoke passed: BHG launched, reported Linux, served embedded Commitments assets, kept provider writes disabled, and fail-closed the protected Workbench (HTTP 409)."
