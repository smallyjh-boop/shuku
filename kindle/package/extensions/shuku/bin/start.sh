#!/bin/sh
# BusyBox-compatible launcher for Kindle Paperwhite 1 (5.6.1.1)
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
if [ -f "$SHUKU_DIR/autostart" ] && [ ! -f "$UPSTART_FILE" ]; then
    mntroot rw 2>/dev/null
    cat > "$UPSTART_FILE" << 'EOF'
start on started framework
script
    sleep 12
    if [ -f /mnt/us/shuku/autostart ] && [ -f /mnt/us/extensions/shuku/bin/start.sh ]; then
        /bin/sh /mnt/us/extensions/shuku/bin/start.sh kiosk
    fi
end script
EOF
    mntroot ro 2>/dev/null
    echo "Installed boot autostart: $UPSTART_FILE"
elif [ ! -f "$SHUKU_DIR/autostart" ] && [ -f "$UPSTART_FILE" ]; then
    mntroot rw 2>/dev/null
    rm -f "$UPSTART_FILE"
    mntroot ro 2>/dev/null
    echo "Removed boot autostart: $UPSTART_FILE"
fi

BIN="/mnt/us/extensions/shuku/bin/shuku-kindle"
echo "=== $(date) start.sh detached mode=$MODE ==="
eips -c 2>/dev/null
eips 2 2 "Starting Shuku ($MODE)..." 2>/dev/null

if [ ! -f "$SHUKU_DIR/config.json" ] && [ -f "/mnt/us/extensions/shuku/bin/config.example.json" ]; then
    cp "/mnt/us/extensions/shuku/bin/config.example.json" "$SHUKU_DIR/config.json"
fi

# Ensure Wi-Fi is awake
lipc-set-prop com.lab126.cmd wirelessEnable 1 2>/dev/null

if [ "$MODE" = "kiosk" ]; then
    sleep 1
    echo "Pausing Kindle UI processes..."
    killall -STOP cvm awesome pillow webreader Xorg 2>/dev/null
    sleep 1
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
    echo "Resuming Kindle UI processes..."
    eips -c 2>/dev/null
    eips 2 2 "Returning to Kindle..." 2>/dev/null
    killall -CONT Xorg awesome pillow webreader cvm 2>/dev/null
    sleep 1
    lipc-set-prop com.lab126.appmgrd start app://com.lab126.booklet.home 2>/dev/null
    sleep 1
    eips -f "" 2>/dev/null
fi
