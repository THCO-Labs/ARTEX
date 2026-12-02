#!/usr/bin/env bash
# Manual fallback: refresh the Crowther API Hub token inside the engine's .env and
# restart the engine. NOTE: the engine refreshes itself automatically — every process
# start mints a fresh token, and a graceful restart fires at 12h, well inside the
# 24h TTL. This script exists for manual intervention (e.g. an expired token after
# a long-running unattended restart, or an IP-blocked SSO endpoint).
set -euo pipefail

PYTHON="${PYTHON:-python3}"

cd "$(dirname "$0")"

# Source the client credentials from DoomzDay's .env (gitignored there) if they
# are not already in the environment.
if [[ -z "${DDAY_LLM_CLIENT_ID:-}" || -z "${DDAY_LLM_CLIENT_SECRET:-}" ]]; then
    for env_file in ../SI-DoomzDay/.env .env; do
        if [[ -f "$env_file" ]]; then
            set -a
            source "$env_file"
            set +a
            break
        fi
    done
fi

: "${DDAY_LLM_CLIENT_ID:?DDAY_LLM_CLIENT_ID is not set (see the DoomzDay .env or the environment)}"
: "${DDAY_LLM_CLIENT_SECRET:?DDAY_LLM_CLIENT_SECRET is not set (see the DoomzDay .env or the environment)}"

TOKEN="$("$PYTHON" - "$DDAY_LLM_CLIENT_ID" "$DDAY_LLM_CLIENT_SECRET" <<'PY'
import base64, json, sys, urllib.request

client_id, client_secret = sys.argv[1], sys.argv[2]
body = (
    "grant_type=client_credentials"
    "&resource=api://crowtherlabs-ai-gateway"
    "&scope=ai:inference:text%20ai:act_for_org"
)
req = urllib.request.Request(
    "https://sso-provider-17v8gc.cloud.crowtherlabs.com/oauth2/token",
    data=body.encode(), method="POST",
    headers={
        "Authorization": "Basic " + base64.b64encode(f"{client_id}:{client_secret}".encode()).decode(),
        "Content-Type": "application/x-www-form-urlencoded",
    },
)
with urllib.request.urlopen(req, timeout=30) as resp:
    data = json.loads(resp.read().decode())
print(data["access_token"])
PY
)"

# Rewrite OPENAI_API_KEY in .env without echoing the token.
[[ -z "${TOKEN}" ]] && { echo "error: empty token from SSO" >&2; exit 1; }

# Replace the OPENAI_API_KEY line.
"$PYTHON" - "$TOKEN" <<'PY'
import sys
path = ".env"
token = sys.argv[1]
lines = open(path, encoding="utf-8").read().splitlines()
lines = [line for line in lines if not line.startswith("OPENAI_API_KEY=")]
lines.append("OPENAI_API_KEY=" + token)
open(path, "w", encoding="utf-8").write("\n".join(lines) + "\n")
PY

echo "✓ engine token refreshed; recreating the container"
docker compose up -d
