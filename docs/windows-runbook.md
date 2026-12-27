# Windows guest runbook

`kdeploy` can install Windows 10, Windows 11, and legacy Windows 7 from an ISO
using a generated `Autounattend.xml`. Linux cloud-image behavior is unchanged.

## 1. Host prerequisites

```bash
kdeploy check --windows
# or install missing packages
kdeploy check --windows --install
```

Windows deployments need `swtpm`, OVMF firmware (`edk2-ovmf`/`ovmf`), an ISO
creation tool (`xorriso` or `genisoimage`), and optionally `virt-viewer` for
`kdeploy view`. Linux-only tools such as `cloud-localds` and an SSH key are not
required for Windows.

KVM and libvirt still need to work (`kdeploy check`), and your user should be in
the `libvirt` group.

## 2. Get a Windows ISO

Windows 10 and Windows 11 consumer ISOs can be resolved from Microsoft's current
download service:

```bash
kdeploy download windows10
kdeploy download windows10 --lang ar-sa --arch x64
kdeploy download windows11 --lang en-us
kdeploy download windows11-eval
```

`windows11-eval` downloads the official Windows 11 Enterprise Evaluation ISO
(90-day evaluation, no product key). Microsoft license terms apply. kdeploy does
not supply product keys or activation.

Windows 7 is **not downloadable** through kdeploy: Microsoft no longer
distributes Windows 7 ISO media. Download or obtain your own ISO from an
authorized source and place it in the image library, or use:

```bash
kdeploy download --url <official-or-retail-windows-7-iso-url>
```

If Microsoft changes its download endpoint, the command prints an error; download
from Microsoft's website and pass the local ISO path/place it in the image
library.

## 3. Deploy

Put the ISO in the image library (`IMAGE_PATH`, normally
`~/VM/cloud_images`) and run:

```bash
kdeploy deploy win11qa 80G -r 4096 -c 2
kdeploy deploy win10qa 80G -r 4096 -c 2
kdeploy deploy win7qa 30G -r 2048 -c 2
```

Interactive mode asks for the Windows local username, local administrator
password, and an optional product key. `--yes` uses the current host username,
`DEFAULT_PASSWORD`, and no product key; use `--product-key XXXXX-XXXXX-XXXXX-XXXXX-XXXXX`
and/or set `DEFAULT_PASSWORD` in config when automating. A product key is never
stored in config.

Profiles:

| Profile | Firmware | Disk | Network | Minimums |
|---|---|---|---|---|
| `win10` | UEFI (`q35`) | GPT, SATA | `e1000e`, DHCP | 64G / 4096 MB |
| `win11` | UEFI + Secure Boot + TPM 2.0 (`q35`) | GPT, SATA | `e1000e`, DHCP | 64G / 4096 MB |
| `win7` | Legacy BIOS | MBR active NTFS, IDE | `e1000e`, DHCP | 20G / 2048 MB |

Static IP options and cloud-init packages are rejected for Windows images.

The deploy command returns once the VM is defined and booted; Windows setup
continues in the guest. It does **not** wait for SSH or configure SSH aliases.

## 4. Watch and verify

```bash
kdeploy view win11qa     # opens virt-viewer (SPICE/VNC display)
kdeploy ip win11qa       # once Windows networking comes up
kdeploy list
kdeploy info win11qa
```

The answer file is on `<storage>/<vm>-seed.iso` and contains the local admin
password in plain text (mode 0600). It is removed by `kdeploy destroy`.

## 4b. Prepared golden images

For repeatable QA/customer test images, customize a Windows VM once and keep it
as a golden qcow2 in the image library:

```bash
# 1. Build and customize the VM with the normal Windows ISO flow
kdeploy deploy win11-template 80G -r 4096 -c 2
# install Marbello, ShareX, desired runtimes/settings, and optionally
# map a host shared folder (see Marbello-test packaging/windows)
# 2. Shut down cleanly, then compact the installed disk
kdeploy shutdown win11-template
qemu-img convert -c -O qcow2 \
  /var/lib/libvirt/images/win11-template.qcow2 \
  ~/VM/cloud_images/win11-marbello-golden.qcow2
# remove the builder VM when finished
kdeploy destroy win11-template

# 3. Deploy fast copies from the golden image
kdeploy deploy win11qa 64G -r 4096 -c 2
kdeploy view win11qa
```

Prepared Windows images are detected from a `win10`/`win11`/`win7` filename
with a `.qcow2` extension and use a copy-on-write overlay. They only need
`virsh`, `virt-install`, `qemu-img`, `swtpm` (for Win11), and OVMF; the ISO
creation tool is not required for golden-image deploys.

Do not commit Windows ISOs or golden images to the repository; keep them in the
host image/storage directories.

## 5. Destroy

```bash
kdeploy destroy win11qa
```

This removes the VM, primary/data disks, answer ISO, and any SSH config.

## Licensing and support notes

- Windows 10 and 11 installs without a key are unactivated/evaluation installs
  with limitations; customers need a valid Windows license for production.
- Windows 10 22H2 consumer support ended; keep that in mind for real shops.
- Windows 7 is end-of-life and best-effort: Microsoft no longer supports it and
  current Flutter Windows templates target Windows 10/11, so verify any
  application compatibility before relying on Windows 7.

## Troubleshooting

- **OVMF/TPM missing:** `kdeploy check --windows` reports the missing tool/file.
- **Cannot open graphical console:** install `virt-viewer`; ensure libvirt access
  works for your user (`virsh list` or the `libvirt` group).
- **Windows setup paused:** open `kdeploy view <vm>`; check the VM XML with
  `kdeploy edit <vm>` (CD-ROMs should include the Windows ISO and answer ISO) and
  confirm the ISO is a full Windows installation ISO (not a tiny boot-only file).
- **Download rejected:** Microsoft's endpoint may rate-limit or change; download
  the ISO manually and place it in the image library.
