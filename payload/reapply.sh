#!/bin/sh
# Djinn re-apply — idempotent boot hook. Restores root/SSH access on every boot
# of our modded image and seeds a self-contained kit on the persistent /data
# partition.
#
# Two layers cooperate:
#   * BAKED (reliable): shipped in our modded rootfs at /opt/djinn/. Enabled by a
#     symlink baked into the LOWER rootfs (/etc/systemd/system/...wants), so the
#     device's systemd sees it at every boot of our image and re-applies access
#     after the per-boot overlay wipe. This is the layer we depend on.
#   * RUNTIME (/data, UNVERIFIED self-heal): this script also installs a copy of
#     itself + an enablement unit into the /etc overlay's systemd/ subtree (which
#     the boot-wipe does NOT erase). The INTENT is that after an official update
#     replaces the rootfs, the overlay unit re-invokes /data/system/djinn/reapply.sh.
#     CAVEAT: this deck has no initramfs and nothing issues `systemctl daemon-reload`
#     after the /etc overlay mounts, so a fresh systemd coldplugs multi-user.target.wants
#     from the STOCK lower /etc and may NEVER schedule an overlay-only unit. The files
#     survive the wipe on disk, but being scheduled by systemd is unproven and likely
#     fails. Treat re-flashing the modded image as the real post-update recovery
#     (see RUNBOOK.md "Recovery"). This layer is boot-gated to Phase 4 to confirm.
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
# rootfs reflash *on disk*. Whether the device's systemd will actually SCHEDULE
# an overlay-only unit after a stock update is UNPROVEN (no initramfs, no post-
# mount daemon-reload) — see the header CAVEAT. Best-effort insurance only.
mkdir -p "$OVL_SYS/multi-user.target.wants" 2>/dev/null || true
if [ ! -s "$OVL_SYS/djinn-reapply.service" ]; then
  cat > "$OVL_SYS/djinn-reapply.service" <<EOF 2>/dev/null || true
[Unit]
Description=Djinn access re-apply (from /data; survives official updates)
DefaultDependencies=no
RequiresMountsFor=/data /etc /var
After=etc.mount var.mount data.mount local-fs.target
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
# Djinn — read root's key from the persistent /data partition first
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

# --- 3. Nudge the services we care about (NO daemon-reload!) --------------
# CRITICAL: do NOT run `systemctl daemon-reload` or `systemctl enable` here.
# This hook runs early in boot, and a daemon-reload mid-boot DROPS start jobs
# that systemd has queued but not yet run — which silently killed connman
# (and therefore Wi-Fi) on every boot: connman is ordered late (After dbus /
# network-pre / sysusers), so its job was still pending when our reload hit,
# and the reload deleted it. sshd only survived because we explicitly started
# it afterward. Fix: no reload; sshd is already enabled via its baked
# multi-user.target.wants symlink (coldplugged) and starts on its own. We just
# nudge sshd + connman with a non-blocking start (respects their ordering) as
# belt-and-suspenders — no reload, so no queued job is ever dropped.
systemctl start --no-block sshd.service 2>/dev/null || true
systemctl start --no-block connman.service 2>/dev/null || true

log "re-apply complete"
exit 0
