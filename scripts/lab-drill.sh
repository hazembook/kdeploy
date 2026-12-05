#!/usr/bin/env bash
# lab-drill.sh — prove `kdeploy lab apply` and `kdeploy lab destroy` work
# without touching a real VM, libvirt network, or the user's real state.
#
#   make lab-drill
#
# The drill uses:
#   - a disposable HOME, XDG config, and XDG state under a temp directory
#   - fake virsh / virt-install / qemu-img / cloud-localds / id / sudo
#   - 127.0.0.1 as the lab IP, so the SSH wait needs a local sshd on port 22
#
# It asserts that apply creates the state, overlay, seed ISO, SSH alias, lab
# network, and UFW route rule, and that destroy removes every one of them. It
# fakes sudo and never touches a real VM, network, or firewall.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
BIN="${KDEPLOY_BIN:-$ROOT/bin/kdeploy}"

if [[ ! -x "$BIN" ]]; then
  echo "lab-drill: $BIN is missing; run 'make build' first" >&2
  exit 2
fi

# The SSH wait dials <lab IP>:22. 127.0.0.1 is the only safe fake address, so
# require a local listener rather than waiting two minutes and warning.
if ! (exec 3<>/dev/tcp/127.0.0.1/22) 2>/dev/null; then
  echo "lab-drill: no listener on 127.0.0.1:22." >&2
  echo "lab-drill: the drill uses 127.0.0.1 as the lab IP; start sshd or run 'go test ./...' instead." >&2
  exit 2
fi

