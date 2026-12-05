# Lab runbook

> **Run this from the document, with no agent and no conversation.** Every
> command below is copy-pasteable; the expected output tells you whether it
> worked.

This runbook covers the embedded lab profiles:

| Profile | What it builds |
|---|---|
| `rhcsa-ch01` | `server1` + `server2` on a private `192.168.0.0/24`, with server2's data disks |
| `prolug-lac` | One Rocky 9 lab box |
| `prolug-automation` | `controlplane`, `node01`, `node02` on `192.168.56.0/24` |
| `prolug-k8s` | `controlplane`, `node01` on `192.168.57.0/24` |

The profiles provision **environments**, not exercises. Partitioning, hostname
and IP changes, package work, and the Kubernetes install remain manual practice.

---

## 1. Prerequisites

On the host:

```bash
kdeploy check
```

Expected: every check passes. If not, `kdeploy check --install` installs the
missing packages on supported distributions.

Also confirm:

```bash
virsh net-list --all
ls -lh ~/VM/cloud_images
ssh-keygen -lf ~/.ssh/id_ed25519.pub
```

You need:

- KVM enabled and the `libvirt` group (or sudo for `virsh`/`virt-install`).
- A Rocky 9 cloud image whose filename contains `rocky` and `9`.
- No host route or libvirt network already using the lab subnets
  (`192.168.0.0/24`, `192.168.56.0/24`, `192.168.57.0/24`).
- At least 20 GB free in the VM storage path for `rhcsa-ch01`.

Download the image if needed:

```bash
kdeploy download rocky9
```

---

## 2. Build and install the Go binary

`./kdeploy` in the repository root is the **legacy bash script** (v3.4). The
Go CLI is `bin/kdeploy`; install it over the stale PATH binary:

```bash
make build
install -m 755 bin/kdeploy ~/.local/bin/kdeploy
kdeploy --version
kdeploy lab list
```

Expected version shape: `kdeploy version v0.1.0-...`. Expected `lab list`:

```text
Profile            Nodes  Network         Applied  Description
prolug-automation  3      prolug-auto     no       ...
prolug-k8s         2      prolug-k8s      no       ...
prolug-lac         1      default (dhcp)  no       ...
rhcsa-ch01         2      rhcsa-lab       no       ...
```

If `kdeploy lab` says `unknown command`, the PATH binary is still old. Re-run
the `install` line and check `command -v kdeploy`.

---

## 3. Inspect a profile

```bash
kdeploy lab show rhcsa-ch01
```

Expected: a node table with `server1`, `server2`, images, CPU/RAM, disks, and
NICs. `server2` shows `20G, 250M, 250M, 250M, 250M, 5G`.

---

## 4. Apply the RHCSA chapter 1 lab

Interactive (review, then confirm):

```bash
kdeploy lab apply rhcsa-ch01
```

Non-interactive:

```bash
kdeploy lab apply rhcsa-ch01 --yes
```

The run creates:

- libvirt network `rhcsa-lab` on `192.168.0.0/24`, no DHCP;
- `server1`: 2 vCPU, 2048 MB, 20 GB overlay, NICs `default` and
  `rhcsa-lab` at `192.168.0.110/24`;
- `server2`: the same base plus four 250 MB and one 5 GB data disks, at
  `192.168.0.120/24`;
- SSH aliases `server1`, `server1-root`, `server2`, `server2-root` under
  `~/.ssh/kdeploy.d/`;
- state at `~/.local/state/kdeploy/labs/rhcsa-ch01.json` (or
  `$XDG_STATE_HOME/kdeploy/labs/`).

Expected tail:

```text
Lab ready
Lab:      rhcsa-ch01
Network:  rhcsa-lab
Node     IP             SSH
server1  192.168.0.110  ssh server1
server2  192.168.0.120  ssh server2
```

### Verify

```bash
virsh list --all
virsh net-list --all
virsh net-dumpxml rhcsa-lab | grep -E 'bridge|ip address'
```

