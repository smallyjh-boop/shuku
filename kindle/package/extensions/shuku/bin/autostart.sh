#!/bin/sh
# Enable or disable auto-starting Shuku on Kindle Paperwhite 1 boot (via /etc/upstart)
ACTION="$1"
UPSTART_FILE="/etc/upstart/shuku-kiosk.conf"

mntroot rw 2>/dev/null
if [ "$ACTION" = "enable" ]; then
cat > "$UPSTART_FILE" << 'EOF'
start on started framework
script
    sleep 6
    if [ -x /mnt/us/extensions/shuku/bin/start.sh ]; then
        /mnt/us/extensions/shuku/bin/start.sh kiosk
    fi
end script
EOF
    eips 2 38 "Shuku autostart ENABLED"
else
    rm -f "$UPSTART_FILE"
    eips 2 38 "Shuku autostart DISABLED"
fi
mntroot ro 2>/dev/null