TMPDIR_BASE="${TMPDIR:-/tmp}"
case "$TMPDIR_BASE" in
  /var/*|/srv/*|/opt/*)
    echo "lab-drill: TMPDIR=$TMPDIR_BASE is under a privileged path; use a user-owned TMPDIR" >&2
    echo "lab-drill: for example TMPDIR=\"\$HOME\" make lab-drill" >&2
    exit 2
    ;;
esac
DRILL_ROOT="$(mktemp -d "$TMPDIR_BASE/kdeploy-lab-drill.XXXXXX")"
DRILL_LOG="$DRILL_ROOT/commands.log"
DRILL_STATE="$DRILL_ROOT/fake-libvirt"
UFW_BRIDGE=virbr-drill
UFW_RULES="$DRILL_ROOT/ufw-rules"
export HOME="$DRILL_ROOT/home"
export XDG_CONFIG_HOME="$HOME/.config"
export XDG_STATE_HOME="$DRILL_ROOT/state"
export USER=drill
export DRILL_LOG DRILL_STATE UFW_BRIDGE UFW_RULES
export PATH="$DRILL_ROOT/bin:$PATH"

cleanup() {
  if [[ "${KEEP_DRILL:-0}" == "1" ]]; then
    echo "lab-drill: kept $DRILL_ROOT"
  else
    rm -rf "$DRILL_ROOT"
  fi
}
trap cleanup EXIT

fail() {
  echo "lab-drill: $*" >&2
  for log in "$DRILL_ROOT/apply.log" "$DRILL_ROOT/destroy.log"; do
    [[ -f "$log" ]] || continue
    echo "--- $log ---" >&2
    sed -n '1,120p' "$log" >&2
  done
  if [[ -f "$DRILL_LOG" ]]; then
    echo "--- $DRILL_LOG ---" >&2
    sed -n '1,120p' "$DRILL_LOG" >&2
  fi
  exit 1
}

mkdir -p "$DRILL_ROOT/bin" "$DRILL_ROOT/images" "$DRILL_ROOT/storage" "$DRILL_STATE" \
  "$XDG_CONFIG_HOME/kdeploy/labs"

# --- fakes -----------------------------------------------------------------
# id: make NeedsSudo() return false, so nothing is prefixed with sudo.
cat >"$DRILL_ROOT/bin/id" <<'EOF'
#!/bin/sh
if [ "${1:-}" = "-nG" ]; then
  echo "drill libvirt"
  exit 0
fi
exec /usr/bin/id "$@"
EOF

# sudo: allow only `ufw`, because firewall cleanup is part of what the drill
# proves. Any other privileged path is a hard stop and fails loudly.
cat >"$DRILL_ROOT/bin/sudo" <<'EOF'
#!/bin/sh
echo "sudo $*" >> "$DRILL_LOG"
if [ "${1:-}" = "ufw" ]; then
  shift
  exec ufw "$@"
fi
echo "refusing sudo: $*" >> "$DRILL_LOG"
echo "lab-drill: refusing sudo: $*" >&2
exit 99
EOF

cat >"$DRILL_ROOT/bin/ufw" <<'EOF'
#!/bin/sh
echo "ufw $*" >> "$DRILL_LOG"
case "$*" in
  status)
    echo "Status: active"
    if [ -f "$UFW_RULES" ]; then cat "$UFW_RULES"; fi
    ;;
  "route allow in on $UFW_BRIDGE")
    printf 'Anywhere on %s ALLOW FWD Anywhere on %s\n' "$UFW_BRIDGE" "$UFW_BRIDGE" > "$UFW_RULES"
    echo "Rule added"
    ;;
  "route delete allow in on $UFW_BRIDGE")
    rm -f "$UFW_RULES"
    echo "Rule deleted"
    ;;
  *)
    echo "ufw: unexpected: $*" >&2
    exit 1
    ;;
esac
EOF

cat >"$DRILL_ROOT/bin/virsh" <<'EOF'
#!/bin/sh
echo "virsh $*" >> "$DRILL_LOG"
case "${1:-}" in
  list)
    exit 0
    ;;
  net-info)
    if [ "${2:-}" = "default" ]; then
      echo "Name: default"
      echo "Active: yes"
      exit 0
    fi
    [ -f "$DRILL_STATE/network-${2:-}" ] || exit 1
    echo "Name: ${2:-}"
    echo "Active: yes"
    exit 0
    ;;
  dominfo)
    [ -f "$DRILL_STATE/domain-${2:-}" ] && exit 0 || exit 1
    ;;
  destroy|undefine)
    rm -f "$DRILL_STATE/domain-${2:-}"
    exit 0
    ;;
  net-define)
    name="$(sed -n 's:.*<name>\([^<]*\)</name>.*:\1:p' "${2:-}" | head -n 1)"
    [ -n "$name" ] && : > "$DRILL_STATE/network-$name"
    exit 0
    ;;
  net-start|net-autostart|net-destroy)
    exit 0
    ;;
  net-undefine)
    rm -f "$DRILL_STATE/network-${2:-}"
    exit 0
    ;;
  net-dumpxml)
    echo "<network><bridge name='$UFW_BRIDGE'/></network>"
    exit 0
    ;;
  *)
    exit 0
    ;;
esac
EOF

cat >"$DRILL_ROOT/bin/virt-install" <<'EOF'
#!/bin/sh
echo "virt-install $*" >> "$DRILL_LOG"
name=""
while [ $# -gt 0 ]; do
  case "$1" in
    --name)
      name="${2:-}"
      shift 2
      ;;
    *)
      shift
      ;;
  esac
done
[ -n "$name" ] && : > "$DRILL_STATE/domain-$name"
exit 0
EOF

cat >"$DRILL_ROOT/bin/qemu-img" <<'EOF'
#!/bin/sh
echo "qemu-img $*" >> "$DRILL_LOG"
case "${1:-}" in
  info)
    echo "file format: qcow2"
    ;;
  create)
    prev=""
    for arg in "$@"; do
      if [ "$prev" = "-b" ]; then
        prev="$arg"
        continue
      fi
      case "$arg" in
        *.qcow2|*.img) : > "$arg" ;;
      esac
      prev="$arg"
    done
    ;;
esac
exit 0
EOF

cat >"$DRILL_ROOT/bin/cloud-localds" <<'EOF'
#!/bin/sh
echo "cloud-localds $*" >> "$DRILL_LOG"
out="${1:-}"
if [ "${1:-}" = "-N" ]; then
  out="${3:-}"
fi
[ -n "$out" ] && : > "$out"
exit 0
EOF

chmod +x "$DRILL_ROOT/bin/"*

# --- fixtures --------------------------------------------------------------
# An empty qcow2 is enough: qemu-img is faked and never reads the backing file.
: >"$DRILL_ROOT/images/rocky9.qcow2"

cat >"$DRILL_ROOT/kdeploy.conf" <<EOF
IMAGE_PATH=$DRILL_ROOT/images
STORAGE_PATH=$DRILL_ROOT/storage
DEFAULT_PASSWORD=drill
EOF

# A custom profile keeps the drill independent of the shipped lab profiles. The
# lab network exists so apply adds a ufw rule and destroy has to remove it;
# 127.0.0.1/8 keeps the SSH wait pointed at the host's sshd.
cat >"$XDG_CONFIG_HOME/kdeploy/labs/demo-local.yaml" <<'EOF'
version: 1
name: demo-local
description: fake lab drill profile
network:
  name: drill-net
  mode: nat
  subnet: 127.0.0.0/8
  gateway: 127.0.0.1
  dhcp: false
nodes:
  - name: drill1
    image: rocky9
    cpus: 1
    ram: 512
    disks:
      - 1G
    nics:
      - network: drill-net
        ip: 127.0.0.1/8
    runcmd:
      - "echo lab-drill"
EOF

STATE_FILE="$XDG_STATE_HOME/kdeploy/labs/demo-local.json"
OVERLAY="$DRILL_ROOT/storage/drill1.qcow2"
SEED="$DRILL_ROOT/storage/drill1-seed.iso"
SSH_CONFIG="$HOME/.ssh/kdeploy.d/drill1.conf"
DOMAIN="$DRILL_STATE/domain-drill1"
NETWORK_STATE="$DRILL_STATE/network-drill-net"

# --- apply -----------------------------------------------------------------
if ! "$BIN" lab apply demo-local --yes --config "$DRILL_ROOT/kdeploy.conf" \
  >"$DRILL_ROOT/apply.log" 2>&1; then
  fail "lab apply failed"
fi

[[ -f "$STATE_FILE" ]] || fail "apply did not write $STATE_FILE"
[[ -f "$OVERLAY" ]] || fail "apply did not create the overlay"
[[ -f "$SEED" ]] || fail "apply did not create the seed ISO"
[[ -f "$SSH_CONFIG" ]] || fail "apply did not write the SSH alias"
[[ -f "$DOMAIN" ]] || fail "apply did not call virt-install with --name"
[[ -f "$NETWORK_STATE" ]] || fail "apply did not define the lab network"
[[ -s "$UFW_RULES" ]] || fail "apply did not add the firewall rule"
grep -q "ufw route allow in on $UFW_BRIDGE" "$DRILL_LOG" \
  || fail "apply did not call ufw route allow"
grep -q 'cloud-localds' "$DRILL_LOG" || fail "cloud-localds was not called"
grep -q 'qemu-img' "$DRILL_LOG" || fail "qemu-img was not called"
"$BIN" lab list --config "$DRILL_ROOT/kdeploy.conf" | grep -q 'demo-local.*yes' \
  || fail "lab list does not report the lab as applied"

# --- destroy ---------------------------------------------------------------
if ! "$BIN" lab destroy demo-local --yes --config "$DRILL_ROOT/kdeploy.conf" \
  >"$DRILL_ROOT/destroy.log" 2>&1; then
  fail "lab destroy failed"
fi

[[ ! -f "$STATE_FILE" ]] || fail "destroy left the state file"
[[ ! -f "$OVERLAY" ]] || fail "destroy left the overlay"
[[ ! -f "$SEED" ]] || fail "destroy left the seed ISO"
[[ ! -f "$SSH_CONFIG" ]] || fail "destroy left the SSH alias"
[[ ! -f "$DOMAIN" ]] || fail "destroy left the fake domain"
[[ ! -f "$NETWORK_STATE" ]] || fail "destroy left the lab network"
[[ ! -f "$UFW_RULES" ]] || fail "destroy left the firewall rule"
grep -q "ufw route delete allow in on $UFW_BRIDGE" "$DRILL_LOG" \
  || fail "destroy did not remove the firewall rule"
grep -q 'virsh net-undefine drill-net' "$DRILL_LOG" \
  || fail "destroy did not undefine the lab network"
[[ -z "$(ls -A "$DRILL_ROOT/storage")" ]] || fail "destroy left files in storage"
"$BIN" lab list --config "$DRILL_ROOT/kdeploy.conf" | grep -q 'demo-local.*no' \
  || fail "lab list still reports the lab as applied"

if grep -q 'refusing sudo' "$DRILL_LOG"; then
  fail "a code path attempted sudo"
fi

echo "lab-drill: OK - apply, state, SSH alias, network, firewall rule, and destroy all verified"
