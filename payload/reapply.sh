#!/bin/sh
# Djinn re-apply — idempotent boot hook. Restores root/SSH access and seeds a
# self-contained kit on the persistent /data partition so that access survives
# an official Engine OS update (which replaces the rootfs but leaves /data).
#
# Two layers cooperate:
#   * BAKED: shipped in our modded rootfs at /opt/djinn/. Runs on the first boot
#     of our image via /etc/systemd/system/djinn-reapply.service.
#   * RUNTIME (/data): this script seeds /data/system/djinn/ + installs a copy of
#     itself and an enablement unit into the /etc overlay's systemd/ subtree
#     (which the boot-wipe does NOT touch). After a stock reflash, the overlay
#     unit re-invokes /data/system/djinn/reapply.sh and access is restored.
#
# Design rule: NEVER fail the boot. Every write is guarded; the script always
# exits 0. Ordering (see the unit) guarantees this runs AFTER the overlay
# boot-wipe and BEFORE sshd, so writes into /etc land post-wipe and stick.
set -u

DJINN_DATA=/data/system/djinn
OVL=/data/system/etc/overlay          # upperdir of the /etc overlay
OVL_SYS="$OVL/systemd/system"          # persists the boot-wipe (systemd/ untouched)
BAKED=/opt/djinn                        # present only on our modded image
SSHD_UNIT=/usr/lib/systemd/system/sshd.service

log() { logger -t djinn-reapply "$*" 2>/dev/null || true; }
log "starting re-apply (source=$0)"

# --- 0. Seed the persistent kit on /data (idempotent) --------------------
mkdir -p "$DJINN_DATA" 2>/dev/null || true
# Payload (key + root hash): prefer an existing /data copy; else seed from baked.
for f in authorized_keys root.hash; do
  if [ ! -s "$DJINN_DATA/$f" ] && [ -s "$BAKED/$f" ]; then
    cp -f "$BAKED/$f" "$DJINN_DATA/$f" 2>/dev/null || true
  fi
done
# Self-copy so the /data unit has a script to run after a stock update.
if [ ! -s "$DJINN_DATA/reapply.sh" ] || ! cmp -s "$0" "$DJINN_DATA/reapply.sh" 2>/dev/null; then
  cp -f "$0" "$DJINN_DATA/reapply.sh" 2>/dev/null || true
fi
chmod 700 "$DJINN_DATA/reapply.sh" 2>/dev/null || true
chmod 600 "$DJINN_DATA/authorized_keys" "$DJINN_DATA/root.hash" 2>/dev/null || true

# --- 1. Install re-apply + sshd enablement into the /etc OVERLAY ----------
# The systemd/ subtree of the overlay is NOT wiped, so a unit + its wants
# symlink placed here survive both the per-boot tmpfiles wipe AND a stock
# rootfs reflash. The overlay unit points at the /data copy of this script.
mkdir -p "$OVL_SYS/multi-user.target.wants" 2>/dev/null || true
if [ ! -s "$OVL_SYS/djinn-reapply.service" ]; then
  cat > "$OVL_SYS/djinn-reapply.service" <<EOF 2>/dev/null || true
[Unit]
Description=Djinn access re-apply (from /data; survives official updates)
DefaultDependencies=no
RequiresMountsFor=/data /etc /var
After=etc.mount var.mount data.mount local-fs.target
Before=sshd.service
Wants=sshd.service
Conflicts=shutdown.target

[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=$DJINN_DATA/reapply.sh
SuccessExitStatus=0

[Install]
WantedBy=multi-user.target
EOF
fi
ln -sf ../djinn-reapply.service "$OVL_SYS/multi-user.target.wants/djinn-reapply.service" 2>/dev/null || true
# Re-enable sshd across a stock update (the sshd.service unit ships in stock too).
ln -sf "$SSHD_UNIT" "$OVL_SYS/multi-user.target.wants/sshd.service" 2>/dev/null || true

# --- 2. Re-apply ACCESS into the live /etc (overlay upper, post-wipe) -----
# 2a. Point sshd at the persistent authorized_keys (the /etc/ssh overlay dir is
#     wiped every boot, so this drop-in must be rewritten here each time).
mkdir -p /etc/ssh/sshd_config.d 2>/dev/null || true
cat > /etc/ssh/sshd_config.d/20-djinn.conf <<EOF 2>/dev/null || true
# Djinn — read root's key from the persistent /data partition (survives updates)
# and keep the stock per-home location as a fallback.
AuthorizedKeysFile $DJINN_DATA/authorized_keys .ssh/authorized_keys
PermitRootLogin prohibit-password
EOF
chmod 644 /etc/ssh/sshd_config.d/20-djinn.conf 2>/dev/null || true

# 2b. Restore root's password hash (UART console lifeline). Rewrite root's field
#     in the merged /etc/shadow; writing creates a copy-up in the overlay upper.
if [ -s "$DJINN_DATA/root.hash" ] && [ -r /etc/shadow ]; then
  HASH=$(cat "$DJINN_DATA/root.hash" 2>/dev/null)
  if [ -n "$HASH" ] && grep -q '^root:' /etc/shadow 2>/dev/null; then
    if awk -v h="$HASH" -F: 'BEGIN{OFS=":"} $1=="root"{$2=h} {print}' /etc/shadow > /etc/shadow.djinn 2>/dev/null; then
      cat /etc/shadow.djinn > /etc/shadow 2>/dev/null || true
      chmod 640 /etc/shadow 2>/dev/null || true
    fi
    rm -f /etc/shadow.djinn 2>/dev/null || true
  fi
fi

# 2c. Convenience: also drop the key into /root/.ssh when writable (our image;
#     on a stock rootfs /root is read-only, so this is a best-effort no-op).
if [ -s "$DJINN_DATA/authorized_keys" ]; then
  mkdir -p /root/.ssh 2>/dev/null && chmod 700 /root/.ssh 2>/dev/null || true
  if [ -w /root/.ssh ] 2>/dev/null; then
    cp -f "$DJINN_DATA/authorized_keys" /root/.ssh/authorized_keys 2>/dev/null || true
    chmod 600 /root/.ssh/authorized_keys 2>/dev/null || true
  fi
fi

# --- 3. Make sure sshd is enabled + running now --------------------------
systemctl daemon-reload 2>/dev/null || true
systemctl enable sshd.service 2>/dev/null || true
systemctl start sshd.service 2>/dev/null || true

log "re-apply complete"
exit 0
