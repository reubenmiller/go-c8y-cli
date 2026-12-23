#!/bin/bash
# Run the dry-run CLI tests (tests/auto) against the go-c8y fake server, so no
# Cumulocity tenant is needed.
#
# The fake server also has the MQTT brokers, for the c8y mqtt commands.
#
# The fake server (github.com/reubenmiller/go-c8y/v2/cmd/c8y-fakeserver) is an
# in-memory Cumulocity built from the go-c8y version in go.mod. The dry-run
# tests still look up names (devices, groups, users, ...) for real, so the
# usual test data is created on it first with tests/scripts/setup.sh.
#
# Usage:
#   tests/run-offline.sh [test-folder] [commander args...]
#
# C8Y_OFFLINE_SUITE=manual runs a tests/manual folder or file instead of
# tests/auto (for manual tests that the fake server supports, e.g.
# alarms/subscribe or inventory/wait.yaml). The extensions/* tests use the
# test extensions under tests/testdata (e.g. c8y-kitchensink).
#
# C8Y_OFFLINE_SUITE=offline runs a tests/offline folder or file (same setup as
# manual). These tests send real requests (create data the live tenant would
# keep, or need server features) and are not part of the live suite.
#
# C8Y_OFFLINE_TLS=1 starts the fake server with --tls (self-signed) and sets
# C8Y_SETTINGS_DEFAULTS_INSECURE=true.
#
# C8Y_OFFLINE_SUBSCRIBE_DELAY=150ms starts the fake server with
# --realtime-subscribe-delay: it answers a realtime subscribe after that long, as
# the platform does (about 130 ms).
#
# C8Y_OFFLINE_SUITE=go runs the go unit tests (go test, default ./...) with the
# fake server configured, so the cmd/tests packages (which skip without
# C8Y_HOST) run too. The arguments are passed to go test.
#
# The c8y binary under test is the first one on PATH.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" &>/dev/null && pwd)"
ROOT_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"
WORK_DIR="$(mktemp -d)"

FAKESERVER="${C8Y_FAKESERVER:-$WORK_DIR/c8y-fakeserver}"
if [ ! -x "$FAKESERVER" ]; then
    echo "Building the go-c8y fake server"
    (cd "$ROOT_DIR" && go build -o "$FAKESERVER" github.com/reubenmiller/go-c8y/v2/cmd/c8y-fakeserver)
fi

if ! command -v c8y >/dev/null; then
    echo "could not find c8y in PATH" >&2
    exit 1
fi

# C8Y_OFFLINE_TLS=1 serves https with a self-signed certificate (for suites
# which expect https self links), and makes the CLI accept it.
FAKESERVER_ARGS=(--addr 127.0.0.1:0)
if [ "${C8Y_OFFLINE_TLS:-}" = 1 ]; then
    FAKESERVER_ARGS+=(--tls)
fi
if [ -n "${C8Y_OFFLINE_SUBSCRIBE_DELAY:-}" ]; then
    FAKESERVER_ARGS+=(--realtime-subscribe-delay "$C8Y_OFFLINE_SUBSCRIBE_DELAY")
fi
"$FAKESERVER" "${FAKESERVER_ARGS[@]}" >"$WORK_DIR/fakeserver.log" 2>&1 &
FAKESERVER_PID=$!
cleanup() {
    kill "$FAKESERVER_PID" 2>/dev/null || true
    rm -rf "$WORK_DIR"
    [ -z "${MQTT_DIR:-}" ] || rm -rf "$MQTT_DIR"
}
trap cleanup EXIT

HOST=""
for _ in $(seq 1 50); do
    HOST="$(sed -n 's/^C8Y_HOST=//p' "$WORK_DIR/fakeserver.log" | head -n1)"
    [ -n "$HOST" ] && break
    sleep 0.1
done
if [ -z "$HOST" ]; then
    echo "the fake server did not start" >&2
    cat "$WORK_DIR/fakeserver.log" >&2
    exit 1
fi
echo "Fake server: $HOST"

