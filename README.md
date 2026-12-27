# kdeploy - KVM VM Deployer

A fast, interactive CLI tool for deploying KVM virtual machines from Linux cloud
images or unattended Windows installation ISOs.

> **Status: alpha.** Usable for everyday VM provisioning, but commands, flags,
> config, and output may still change. Use external backups for irreplaceable
> VM disks.

## Overview

**kdeploy** automates the creation of KVM virtual machines using cloud-init enabled cloud images (qcow2 format) or generated `Autounattend.xml` answer files for Windows ISOs. Linux cloud deployments take under 2 minutes; Windows installs run unattended (typically 10–30 minutes).

### Why kdeploy?

- **Speed**: Deploy a VM in under 2 minutes
- **No GUI Needed**: Fully automated, command-line driven
- **Cloud-Init Integration**: Automatic SSH key injection, user setup, and package installation
- **Multiple Distros**: Support for Rocky Linux (10, 9, 8), Ubuntu (24.04, 22.04, 20.04), and Debian (13, 12, 11)
- **Windows guests**: unattended ISO installs for Windows 10 (UEFI), Windows 11 (UEFI + Secure Boot + TPM 2.0), and legacy Windows 7 (BIOS/MBR)
- **Windows ISO downloads**: resolve current official Microsoft links for Windows 10, Windows 11, and Windows 11 Enterprise Evaluation
- **Interactive**: Guided setup with sensible defaults
- **Open Source**: Released under the Waqf Public License

## The Story Behind kdeploy

This tool was born out of frustration with slow VM installations. After 5 years of using traditional GUI-based VM installations, I discovered:

1. **Cloud Images**: Pre-configured, minimal OS images in qcow2 format
2. **Overlay Images**: Copy-on-write snapshots that don't modify the base image
3. **Cloud-Init**: Automatic VM configuration (users, SSH keys, packages) at first boot

The combination of these three technologies completely changed how I work with VMs. No more clicking through installation wizards, no more waiting for packages to download, no more manual SSH configuration.

### How It Works

kdeploy creates VMs in three simple steps:

1. **Download a Cloud Image**: Fetch a pre-configured minimal OS image in qcow2 format (~1GB) from upstream providers like Rocky Linux, Ubuntu, or Debian.

2. **Create an Overlay**: Generate a copy-on-write snapshot that references the base image. This is fast to create and leaves the original image untouched.

3. **Cloud-Init Configuration**: On first boot, cloud-init automatically injects your SSH key, creates your user account, and installs any packages you specify.

**Total time**: ~30 seconds from start to SSH access.

This is essentially how AWS, DigitalOcean, and other cloud providers create VMs instantly. Now you can do the same locally.

## Features

- **Speed**: Deploy a VM in seconds with `--yes`
- **Guided interaction**: Charmbracelet forms for first-run setup, images, resources, and review
- **Review before create**: Confirm the image, resources, storage, and SSH aliases before `virt-install`
- **Safe defaults**: Destructive confirmations default to No; non-TTY without `--yes` fails early
- **Scriptable output**: Final results on stdout, prompts/progress on stderr; plain output when piped
- **Smart path handling**: User-owned or system-managed storage paths
- **Image download**: Built-in catalog, custom URLs, and paused safe demos
- **Lab profiles**: `kdeploy lab apply rhcsa-ch01` or ProLUG course environments
- **Multi-NIC and data disks**: Repeatable `--network`/`--disk`, plus static cloud-init addressing
- **Automatic OS detection**: Detects Rocky, Ubuntu, Debian, and Alpine from the filename
- **SSH config management**: Automatic host aliases and config cleanup
- **Fast IP discovery**: Uses DHCP leases (no qemu-guest-agent needed)
- **Dependency management**: `check` reports details, exits `1` on failure, and can install missing packages
- **Pre-flight checks**: KVM, libvirt, network, tools, SSH key, and disk space
- **UTC timezone**: Enforces UTC for cloud-native standardization

