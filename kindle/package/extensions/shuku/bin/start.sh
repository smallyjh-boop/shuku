#!/bin/sh
# Shuku Kindle Paperwhite 1 Launcher
# Mode: "kiosk" stops Amazon framework/pillow to free ~150MB RAM and give full screen control.

MODE="${1:-kiosk}"
SHUKU_DIR="/mnt/us/shuku"
BIN="/mnt/us/extensions/shuku/bin/shuku-kindle"
LOG="$SHUKU_DIR/shuku.log"

mkdir -p "$SHUKU_DIR/cache"
if [ ! -f "$SHUKU_DIR/config.json" ] && [ -f "/mnt/us/extensions/shuku/bin/config.example.json" ]; then
    cp "/mnt/us/extensions/shuku/bin/config.example.json" "$SHUKU_DIR/config.json"
fi

# Ensure Wi-Fi is awake
lipc-set-prop com.lab126.cmd wirelessEnable 1 2>/dev/null

if [ "$MODE" = "kiosk" ]; then
    # Stop heavy Amazon Java UI framework & pillow to save RAM and prevent screen fights
    /etc/init.d/framework stop 2>/dev/null || stop framework 2>/dev/null
    stop pillow 2>/dev/null
    stop webreader 2>/dev/null
    sleep 1
fi

chmod +x "$BIN" 2>/dev/null
"$BIN" -config "$SHUKU_DIR/config.json" >> "$LOG" 2>&1

if [ "$MODE" = "kiosk" ]; then
    # Restore Amazon framework when user taps "退出"
    start pillow 2>/dev/null
    /etc/init.d/framework start 2>/dev/null || start framework 2>/dev/null
fi