# Isolate the CLI from the user's sessions and settings: drop every C8Y_*
# variable of the caller's environment (e.g. C8Y_SETTINGS_PINENTRY would run
# the user's passphrase helper, such as a Touch ID prompt, when a test asks for
# the encryption passphrase), except the ones that configure this script.
for name in $(env | sed -n 's/^\(C8Y_[A-Za-z0-9_]*\)=.*/\1/p'); do
    case "$name" in
        C8Y_FAKESERVER|C8Y_OFFLINE_SUITE|C8Y_OFFLINE_TLS|C8Y_OFFLINE_SUBSCRIBE_DELAY) ;;
        *) unset "$name" ;;
    esac
done
export C8Y_SESSION_HOME="$WORK_DIR/session-home"
mkdir -p "$C8Y_SESSION_HOME"
# No extensions of the user's own installation (e.g. session providers)
export C8Y_SETTINGS_EXTENSIONS_DATADIR="$WORK_DIR/extensions"
export C8Y_SETTINGS_EXTENSIONS_SYSTEMDIRS="$WORK_DIR/extensions-system"
mkdir -p "$C8Y_SETTINGS_EXTENSIONS_DATADIR" "$C8Y_SETTINGS_EXTENSIONS_SYSTEMDIRS"
export C8Y_HOST="$HOST"
# The MQTT brokers of the fake server, and a private folder for the sockets of
# the shared connections (short: a socket path is limited to 103 bytes)
export C8Y_SETTINGS_MQTT_COREURL="$(sed -n 's/^MQTT_CORE_URL=//p' "$WORK_DIR/fakeserver.log" | head -n1)"
export C8Y_SETTINGS_MQTT_SERVICEURL="$(sed -n 's/^MQTT_SERVICE_URL=//p' "$WORK_DIR/fakeserver.log" | head -n1)"
MQTT_DIR="$(mktemp -d /tmp/mq.XXXXXX)"
export C8Y_MQTT_SOCKET_DIR="$MQTT_DIR"
export C8Y_TENANT=t12345
export C8Y_USER=admin
export C8Y_USERNAME=admin
export C8Y_PASSWORD=admin-pass
export C8Y_SETTINGS_CI=true
if [ "${C8Y_OFFLINE_TLS:-}" = 1 ]; then
    export C8Y_SETTINGS_DEFAULTS_INSECURE=true
fi

echo "Creating test data"
if ! "$SCRIPT_DIR/scripts/setup.sh" >"$WORK_DIR/setup.log" 2>&1 </dev/null; then
    echo "test data setup failed" >&2
    cat "$WORK_DIR/setup.log" >&2
    exit 1
fi

if [ "${C8Y_OFFLINE_SUITE:-auto}" = go ]; then
    cd "$ROOT_DIR"
    if [ $# -eq 0 ]; then
        set -- ./...
    fi
    go test "$@" </dev/null
elif [ "${C8Y_OFFLINE_SUITE:-auto}" = manual ] || [ "${C8Y_OFFLINE_SUITE:-auto}" = offline ]; then
    # offline: tests/offline, real requests which only run against the fake server
    base=manual
    [ "${C8Y_OFFLINE_SUITE}" = offline ] && base=offline
    folder="${1:-}"
    [ $# -gt 0 ] && shift
    cd "$SCRIPT_DIR"
    # Same as run-manual.sh: the test extensions (e.g. c8y-kitchensink) and no default page size
    export C8Y_SETTINGS_EXTENSIONS_DATADIR="$SCRIPT_DIR/testdata"
    export C8Y_SETTINGS_DEFAULTS_PAGESIZE=" "
    export TEST_SHELL=bash
    case "$folder" in
        extensions/*)
            # The extension tests use the test extensions (e.g. c8y-kitchensink)
            # under tests/testdata, and expect no default page size (see run-manual.sh)
            export C8Y_SETTINGS_EXTENSIONS_DATADIR="$SCRIPT_DIR/testdata"
            export C8Y_SETTINGS_DEFAULTS_PAGESIZE=" "
            ;;
    esac
    if [ -f "$base/$folder" ]; then
        commander test --config ./config.manual.yaml "$@" "$base/$folder" </dev/null
    else
        commander test --config ./config.manual.yaml "$@" --dir "$base/$folder" </dev/null
    fi
else
    "$SCRIPT_DIR/run-auto.sh" "$@" </dev/null
fi