## Requirements

### System Packages

| Distribution | Packages |
|-------------|----------|
| Arch/CachyOS | `libvirt virt-install qemu-img cloud-utils openssl wget curl` |
| Debian/Ubuntu | `libvirt-daemon-system virtinst qemu-utils cloud-image-utils openssl wget curl` |
| Fedora/Rocky | `libvirt virt-install qemu-img cloud-utils openssl wget curl` |

Windows guest deployments additionally need:

| Distribution | Packages |
|-------------|----------|
| Arch/CachyOS | `swtpm edk2-ovmf cdrtools` (or `libisoburn`) and optional `virt-viewer` |
| Debian/Ubuntu | `swtpm ovmf genisoimage` and optional `virt-viewer` |
| Fedora/Rocky | `swtpm edk2-ovmf genisoimage` and optional `virt-viewer` |

Use `kdeploy check --windows` (and `--install`) to check or install the Windows
deployment tools.

### Prerequisites

1. **KVM virtualization** enabled in BIOS/UEFI
2. **SSH public key** at `~/.ssh/id_ed25519.pub` (auto-generated if missing)
3. **libvirt group membership** (recommended for passwordless operation):

   ```bash
   sudo usermod -aG libvirt $USER
   # Log out and back in for this to take effect
   ```

   Without this, `kdeploy` falls back to `sudo`/`doas` for privileged operations.
4. **Write access** to chosen image and storage paths

## Installation

### Go Rewrite (Recommended)

```bash
# Clone (Codeberg is primary; GitLab and GitHub are mirrors)
git clone https://codeberg.org/hazembook/kdeploy.git
cd kdeploy

# Build (requires Go 1.26+; produces one static binary)
make build

# Install globally
cp bin/kdeploy ~/.local/bin/
# or: make install  (not yet implemented)
```

