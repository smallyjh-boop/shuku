#!/bin/sh
# BusyBox-compatible launcher for Kindle Paperwhite 1 (5.6.1.1 / Upstart)
# Exact KOReader Upstart strategy:
#   NEVER stop framework and NEVER SIGSTOP cvm (otherwise pmond watchdog reboots every few mins
#   and powerd blocks on power button!).
#   Pause ONLY awesome + hide status bar; shuku-kindle uses EVIOCGRAB for exclusive touch!

MODE="${1:-kiosk}"
SHUKU_DIR="/mnt/us/shuku"
LOG="$SHUKU_DIR/shuku.log"
UPSTART_FILE="/etc/upstart/shuku-kiosk.conf"
mkdir -p "$SHUKU_DIR/cache"

if [ "$2" != "detached" ]; then
    (
        trap '' HUP TERM INT
        /bin/sh "$0" "$MODE" detached
    ) </dev/null >>"$LOG" 2>&1 &
    exit 0
fi

trap '' HUP TERM INT

# Auto-sync boot autostart service according to flag file /mnt/us/shuku/autostart
if [ -f "$SHUKU_DIR/autostart" ]; then
    if [ ! -f "$UPSTART_FILE" ] || ! grep -q "shuku_no_autostart" "$UPSTART_FILE" 2>/dev/null; then
        mntroot rw 2>/dev/null
        cat > "$UPSTART_FILE" << 'EOF'
start on started framework
script
    i=0
    while [ "$i" -lt 45 ]; do
        APP=$(lipc-get-prop com.lab126.appmgrd activeApp 2>/dev/null)
        if [ -n "$APP" ]; then
            break
        fi
        sleep 2
        i=$((i + 2))
    done
    sleep 3
    if [ ! -f /tmp/shuku_no_autostart ] && [ -f /mnt/us/shuku/autostart ] && [ -f /mnt/us/extensions/shuku/bin/start.sh ]; then
        /bin/sh /mnt/us/extensions/shuku/bin/start.sh kiosk
    fi
end script
EOF
        mntroot ro 2>/dev/null
        echo "Updated boot autostart: $UPSTART_FILE"
    fi
elif [ ! -f "$SHUKU_DIR/autostart" ] && [ -f "$UPSTART_FILE" ]; then
    mntroot rw 2>/dev/null
    rm -f "$UPSTART_FILE"
    mntroot ro 2>/dev/null
    echo "Removed boot autostart: $UPSTART_FILE"
fi

BIN="/mnt/us/extensions/shuku/bin/shuku-kindle"
echo "=== $(date) start.sh detached mode=$MODE ==="
eips -c 2>/dev/null
eips 2 2 "Starting Shuku..." 2>/dev/null

if [ ! -f "$SHUKU_DIR/config.json" ] && [ -f "/mnt/us/extensions/shuku/bin/config.example.json" ]; then
    cp "/mnt/us/extensions/shuku/bin/config.example.json" "$SHUKU_DIR/config.json"
fi

# Ensure Wi-Fi is awake
lipc-set-prop com.lab126.cmd wirelessEnable 1 2>/dev/null

if [ "$MODE" = "kiosk" ]; then
    # Hide Kindle top status bar and pause ONLY awesome (keep cvm, pillow, powerd 100% alive!)
    lipc-set-prop com.lab126.pillow interrogatePillow '{"pillowId": "default_status_bar", "function": "nativeBridge.hideMe();"}' 2>/dev/null
    sleep 1
    echo "Pausing awesome ONLY (cvm + pillow + powerd stay alive)..."
    killall -STOP awesome 2>/dev/null
fi

chmod +x "$BIN" 2>/dev/null
echo "Launching $BIN ..."
"$BIN" -config "$SHUKU_DIR/config.json"
RC=$?
echo "=== $(date) shuku-kindle exited rc=$RC ==="
if [ "$RC" -ne 0 ]; then
    eips 2 4 "Shuku exited rc=$RC (see shuku/shuku.log)" 2>/dev/null
    sleep 3
fi

if [ "$MODE" = "kiosk" ]; then
    echo "Resuming awesome..."
    touch /tmp/shuku_no_autostart
    killall -CONT awesome 2>/dev/null
    lipc-set-prop com.lab126.pillow interrogatePillow '{"pillowId": "default_status_bar", "function": "nativeBridge.showMe();"}' 2>/dev/null
    lipc-set-prop com.lab126.appmgrd start app://com.lab126.booklet.home 2>/dev/null
    sleep 1
    eips -f "" 2>/dev/null
fi