```bash
ssh server1 'hostname; ip -br addr; lsblk'
ssh server2 'hostname; ip -br addr; lsblk'
```

Expected: the lab NIC on each node carries `192.168.0.110/24` and
`192.168.0.120/24`; `server2` has five extra disks (`vdb` through `vdf`).
The `default` NIC is for internet access.

If SSH is not ready yet, wait a minute and retry, or use the console:

```bash
kdeploy console server1
```

The book's Chapter 1 work (partitioning, filesystems, mounts) starts here and
is intentionally manual.

---

## 5. ProLUG labs

```bash
kdeploy lab apply prolug-lac
kdeploy lab apply prolug-automation
kdeploy lab apply prolug-k8s
```

Expected:

- `prolug-lac`: one `prolug-lac` VM on the `default` network.
- `prolug-automation`: `controlplane`, `node01`, `node02` on
  `192.168.56.0/24`, with `/etc/hosts` entries.
- `prolug-k8s`: `controlplane`, `node01` on `192.168.57.0/24`, with
  `/etc/hosts` entries.

The profiles do not install Kubernetes, container runtimes, or course
packages. They give you the nodes and the name resolution; the course work is
the exercise.

---

## 6. Reuse the host's existing `rhcsa-net`

The host may already have a `rhcsa-net` network on `172.16.1.0/24`. To use it
instead of creating `rhcsa-lab`, from the repository root, copy the embedded
profile and edit it:

```bash
mkdir -p ~/.config/kdeploy/labs
cp pkg/lab/profiles/rhcsa-ch01.yaml ~/.config/kdeploy/labs/rhcsa-ch01.yaml
$EDITOR ~/.config/kdeploy/labs/rhcsa-ch01.yaml
```

Change the network block and the static addresses:

```yaml
network:
  name: rhcsa-net
  mode: nat
  subnet: 172.16.1.0/24
  gateway: 172.16.1.1
  dhcp: false
```

Then set `server1` to `172.16.1.110/24` and `server2` to `172.16.1.120/24`
on the `rhcsa-net` NIC. Keep the existing MACs (`...:13` and `...:12`) so the
addresses stay deterministic.

`lab apply` reuses an existing network and records
`network_created: false`, so `lab destroy` will **not** remove `rhcsa-net`.

---

## 7. Replace, keep, and destroy

Recreate VMs that already exist:

```bash
kdeploy lab apply rhcsa-ch01 --replace
```

Keep a partially created lab for debugging:

```bash
kdeploy lab apply rhcsa-ch01 --keep-on-failure
```

Destroy the lab. Capture the bridge first so the firewall cleanup can be
checked afterwards:

```bash
bridge=$(virsh net-dumpxml rhcsa-lab 2>/dev/null | sed -n "s/.*<bridge name='\([^']*\)'.*/\1/p")
kdeploy lab destroy rhcsa-ch01
sudo ufw status | grep -F "on $bridge" || echo "no lab firewall rule"
```

Non-interactive:

```bash
kdeploy lab destroy rhcsa-ch01 --yes
```

Destroy removes the VMs, overlays, seed ISOs, data disks, SSH aliases, the
state file, and — when `kdeploy` created the network — its UFW route rule and
the libvirt network. It does **not** delete the base cloud image or touch a
network it did not create.

Verify:

```bash
virsh list --all
virsh net-list --all
ls ~/.ssh/kdeploy.d/
ls ~/.local/state/kdeploy/labs/
```

libvirt assigns the bridge name; `rhcsa-lab` may be `virbr1`, not
`virbr-rhcsa`. The `virbr-rhcsa` bridge belongs to the host's separate
`rhcsa-net` (`172.16.1.0/24`) and is not touched by the lab. Apply and destroy
both print the bridge they configure or remove
(`Configuring firewall for bridge virbr1`).

---

## 8. Safe drill

```bash
make lab-drill
```

