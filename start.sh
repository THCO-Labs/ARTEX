#!/bin/sh
# ARTEX supervisor start script (Linux / macOS / Docker ENTRYPOINT)
#
# Usage:
#   ./start.sh                       run in the foreground (Ctrl-C to stop)
#   nohup ./start.sh >artex.log 2>&1 &   run persistently in the background
#   ./start.sh -addr :9000           extra arguments are passed through to artex as-is
#
# Three jobs, in order:
#   1. Mint a fresh Crowther API Hub token with client credentials (or keep the
#      env token when the mint is not configured / fails -- the engine still starts).
#   2. Run artex and forward SIGTERM so it can shut down gracefully.
#   3. Restart after crashes (backoff 1→2→4...60s) and on a 12h self-refresh
#      timer, so the token never expires while artex is running.
set -u

cd "$(dirname "$0")" || exit 1

BIN=./artex
[ -x "$BIN" ] || { echo "[artex] executable $BIN not found" >&2; exit 1; }

MAX_DELAY=60
TOKEN_LIFETIME_HOURS=12

# --------------------------------------------------------------------------
# Mint a fresh token for the Crowther AI lane when the client credentials are
# present. Never hard-fail a launch on a mint error: the engine may still have
# an unexpired token from the environment, so the supervisor should not keep
# killing it. A successful mint always replaces the env snapshot.
# --------------------------------------------------------------------------
mint_token() {
    if [ -z "${DDAY_LLM_CLIENT_ID:-}" ] || [ -z "${DDAY_LLM_CLIENT_SECRET:-}" ]; then
        echo "[artex] LLM token: client credentials not configured, keeping env token" >&2
        return 0
    fi
    fresh="$(python3 - <<'PY' 2>&1
import base64, json, os, sys, urllib.request

client_id = os.environ["DDAY_LLM_CLIENT_ID"]
client_secret = os.environ["DDAY_LLM_CLIENT_SECRET"]
body = (
    "grant_type=client_credentials"
    "&resource=api://crowtherlabs-ai-gateway"
    "&scope=ai:inference:text%20ai:act_for_org"
)
req = urllib.request.Request(
    "https://sso-provider-17v8gc.cloud.crowtherlabs.com/oauth2/token",
    data=body.encode(),
    method="POST",
    headers={
        "Authorization": "Basic " + base64.b64encode(f"{client_id}:{client_secret}".encode()).decode(),
        "Content-Type": "application/x-www-form-urlencoded",
    },
)
try:
    with urllib.request.urlopen(req, timeout=30) as resp:
        data = json.loads(resp.read().decode())
except Exception as exc:
    print(f"[artex] token mint failed: {exc}", file=sys.stderr)
    raise SystemExit(1)
token = data.get("access_token")
if not token:
    print("[artex] token mint returned no access_token", file=sys.stderr)
    raise SystemExit(1)
print(token)
PY
)"
    if [ $? -ne 0 ]; then
        echo "[artex] token mint failed; keeping env token" >&2
        return 1
    fi
    if [ -z "$fresh" ]; then
        echo "[artex] token mint returned empty token; keeping env token" >&2
        return 1
    fi
    export OPENAI_API_KEY="$fresh"
    echo "[artex] LLM token refreshed (24h TTL)" >&2
}

# --------------------------------------------------------------------------
# Child supervision, same contract as the original script (exit 0 = stop).
# --------------------------------------------------------------------------
child=0
stopping=0

forward() {
    stopping=1
    if [ "$child" -ne 0 ]; then
        kill -TERM "$child" 2>/dev/null || true
    fi
}
trap forward INT TERM

delay=1
while :; do
    mint_token

    REFRESH_SENTINEL=/tmp/artex-refresh-fired
    rm -f "$REFRESH_SENTINEL"

    "$BIN" "$@" &
    child=$!

    # Force a graceful restart inside the TTL window so the engine never runs
    # with an expired token. The kill signals the child; when it stops, we mint
    # a fresh token and relaunch. The sentinel file distinguishes the timer firing
    # from the user pressing Ctrl-C: a scheduled refresh must never exit the loop.
    (
        sleep "$((TOKEN_LIFETIME_HOURS * 3600))" \
            && kill -TERM "$child" 2>/dev/null \
            && touch "$REFRESH_SENTINEL" 2>/dev/null
    ) &
    refresh_timer=$!

    # A signal interrupts wait and makes it return >128. At that point the child is still shutting down gracefully;
    # wait must be called once more to get its real exit code.
    wait "$child"
    code=$?
    if [ "$code" -gt 128 ]; then
        wait "$child"
        code=$?
    fi
    kill "$refresh_timer" 2>/dev/null || true
    child=0

    refreshed=0
    if [ -f "$REFRESH_SENTINEL" ]; then
        refreshed=1
        rm -f "$REFRESH_SENTINEL"
    fi

    if [ "$stopping" -eq 1 ]; then
        echo "[artex] stopped"
        exit 0
    fi

    if [ "$refreshed" -eq 1 ]; then
        echo "[artex] scheduled token refresh, restarting"
        continue
    fi

    case "$code" in
        0)
            echo "[artex] exited normally"
            exit 0
            ;;
        *)
            echo "[artex] abnormal exit (code=$code), restarting in ${delay}s" >&2
            sleep "$delay"
            delay=$((delay * 2))
            [ "$delay" -gt "$MAX_DELAY" ] && delay=$MAX_DELAY
            ;;
    esac
done
