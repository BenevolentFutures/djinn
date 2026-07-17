#!/bin/sh
# Djinn Phase 5 — on-device recon (READ-ONLY, non-destructive).
# Does NOT stop engine.service or write anything. Resolves the four unknowns that
# gate the screen-takeover + input + transport build:
#   1) display path (DRM/KMS vs fbdev) + panel geometry
#   2) which /dev/input/event* is the touchscreen
#   3) the internal MIDI port carrying the physical controls
#   4) whether the running kernel exposes a USB gadget (HID/CDC) role
# Run it on the deck:  ssh -i ~/.gregorovich/djinn/id_djinn root@<deck-ip> 'sh -s' < tools/phase5_recon.sh
set -u
sec(){ printf '\n========== %s ==========\n' "$1"; }
have(){ command -v "$1" >/dev/null 2>&1; }

sec "SYSTEM"
uname -a
cat /proc/device-tree/compatible 2>/dev/null | tr '\0' ' '; echo
cat /sys/firmware/devicetree/base/inmusic,product-code 2>/dev/null; echo
echo "uptime:"; uptime
echo "engine.service:"; systemctl is-active engine.service 2>/dev/null

sec "1a. DISPLAY — DRM / KMS"
ls -l /dev/dri/ 2>/dev/null || echo "no /dev/dri"
for c in /sys/class/drm/card*/; do
  [ -d "$c" ] || continue
  echo "-- $c"; cat "$c/device/uevent" 2>/dev/null | grep -i driver
done
for s in /sys/class/drm/*/status; do
  [ -f "$s" ] && echo "$s = $(cat "$s")"
done
have modetest && echo "(modetest present)" || echo "(no modetest)"

sec "1b. DISPLAY — legacy framebuffer"
ls -l /dev/fb* 2>/dev/null || echo "no /dev/fb*"
have fbset && fbset -i 2>/dev/null
for f in /sys/class/graphics/fb0/virtual_size /sys/class/graphics/fb0/bits_per_pixel /sys/class/graphics/fb0/stride /sys/class/graphics/fb0/name; do
  [ -f "$f" ] && echo "$f = $(cat "$f")"
done

sec "2. INPUT DEVICES (find the touchscreen)"
cat /proc/bus/input/devices 2>/dev/null
echo "-- event nodes --"; ls -l /dev/input/ 2>/dev/null
have evtest && echo "(evtest present)" || echo "(no evtest — read raw with the Go reader)"

sec "3. MIDI (internal control bus)"
have aconnect && aconnect -l 2>/dev/null || echo "no aconnect"
have amidi && amidi -l 2>/dev/null || echo "no amidi"
ls -l /dev/snd/ 2>/dev/null

sec "4. USB GADGET / PERIPHERAL ROLE"
echo "-- UDC (device-controllers available) --"
ls -l /sys/class/udc/ 2>/dev/null || echo "no /sys/class/udc (no peripheral role exposed)"
echo "-- configfs gadget support --"
ls -l /sys/kernel/config/ 2>/dev/null || echo "no /sys/kernel/config mounted"
ls /sys/kernel/config/usb_gadget/ 2>/dev/null && echo "(usb_gadget configfs present)"
echo "-- dwc2/dwc3 OTG mode --"
for u in /sys/devices/platform/*usb*/dr_mode /sys/devices/platform/*dwc*/dr_mode; do
  [ -f "$u" ] && echo "$u = $(cat "$u")"
done
echo "-- kernel config (HID/CDC gadget functions) --"
if [ -f /proc/config.gz ]; then
  zcat /proc/config.gz 2>/dev/null | grep -iE 'CONFIG_USB_(CONFIGFS|GADGET|G_HID|F_HID|F_ ?ECM|CONFIGFS_F_HID|DWC2|DWC3)' | head -40
else
  echo "no /proc/config.gz"
  lsmod 2>/dev/null | grep -iE 'g_hid|libcomposite|usb_f_|dwc2|dwc3' || echo "(no relevant modules loaded)"
  ls /lib/modules/$(uname -r)/kernel/drivers/usb/gadget 2>/dev/null || echo "(no gadget modules on disk)"
fi

sec "5. TOOLCHAIN / RUNTIME (confirm build model)"
echo "-- interpreters --"
for b in python python3 node lua perl qml qmlscene; do have "$b" && echo "FOUND: $b -> $(command -v $b)"; done
echo "-- libc / loader (cross-compile target) --"
ls -l /lib/ld-* /lib/libc.so* /usr/lib/libc.so* 2>/dev/null | head
echo "-- Qt runtime on device --"
ls /usr/qt/lib 2>/dev/null | grep -i 'libQt6Core' | head
echo "-- disk headroom (for our payload) --"
df -h / /data /media 2>/dev/null

sec "DONE"
echo "recon complete — read-only, engine untouched."
