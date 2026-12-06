# Sourced by the plugin's tests: a private herdr server with the plugin linked,
# the key bindings the README gives, and a home of its own

LIB="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT="$(cd "$LIB/../.." && pwd)"
SCRATCH=$(mktemp -d)

unset XDG_CONFIG_HOME XDG_STATE_HOME HERDR_ENV HERDR_SESSION HERDR_PANE_ID HERDR_TAB_ID HERDR_WORKSPACE_ID
unset HERDR_PLUGIN_ID HERDR_PLUGIN_CONFIG_DIR HERDR_PLUGIN_STATE_DIR
export HOME="$SCRATCH/home" TELEMETRY_DIR="$SCRATCH/logs" TERM=xterm-256color
export HERDR_SOCKET_PATH="$SCRATCH/herdr.sock" SHELL="$(command -v zsh)" ZDOTDIR="$SCRATCH/zsh"
CONFIG="$HOME/.config/herdr/plugins/config/telemetry/config.toml"
mkdir -p "$ZDOTDIR" "$(dirname "$CONFIG")"
# the path the README gives, which the plugin's startup hook links
echo 'source ~/.local/state/herdr/plugins/telemetry/telemetry.zsh' > "$ZDOTDIR/.zshrc"
cat > "$HOME/.config/herdr/config.toml" <<'EOF'
# the first run's welcome would take the keys pressed
onboarding = false

[[keys.command]]
key = "prefix+m"
type = "plugin_action"
command = "telemetry.meeting"

[[keys.command]]
key = "prefix+shift+m"
type = "plugin_action"
command = "telemetry.external"

[[keys.command]]
key = "prefix+backslash"
type = "plugin_action"
command = "telemetry.afk"

[[keys.command]]
key = "prefix+|"
type = "plugin_action"
command = "telemetry.lunch"
EOF

cleanup() {
    down
    wait 2>/dev/null
    rm -rf "$SCRATCH"
}
trap cleanup EXIT

up() {
    herdr server >> "$SCRATCH/server.log" 2>&1 &
    for _ in $(seq 50); do
        herdr status server --json 2>/dev/null | grep -q '"running":true' && return
        sleep 0.1
    done
    echo "herdr: the server did not start"
    exit 1
}

# a client outlives its server and attaches to the next, so it goes first; the
# watcher writes once more as herdr stops, so wait for it. The next server starts
# empty rather than restoring this one's workspaces.
down() {
    [[ -n "$CLIENT" ]] && kill "$CLIENT" 2>/dev/null
    CLIENT=""
    herdr server stop > /dev/null 2>&1
    for _ in $(seq 50); do
        [ -e "$TELEMETRY_DIR/.watcher" ] || break
        sleep 0.1
    done
    sleep 1
    rm -rf "$HOME/.config/herdr/session"*
}

# a server with the plugin linked, restarted after linking so the plugin's
# startup hook runs as it does for anyone who installed it
herdr_up() {
    up
    if ! herdr plugin list --json | grep -q '"plugin_id":"telemetry"'; then
        herdr plugin link "$ROOT" > /dev/null
        down
        up
    fi
    sleep 1
}

# <seconds>: a client attached, which press types into
attach() {
    [[ -p "$SCRATCH/keys" ]] || mkfifo "$SCRATCH/keys"
    exec 9<> "$SCRATCH/keys"
    python3 "$LIB/client.py" "$1" "$SCRATCH/keys" > /dev/null 2>&1 &
    CLIENT=$!
    sleep 3
}

# <keys>: typed by the client, with \x02 for the prefix, which herdr only takes
# as one when it arrives on its own
press() {
    local keys=$1
    if [[ "$keys" == '\x02'* ]]; then
        printf '\\x02' >&9
        sleep 0.3
        keys=${keys#'\x02'}
    fi
    printf '%s' "$keys" >&9
    sleep "${2:-1}"
}

# <label> <folder>: a workspace, by its id
workspace() {
    herdr workspace create --label "$1" --cwd "$2" --no-focus | grep -o '"workspace_id":"w[0-9]*"' | head -n 1 | cut -d'"' -f4
}

# <workspace>: its first pane
pane_of() {
    herdr pane list --workspace "$1" | grep -o '"pane_id":"[^"]*"' | head -n 1 | cut -d'"' -f4
}

# <pane> <command>: run at the pane's prompt
run() {
    herdr pane run "$1" "$2" > /dev/null
    sleep 1
}
