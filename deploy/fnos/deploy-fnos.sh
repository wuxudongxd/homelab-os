#!/usr/bin/env bash
set -euo pipefail

# Build, test (inside ephemeral golang:1.26-bookworm on target host), deploy,
# verify zero-trust gates, and automatically roll back on any failure.
#
# Usage:
#   NAS_HOST=nas-fnnas ./deploy/fnos/deploy-fnos.sh
#   NAS_HOST=nas-fnnas ./deploy/fnos/deploy-fnos.sh --rollback <timestamp>

NAS_HOST="${NAS_HOST:-nas-fnnas}"
DATA_DIR="${DATA_DIR:-/vol1/1000/Docker/HomeLabOS}"
GO_IMAGE="${GO_IMAGE:-golang:1.26-bookworm}"
GOPROXY_URL="${GOPROXY_URL:-https://goproxy.cn,direct}"
REPO_ROOT="$(cd "$(dirname "$0")/../.." && pwd)"

if [[ "${1:-}" == "--rollback" ]]; then
  TS="${2:?Usage: $0 --rollback <timestamp>}"
  ssh -o BatchMode=yes "$NAS_HOST" bash -s -- "$DATA_DIR" "$TS" <<'EOF'
set -euo pipefail
DATA_DIR="$1"
TS="$2"
PREV="$DATA_DIR/.releases/$TS/prev"
test -x "$PREV/homelab-agent" && test -d "$PREV/dist"
install -m 0755 "$PREV/homelab-agent" /usr/local/bin/homelab-agent
rm -rf "$DATA_DIR/dist.rollback"
cp -a "$PREV/dist" "$DATA_DIR/dist.rollback"
rm -rf "$DATA_DIR/dist"
mv "$DATA_DIR/dist.rollback" "$DATA_DIR/dist"
systemctl restart homelab-agent.service
sleep 2
systemctl is-active --quiet homelab-agent.service
curl -fsS http://127.0.0.1:4180/api/v1/health | jq .
EOF
  exit 0
fi

echo "==> [1/4] Local frontend test & build"
(cd "$REPO_ROOT" && pnpm test && pnpm build)

TS="$(date +%Y%m%d-%H%M%S)"
echo "==> [2/4] Syncing agent/ + dist/ + systemd unit to $NAS_HOST ($TS)"
COPYFILE_DISABLE=1 tar --no-xattrs -czf - -C "$REPO_ROOT" agent dist deploy/fnos/homelab-agent.service | \
  ssh -o BatchMode=yes "$NAS_HOST" bash -s -- "$DATA_DIR" "$TS" "$GO_IMAGE" "$GOPROXY_URL" <<'EOF'
set -euo pipefail
DATA_DIR="$1"
TS="$2"
GO_IMAGE="$3"
GOPROXY_URL="$4"

findmnt /vol1 >/dev/null
test -f "$DATA_DIR/site.json"
jq -e '.platformMode == "fnos-linux"' "$DATA_DIR/site.json" >/dev/null
test -f "$DATA_DIR/agent.env"

STAGE="$DATA_DIR/.releases/$TS"
BUILD_TMP="/tmp/hl-deploy-$TS"
trap 'rm -rf "$BUILD_TMP"' EXIT
mkdir -p "$STAGE/prev" "$BUILD_TMP"
tar -xzf - -C "$BUILD_TMP"

echo "==> [3/4] Running Go 1.26 vet, full Linux tests, and static amd64 build in $GO_IMAGE"
docker run --rm \
  -e GOPROXY="$GOPROXY_URL" \
  -v "$BUILD_TMP/agent:/src:ro" \
  -v "$STAGE:/out" \
  -v homelab-go-mod:/go/pkg/mod \
  -v homelab-go-build:/root/.cache/go-build \
  -w /tmp/work \
  "$GO_IMAGE" bash -euo pipefail -c '
    cp -a /src/. /tmp/work/
    go vet ./...
    CGO_ENABLED=0 go test -count=1 ./...
    CGO_ENABLED=0 go test -v -run TestDriveLinuxAtomicOperations .
    CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o /out/homelab-agent .
  '

cp -a "$BUILD_TMP/dist" "$STAGE/dist"
chmod 0755 "$STAGE/homelab-agent"

# Backup previous active release for instant rollback
if [[ -x /usr/local/bin/homelab-agent ]]; then
  cp -a /usr/local/bin/homelab-agent "$STAGE/prev/homelab-agent"
fi
if [[ -d "$DATA_DIR/dist" ]]; then
  cp -a "$DATA_DIR/dist" "$STAGE/prev/dist"
fi

rollback() {
  echo "!!! Verification failed — rolling back to $STAGE/prev" >&2
  if [[ -x "$STAGE/prev/homelab-agent" ]]; then
    install -m 0755 "$STAGE/prev/homelab-agent" /usr/local/bin/homelab-agent
  fi
  if [[ -d "$STAGE/prev/dist" ]]; then
    rm -rf "$DATA_DIR/dist"
    cp -a "$STAGE/prev/dist" "$DATA_DIR/dist"
  fi
  systemctl restart homelab-agent.service || true
  exit 1
}

