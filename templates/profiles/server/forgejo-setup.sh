#!/bin/sh
# Generate and keep in sync the Forgejo app.ini for the server profile.
#
# Usage: forgejo-setup.sh <bind_addr> <port>
#   bind_addr/port are the service's {{bind_addr}}/{{port}} — when forgejo
#   runs behind `ws proxy` these are the proxy's inner loopback endpoint.
#
# Idempotent: creates app.ini on first run, appends sections added by newer
# templates to older files, and re-syncs HTTP_ADDR/HTTP_PORT on every start.
# Forgejo-owned keys (INTERNAL_TOKEN, JWT_SECRET, ...) are never touched.
set -eu

BIND="${1:?usage: forgejo-setup.sh <bind_addr> <port>}"
PORT="${2:?usage: forgejo-setup.sh <bind_addr> <port>}"
CONF_DIR="$HOME/.forgejo/custom/conf"
APP="$CONF_DIR/app.ini"

mkdir -p "$CONF_DIR"

if [ ! -f "$APP" ]; then
	cat > "$APP" <<EOF
WORK_PATH = $HOME/.forgejo

[security]
INSTALL_LOCK = true

[database]
DB_TYPE = sqlite3
PATH = $HOME/.forgejo/data/forgejo.db

[server]
HTTP_ADDR = $BIND
HTTP_PORT = $PORT
ROOT_URL = http://$BIND:$PORT/

[actions]
ENABLED = true
DEFAULT_ACTIONS_URL = github

[packages]
ENABLED = true

[repository]
ENABLE_PUSH_CREATE_USER = true
ENABLE_PUSH_CREATE_ORG = true
EOF
else
	# Upgrade files written by older templates: append missing sections.
	grep -q '^\[actions\]' "$APP" || cat >> "$APP" <<'EOF'

[actions]
ENABLED = true
DEFAULT_ACTIONS_URL = github

[packages]
ENABLED = true
EOF
	grep -q '^\[repository\]' "$APP" || cat >> "$APP" <<'EOF'

[repository]
ENABLE_PUSH_CREATE_USER = true
ENABLE_PUSH_CREATE_ORG = true
EOF

	# The listener follows the service's current exposure/port.
	if grep -q '^HTTP_ADDR' "$APP"; then
		sed -i.bak "s|^HTTP_ADDR.*|HTTP_ADDR = $BIND|" "$APP" && rm -f "$APP.bak"
	else
		awk -v kv="HTTP_ADDR = $BIND" '/^\[server\]/{print; print kv; next} {print}' "$APP" > "$APP.tmp" && mv "$APP.tmp" "$APP"
	fi
	if grep -q '^HTTP_PORT' "$APP"; then
		sed -i.bak "s|^HTTP_PORT.*|HTTP_PORT = $PORT|" "$APP" && rm -f "$APP.bak"
	else
		awk -v kv="HTTP_PORT = $PORT" '/^\[server\]/{print; print kv; next} {print}' "$APP" > "$APP.tmp" && mv "$APP.tmp" "$APP"
	fi
fi