The drill uses a disposable HOME, fake `virsh`/`virt-install`/`qemu-img`/
`cloud-localds`/`sudo`/`ufw`, and `127.0.0.1` as the lab IP. It asserts that
apply creates the state, overlay, seed ISO, SSH alias, lab network, and UFW
route rule, and that destroy removes all of them. The fake `sudo` only permits
`ufw`, so any other privileged path fails the drill; it never creates a real
VM, network, or firewall rule.

Requirements: `bin/kdeploy` built, and a local listener on `127.0.0.1:22`
(the drill uses the host's sshd for the SSH wait). The drill checks for 1 GB
free in `TMPDIR`; if `/tmp` is a small tmpfs, use a user-owned, disk-backed
directory (not `/var`, `/srv`, or `/opt`, which trigger the privileged-path
code path):

```bash
TMPDIR="$HOME" make lab-drill
```

Keep the temp directory and logs for inspection with:

```bash
KEEP_DRILL=1 make lab-drill
```

---

## 9. Troubleshooting

| Symptom | Cause | Fix |
|---|---|---|
| `unknown command "lab"` | old binary on `PATH` | `make build && install -m 755 bin/kdeploy ~/.local/bin/kdeploy` |
| `./kdeploy` asks for a base image | you ran the legacy bash script | run `kdeploy` (PATH) or `./bin/kdeploy` |
| `image "rocky9" not found` | no matching cloud image | `kdeploy download rocky9`; filename must contain `rocky` and `9` |
| network subnet conflict | host route or libvirt network already uses it | `virsh net-list --all`, `ip route`; change the profile subnet |
| `VM "server1" already exists` | a previous lab or VM exists | `kdeploy lab apply rhcsa-ch01 --replace`, or destroy it |
| SSH wait times out | cloud-init still booting, or wrong MAC/IP | `kdeploy console server1`; check `cloud-init status --long` |
| static IP missing | MAC mismatch or cloud-init failure | `ssh server1 'cloud-init status --long; journalctl -u cloud-init'`; confirm the MAC in the profile matches `virsh dumpxml` |
| destroy leaves disks | state missing or a file is root-owned | keep the state; remove leftovers with `virsh undefine <name> --remove-all-storage` and `ls -l` the storage path |
| `ufw status` still shows a lab bridge after destroy | the bridge is libvirt-assigned (often `virbrN`), so `virbr-rhcsa` may belong to the separate `rhcsa-net`, or destroy ran with an older build | resolve it with `virsh net-dumpxml <network>`; delete with `sudo ufw route delete allow in on <bridge>` |
| `make check` fails | formatting, vet, or a test | `make format`, then `make check` |

Useful logs inside a node:

```bash
cloud-init status --long
sudo journalctl -u cloud-init --no-pager
sudo tail -n 100 /var/log/cloud-init-output.log
ip -br addr
```

---

## 10. State and ownership

| Thing | Where |
|---|---|
| lab state | `~/.local/state/kdeploy/labs/<profile>.json` or `$XDG_STATE_HOME/kdeploy/labs/` |
| SSH aliases | `~/.ssh/kdeploy.d/<node>.conf` |
| base images | config `IMAGE_PATH` (`~/VM/cloud_images` by default) |
| VM disks | config `STORAGE_PATH` (code default `/var/lib/libvirt/images`; user-owned `~/VM/disks` is also common) |
| libvirt network | `virsh net-dumpxml <name>` |
| lab bridge | `virsh net-dumpxml <name>` (libvirt-assigned, often `virbrN`) |

The state file is what makes `lab destroy` work without the profile. Do not
edit it by hand; if it is lost, remove the VMs and disks manually.

When `STORAGE_PATH` is a system path such as `/var/lib/libvirt/images`, the
disks are owned by `libvirt-qemu`/`root`; `kdeploy` uses sudo for those file
operations automatically. On a user-owned path such as `~/VM/disks`, it does
not.