echo "==> [4/4] Atomic swap, systemd restart, and zero-trust verification gate"
install -m 0644 "$BUILD_TMP/deploy/fnos/homelab-agent.service" /etc/systemd/system/homelab-agent.service
install -m 0755 "$STAGE/homelab-agent" /usr/local/bin/homelab-agent
rm -rf "$DATA_DIR/dist.next"
cp -a "$STAGE/dist" "$DATA_DIR/dist.next"
rm -rf "$DATA_DIR/dist"
mv "$DATA_DIR/dist.next" "$DATA_DIR/dist"

systemctl daemon-reload
systemctl enable homelab-agent.service >/dev/null 2>&1 || true
systemctl restart homelab-agent.service
sleep 2

systemctl is-active --quiet homelab-agent.service || rollback
HEALTH_JSON="$(curl -fsS http://127.0.0.1:4180/api/v1/health)" || rollback
echo "$HEALTH_JSON" | jq -e '.ok == true and .platformMode == "fnos-linux"' >/dev/null || rollback

# Read deployment variables dynamically from untracked agent.env & site.json
set -a
# shellcheck disable=SC1090
source "$DATA_DIR/agent.env"
set +a
SITE_HOST="$(jq -r '.allowedHosts[0] // empty' "$DATA_DIR/site.json")"
HOST_IP="$(jq -r '.hostIp // empty' "$DATA_DIR/site.json")"
GATEWAY_IP="$(jq -r '.gatewayIp // empty' "$DATA_DIR/site.json")"
BRIDGE_ADDR="$(echo "${HOMELAB_LISTEN:-}" | tr ',' '\n' | grep -v '^127\.0\.0\.1:' | head -n1 || true)"

# Zero-trust gate 1: no wildcard 0.0.0.0:4180 or direct LAN hostIp:4180 exposure
if ss -tlnp | grep -E "0\.0\.0\.0:4180|\[::\]:4180"; then
  echo "ERROR: wildcard :4180 listener detected" >&2
  rollback
fi
if [[ -n "$HOST_IP" ]] && ss -tlnp | grep -Fq "${HOST_IP}:4180"; then
  echo "ERROR: direct LAN hostIp:4180 listener detected" >&2
  rollback
fi

# Zero-trust gate 2: direct hit without allowed Host -> 403
if [[ -n "$BRIDGE_ADDR" ]]; then
  CODE_DIRECT="$(curl -s -o /dev/null -w '%{http_code}' "http://${BRIDGE_ADDR}/api/v1/telemetry")"
  [[ "$CODE_DIRECT" == "403" ]] || { echo "ERROR: direct bridge hit returned $CODE_DIRECT, want 403" >&2; rollback; }
fi

# Zero-trust gate 3: spoofed Host + Remote-User WITHOUT X-HL-Proxy -> 401
if [[ -n "$SITE_HOST" ]]; then
  CODE_NOSECRET="$(curl -s -o /dev/null -w '%{http_code}' \
    -H "Host: $SITE_HOST" \
    -H "Remote-User: admin" \
    -H "Remote-Groups: admins" \
    http://127.0.0.1:4180/api/v1/telemetry)"
  [[ "$CODE_NOSECRET" == "401" ]] || { echo "ERROR: missing proxy secret returned $CODE_NOSECRET, want 401" >&2; rollback; }

  # Zero-trust gate 4: valid X-HL-Proxy + wrong group -> 403 with forbidden=true
  CODE_BADGRP="$(curl -s -o /tmp/hl-badgrp.json -w '%{http_code}' \
    -H "Host: $SITE_HOST" \
    -H "X-HL-Proxy: $HOMELAB_PROXY_SECRET" \
    -H "Remote-User: guest" \
    -H "Remote-Groups: viewers" \
    http://127.0.0.1:4180/api/v1/auth/status)"
  [[ "$CODE_BADGRP" == "403" ]] && jq -e '.forbidden == true' /tmp/hl-badgrp.json >/dev/null || {
    rm -f /tmp/hl-badgrp.json
    echo "ERROR: group mismatch returned $CODE_BADGRP, want 403 forbidden=true" >&2
    rollback
  }
  rm -f /tmp/hl-badgrp.json

  # Telemetry tick gate
  T1="$(curl -fsS -H "Host: $SITE_HOST" -H "X-HL-Proxy: $HOMELAB_PROXY_SECRET" -H "Remote-User: admin" -H "Remote-Groups: admins" http://127.0.0.1:4180/api/v1/telemetry)" || rollback
  TS1="$(echo "$T1" | jq -r '.timestamp')"
  echo "$T1" | jq -e --arg gw "$GATEWAY_IP" '.platformMode == "fnos-linux" and .system.fanRpm == null and .system.conntrackCount == null and (.gatewayRouter.ip // "") == $gw' >/dev/null || rollback
  sleep 4
  TS2="$(curl -fsS -H "Host: $SITE_HOST" -H "X-HL-Proxy: $HOMELAB_PROXY_SECRET" -H "Remote-User: admin" -H "Remote-Groups: admins" http://127.0.0.1:4180/api/v1/telemetry | jq -r '.timestamp')" || rollback
  (( TS2 > TS1 )) || { echo "ERROR: telemetry timestamp did not advance ($TS1 -> $TS2)" >&2; rollback; }
fi

# Retain last 3 releases
ls -1dt "$DATA_DIR"/.releases/* 2>/dev/null | tail -n +4 | xargs -r rm -rf

echo "==> Deploy verified! Release: $TS"
systemctl show -p ActiveState,MemoryMax,CPUQuotaPerSecUSec,TasksMax homelab-agent.service
EOF