Mirrors: [GitLab](https://gitlab.com/hazembook/kdeploy) ·
[GitHub](https://github.com/hazembook/kdeploy).

`kdeploy` is one static Go binary. The interactive UI uses Charmbracelet Go
libraries; `gum`, VHS, `ttyd`, and `ffmpeg` are **not** runtime dependencies.

Quality gate for development:

```bash
make check   # gofmt check, go vet, and race tests
```

### Bash Script (Legacy)

The original bash script `kdeploy` also ships in the repo root and is tagged
`v3.4`. It requires no build step. All development is now focused on the Go
version.

## Commands

Only `--config` and `--yes` are global. Resource and path overrides
(`--ram`, `--cpu`, `--network`, `--image-path`, `--storage-path`) are accepted
by the commands that use them, so each command's `--help` and completion list
only relevant flags.

### VM Lifecycle

```bash
# Deploy a new VM (interactive)
kdeploy deploy myvm

# Fast deploy (skip all prompts)
kdeploy deploy myvm -y

# Deploy with custom resources
kdeploy deploy myvm 50G -r 4096 -c 4 -i /path/to/images -s /path/to/storage

# Custom network with static MAC→IP mapping
kdeploy deploy myvm -n "my-custom-network,mac=52:54:00:ab:cd:01"

# Multiple NICs, extra data disks, and static addressing
kdeploy deploy myvm 20G \
  -n default -n "lab-net,mac=52:54:00:16:01:13" \
  --disk 250M --disk 5G \
  --ip 192.168.0.110/24 --gateway 192.168.0.1 --dns 1.1.1.1

# Destroy a VM (clean up files + SSH config)
kdeploy destroy myvm

# Windows unattended deploy from an ISO in the image library
kdeploy deploy win11qa 80G -r 4096 -c 2
kdeploy view win11qa          # graphical console (virt-viewer)
kdeploy ip win11qa            # DHCP IP once installation completes
kdeploy destroy win11qa

```

### Lab Environments

`kdeploy lab` provisions a whole multi-VM lab from an embedded YAML profile.
Profiles live in `pkg/lab/profiles/` and can be overridden by a file of the
same name in `~/.config/kdeploy/labs/`.

```bash
kdeploy lab list                 # List profiles and whether they are applied
kdeploy lab show rhcsa-ch01      # Show network, nodes, images, and disks
kdeploy lab apply rhcsa-ch01     # Create the lab after a review prompt
kdeploy lab apply rhcsa-ch01 -y  # Non-interactive
kdeploy lab destroy rhcsa-ch01   # Remove VMs, disks, SSH aliases, UFW rule, and owned network
```

Built-in profiles:

| Profile | Environment |
|---|---|
| `rhcsa-ch01` | RHCSA 9 Chapter 1 lab: `server1` (`192.168.0.110`) and `server2` (`192.168.0.120`) on a private `192.168.0.0/24` network, with server2's four 250 MB and one 5 GB data disks. |
| `prolug-lac` | ProLUG Linux Administration Course box: one Rocky 9 VM with 2 vCPU, 4 GB RAM, and a 30 GB disk. |
| `prolug-automation` | ProLUG Automation Course: `controlplane`, `node01`, and `node02` on `192.168.56.0/24`, with `/etc/hosts` entries for cross-node SSH. |
| `prolug-k8s` | ProLUG Kubernetes lab: `controlplane` and `node01` on `192.168.57.0/24`. |

Profiles use Rocky Linux 9 cloud images because they are RHEL-compatible and
need no subscription. Each node also gets a `default` NAT NIC for internet
access; static lab addresses are configured by cloud-init and matched by MAC.
`lab destroy` only removes the lab network when `kdeploy` created it.

The RHCSA and ProLUG profiles provision the environment, not the exercises:
partitioning, hostname/IP changes, and package work remain manual practice.
`lab apply --replace` recreates VMs that already exist, and
`lab apply --keep-on-failure` keeps a partially created lab for debugging.

See [`docs/lab-runbook.md`](docs/lab-runbook.md) for the full apply, verify,
override, and destroy runbook. To reuse the host's existing `rhcsa-net`
(`172.16.1.0/24`), override the profile in `~/.config/kdeploy/labs/` — the
runbook has the exact YAML. `make lab-drill` proves apply and destroy with
fake libvirt tools and never creates a real VM or network.

### VM Management (built-in virsh wrappers)

```bash
kdeploy list              # List all VMs
kdeploy start myvm        # Start a stopped VM
kdeploy shutdown myvm     # ACPI graceful shutdown
kdeploy stop myvm         # Force power-off (virsh destroy)
kdeploy reboot myvm       # Reboot
kdeploy console myvm      # Interactive serial console (Linux)
kdeploy view myvm         # Graphical console via virt-viewer (Windows/Linux)
kdeploy edit myvm         # Edit VM XML ($EDITOR)
kdeploy ip myvm           # Show VM IP address
kdeploy info [vm]         # Show VM info (name, state, IP)
```

### Image Management

```bash
kdeploy download              # Interactive image picker
kdeploy download --list       # List available images
kdeploy download rocky10      # Download by key
kdeploy download windows10    # Resolve and download official Windows 10 x64 ISO
kdeploy download windows11 --lang ar-sa --arch x64
kdeploy download windows11-eval
kdeploy download --url <url>  # Custom URL (Linux image or Windows 7 ISO)
```

### Windows guests

`kdeploy deploy <name>` detects `.iso` files whose filenames identify Windows
10, Windows 11, or Windows 7 in the image library. Put a Windows ISO there, or
download Windows 10/11 with `kdeploy download`. kdeploy generates an
`Autounattend.xml` answer ISO, creates the disks, and starts an unattended
installation:

| Profile | Firmware / security | Primary disk / NIC | Minimums |
|---|---|---|---|
| Windows 10 (`win10`) | UEFI, no TPM requirement | GPT, SATA, `e1000e` | 64G disk, 4096 MB RAM |
| Windows 11 (`win11`) | UEFI + Secure Boot + TPM 2.0 | GPT, SATA, `e1000e` | 64G disk, 4096 MB RAM |
| Windows 7 (`win7`) | Legacy BIOS, no Secure Boot/TPM | MBR active NTFS, IDE, `e1000e` | 20G disk, 2048 MB RAM |

```bash
kdeploy deploy win11qa 80G -r 4096 -c 2
# choose/edit Windows username and local administrator password at the prompt
kdeploy view win11qa     # opens virt-viewer; installation takes 10-30 minutes
kdeploy ip win11qa       # DHCP IP after Windows networking comes up
```

Notes:

- **Prepared golden images:** a Windows `.qcow2` file in the image library
  (for example `win11-marbello-golden.qcow2` or `win10-golden.qcow2`) is detected
  as a prepared Windows image. `kdeploy deploy <name>` creates a fast
  copy-on-write overlay and boots it directly without an ISO or answer file.
  Build the golden image once from an unattended install, customize it, shut it
  down, and place the qcow2 in the image library; use `qemu-img convert -c -O qcow2`
  to compact it. Use `kdeploy destroy` to remove the overlay.
- Windows deployments return after starting the installer; they do not wait for
  SSH. Use `kdeploy view` and `kdeploy ip` while/after Windows installs.
- Static networking (`--ip`/`--gateway`/`--dns`) and cloud-init packages are not
  supported for Windows yet. The NIC uses DHCP.
- The generated answer ISO (`<vm>-seed.iso`) contains the local administrator
  password in plain text (mode 0600) and is removed by `kdeploy destroy`.
- **Downloading Windows ISOs:** `windows10`, `windows11`, and `windows11-eval`
  resolve current official Microsoft links at download time. Microsoft license
  terms apply; no product key or activation is included. Windows 7 has no
  built-in download because Microsoft no longer distributes it — supply your
  own ISO with `--url` or place it in the image library.
- Without a product key, Windows installs in evaluation/unactivated mode with
  its normal limitations. You need a valid Windows license for production use.
- Windows 7 is a best-effort legacy profile; Microsoft and current Flutter
  desktop tooling no longer officially support it.

See [`docs/windows-runbook.md`](docs/windows-runbook.md) for the full Windows
download, deploy, verify, and troubleshooting workflow.

### Configuration

```bash
kdeploy config init           # Create default config
kdeploy config init --force   # Overwrite existing config
kdeploy config show           # Display current config
kdeploy --reconfig            # Shortcut for config init --force
kdeploy --show-config         # Shortcut for config show
```

### System

```bash
kdeploy check              # Check Linux cloud-image dependencies
kdeploy check --install    # Check + auto-install missing packages
kdeploy check --windows    # Check Windows deploy tools (swtpm, OVMF, ISO tool)
kdeploy check --windows --install
```

### Shell completion

`kdeploy` generates completion scripts for bash, zsh, fish, and PowerShell.
Arguments complete too: VM names come from `virsh list --all`, lab commands
complete profile names (only applied labs for `destroy`), and `download`
completes the catalog keys.

Bash, user-local (no sudo):

```bash
mkdir -p ~/.local/share/bash-completion/completions
kdeploy completion bash > ~/.local/share/bash-completion/completions/kdeploy
```

Fish:

```bash
mkdir -p ~/.config/fish/completions
kdeploy completion fish > ~/.config/fish/completions/kdeploy.fish
```

Zsh (use a writable directory on your `$fpath`):

```bash
kdeploy completion zsh > "${fpath[1]}/_kdeploy"
```

Reload the shell or start a new session. Run `kdeploy completion <shell>
--help` for the shell's own install instructions.

## First Run Experience

The first interactive `deploy` without a config file opens a form instead of
asking for numbered choices:

- **Image library**: `~/VM/cloud_images`, `/var/lib/libvirt/images`, or Custom.
- **VM storage**: `/var/lib/libvirt/images`, `~/VM/disks`, or Custom.
- Paths beginning with `~` are expanded.
- System paths explain that sudo may be requested.
- The config is saved atomically with mode `0600`.

![First-run setup form](docs/media/first-run.gif)

After setup, deploy scans the image library, collects resources and access
settings, and shows a review panel. Nothing is created until **Create VM** is
selected. **Cancel** leaves existing VMs and files untouched.

## Interactive and scripted use

### Streams

| Stream | Content |
|---|---|
| stdout | Final results: lists, info, IP, check report, download catalog, deploy summary |
| stderr | Prompts, forms, spinners, progress, warnings, errors, review panels |

Piping stdout switches to plain output: no ANSI, no spinner, stable
tab-separated tables. `kdeploy ip` always prints one plain line to stdout.

### TTY and `--yes`

- Interactive prompts need a terminal on stdin and stderr (`TERM=dumb` disables them).
- `--yes` / `-y` is fully non-interactive and uses config/built-in defaults.
- Non-TTY without `--yes` fails before destructive action.
- `deploy --yes` uses the first available image; it will not download blindly.
- `download --yes` overwrites an existing image without prompting.
- `destroy` and `download` overwrite confirmations default to **No**.
- Ctrl+C in a form prints `Cancelled.` and exits `130`.

### Exit codes

| Code | Meaning |
|---|---|
| `0` | Success; for `check`, every dependency passed |
| `1` | Error, failed/incomplete check, declined install, or declined destroy |
| `130` | Cancelled with Ctrl+C |

`kdeploy check` exits `0` only when all checks pass. `kdeploy --version` prints
the injected build version and does not touch config or VM state.

### Colors

Set `NO_COLOR=1` to disable color. `TERM=dumb` and piped stdout use plain mode.

## Demos

Safe terminal recordings are committed under [`docs/media/`](docs/media/) and
are regenerated by developers with [VHS](https://github.com/charmbracelet/vhs):

```bash
make demo   # requires vhs, ttyd, and ffmpeg; not part of make check
```

The safe tapes use disposable fixtures and fake VM tools. Deploy cancels at
review, destroy presses the default No, and download cancels before a transfer.
The recordings never create, stop, or delete a real VM. See
[`demo/README.md`](demo/README.md) for the tape list and safety rules.

| Flow | 120 columns | 80 columns |
|---|---|---|
| Deploy review | ![Deploy at 120 columns](docs/media/deploy-120.gif) | ![Deploy at 80 columns](docs/media/deploy-80.gif) |
| Download picker | ![Download at 120 columns](docs/media/download-120.gif) | ![Download at 80 columns](docs/media/download-80.gif) |
| Destroy confirmation | ![Destroy at 120 columns](docs/media/destroy-120.gif) | ![Destroy at 80 columns](docs/media/destroy-80.gif) |

More stills: [first-run setup](docs/media/first-run-setup.png),
[deploy review at 80 columns](docs/media/deploy-80-review.png),
[deploy review at 120 columns](docs/media/deploy-120-review.png).

## Configuration

Configuration is stored in `~/.config/kdeploy.conf`, atomically written with
mode `0600`:

```bash
IMAGE_PATH=/home/user/VM/cloud_images
STORAGE_PATH=/home/user/VM/disks
DEFAULT_VM_SIZE=20G
DEFAULT_RAM=2048
DEFAULT_CPUS=2
DEFAULT_PASSWORD=linux
```

`DEFAULT_PASSWORD` is stored in plaintext for compatibility with the existing
config contract. It is used for the Linux cloud-init account and as the default
Windows local-administrator password (prompted in interactive Windows deploys;
`--product-key` is accepted on `deploy` and is never stored in config).
`config show` and the interactive review mask secrets; do not use a real secret
unless you accept that file-permission model. Override the path with `--config`,
or re-run the wizard with `kdeploy --reconfig`.

Resolution order for deploy values is **explicit flag > config file > built-in
default**.

See [`docs/ui-refresh.md`](docs/ui-refresh.md) for the full UX contract and
[`docs/decisions.md`](docs/decisions.md) for the curated decision log.

## Use Cases

### Learning Linux Administration

Quickly spin up VMs to practice:
- Systemd and services
- Network configuration
- User and group management
- LVM and storage
- Container orchestration

### Development Environments

Create isolated dev environments in seconds:
- Database servers
- Web application stacks
- Kubernetes nodes

### Windows QA and Legacy Environments

Deploy Windows 10/11 or legacy Windows 7 VMs for application testing without
clicking through setup:
- Evaluate desktop applications on Windows 10/11 using evaluation or unactivated media
- Keep a legacy Windows 7 image for compatibility checks (best effort)
- Reproduce Windows-only file-dialog, clipboard, printing, and installer behavior on Linux hosts

## How It Compares

| Method | Time to First Boot | Manual Config |
|--------|-------------------|---------------|
| GUI (Virt-Manager) | 15-30 min | Yes |
| Text Installer | 10-20 min | Yes |
| **kdeploy** (interactive) | ~30 sec | **No** |
| **kdeploy** (`-y` flag) | **~14 sec** | **No** |

## Troubleshooting

### Timeout Waiting for IP

If deployment times out while waiting for DHCP/IP:

1. **Check the VM console**: `virsh console <vm-name>` (login: cloud-user/rocky/ubuntu/debian)
2. **Check network leases**: `sudo virsh net-dhcp-leases <network-name>` (use your custom network name, not `default`)
3. **Verify your firewall allows traffic on the virtual bridge** (see below):

#### Firewall Blocking DHCP on Custom Networks

If you deployed with `-n my-custom-network`, your host firewall may block DHCP. Fix depends on your distro:

| Distribution | Firewall | Fix |
|---|---|---|
| **Arch/CachyOS** | UFW | `sudo ufw allow in on virbr-xxx` + route rules (see below) |
| **Ubuntu/Debian** | UFW | `sudo ufw allow in on virbr-xxx` + route rules (see below) |
| **Fedora/Rocky/RHEL** | firewalld | `sudo firewall-cmd --zone=libvirt --add-interface=virbr-xxx --permanent` |

**UFW-specific fix** (find your bridge name with `sudo virsh net-info <net-name>`):
```bash
sudo ufw allow in on virbr-xxx
sudo ufw route allow in on virbr-xxx
sudo ufw route allow out on virbr-xxx
```

After applying, restart the VM to trigger a fresh DHCP lease:
```bash
virsh destroy <vm-name> && virsh start <vm-name>
```

### Permission Denied

If you get permission errors:
```bash
sudo usermod -aG libvirt $USER
# Log out and back in
```

### Windows ISO Download or Install Issues

- `kdeploy download windows10` / `windows11` asks Microsoft for a temporary
  signed link. If Microsoft changes its endpoint or blocks the request, download
  the ISO from Microsoft's page and use `kdeploy download --url <url>` or copy
  it into the image library.
- Windows 11 requires UEFI, Secure Boot, and TPM 2.0. Install `edk2-ovmf` and
  `swtpm` (`kdeploy check --windows`). If `virt-install` cannot find UEFI
  firmware, `kdeploy check --windows` reports the missing OVMF file.
- `kdeploy view <vm>` needs `virt-viewer`. If it cannot connect, ensure your user
  is in the `libvirt` group or run `kdeploy view` with the same privileges as
  `virsh`.
- If Windows stays on a setup screen, open `kdeploy view <vm>` to see it; the
  generated `Autounattend.xml` is on `<vm>-seed.iso` in the storage path.
- Windows 7 should use its own ISO in the image library; there is no built-in
  download for it.

### KVM Not Available

Ensure virtualization is enabled in BIOS/UEFI, then load module:
```bash
sudo modprobe kvm
sudo modprobe kvm_intel  # for Intel CPUs
sudo modprobe kvm_amd    # for AMD CPUs
```

## Hardware & Performance

### Test Hardware
- **Machine**: Lenovo ideapad 320-15IKB Touch
- **CPU**: Intel Core i7-8550U (4 cores, 8 threads) @ 4.00 GHz
- **RAM**: 20 GB DDR4
- **Storage**: 477GB SSD (512MB boot + 128GB root + 348GB home)

### Real-World Times

| Mode | Time to First Boot | Notes |
|------|-------------------|-------|
| Interactive | 18-30 sec | Linux cloud image, with prompts |
| Non-interactive (`-y`) | 14-18 sec | Linux cloud image, fully automated |
| Windows ISO unattended | 10-30 min | Installer runs unattended; use `kdeploy view` |
| GUI (Virt-Manager) | 15-30 min | Manual install |

## Aliases Recommendation

If you prefer the original `virsh` shortcuts, or if you're using the legacy bash script, add these to your shell config.

### Bash / Zsh

Add these to your `~/.bashrc` or `~/.zshrc`:

```bash
## Virsh (Left-Handed V-Set)
alias vv='virsh list --all'
alias vs='virsh start'
alias vq='virsh shutdown'
alias vc='virsh console'
alias vd='virsh destroy'
alias vr='virsh reboot'
alias ve='virsh edit'

function va() {
    virsh domifaddr "$1" | awk '/ipv4/ {print $4}' | cut -d/ -f1
}

function vxx() {
    echo "Destroying and Undefining: $1"
    virsh destroy "$1" 2>/dev/null
    virsh undefine "$1" --remove-all-storage
}
```

### Fish

Add these to your `~/.config/fish/config.fish`:

```fish
## Virsh (Left-Handed V-Set)
alias vv 'virsh list --all'
alias vs 'virsh start'
alias vq 'virsh shutdown'
alias vc 'virsh console'
alias vd 'virsh destroy'
alias vr 'virsh reboot'
alias ve 'virsh edit'
function va; virsh domifaddr $argv[1] | awk '/ipv4/ {print $4}' | cut -d/ -f1; end
function vxx 
    echo "Destroying and Undefining: $argv[1]"
    virsh destroy $argv[1] 2>/dev/null
    virsh undefine $argv[1] --remove-all-storage
end 
```

## Versioning

kdeploy follows SemVer on a `0.x` line while it is alpha:

| Tag | Meaning |
|---|---|
| `v3.4` | Legacy bash script release |
| `v0.0.1` | Go rewrite scaffold |
| `v0.1.0` | First usable Go release: feature parity + Charm UI refresh |

Version bumps belong to program releases, not docs-only commits. Patch releases
(`0.1.x`) carry fixes; minor releases (`0.x.0`) carry new features or UX
changes. `v1.0.0` will mark a frozen CLI, config, and output contract.

---

## Roadmap

- ✅ **Go rewrite**: Full feature parity with the bash script
- ✅ **Built-in virsh commands**: No more shell aliases needed
- ✅ **Dependency management**: Auto-detect and install missing packages
- ✅ **Tier B UI refresh**: Charmbracelet forms, review flow, safe defaults, plain output
- ⬜ **Backup and restore**: Durable VM backups (XML + flattened disk + manifest)
- ⬜ **Snapshots**: Quick rollback via `virsh snapshot-create-as`
- ⬜ **Native Go downloader**: Styled progress without `wget`/`curl`
- ⬜ **Pure-Go ISO 9660**: Replace `cloud-localds` dependency
- ⬜ **Native libvirt**: Direct Unix socket (`libvirt.so`) binding
- ⬜ **Concurrent deploys**: Multi-VM lab orchestration via goroutines

---

This project is licensed under the **Waqf Public License 2.0**.

The Waqf license is an Islamic-inspired, business-friendly, permissive license that:
- Allows free use, modification, and redistribution
- Requires attribution
- Does not restrict commercial use
- Has no time limit on the license

See the [LICENSE](LICENSE) file for full text.
