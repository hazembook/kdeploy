# kdeploy decisions

Durable decisions for the Go rewrite, the Tier B UI refresh, and Windows guest
support. Last updated 2026-12-27. The approved implementation plan remains the source for the
phase-by-phase rollout; this file records the choices that should survive it.

## Stack and scope

| ID | Decision | Reason |
|---|---|---|
| D1 | Use the Charmbracelet **Go libraries** `fang`, `huh`, and `lipgloss`, not the `gum` executable | Keep one static binary; no runtime dependency on an external UI executable |
| D2 | Adopt the Tier B interaction-layer refresh | Maximum usability gain without adding commands or rewriting VM operations |
| D3 | Do not add a `create` command | `deploy` already means create; a second name would duplicate the surface |
| D4 | Keep Bubble Tea indirect | `huh` is built on it; direct `tea.NewProgram` is unnecessary for this tier |
| D5 | Replace plain Cobra execution with `fang` | Styled grouped help, errors, `--version`, and consistent failure handling |
| D6 | Preserve all commands, flags, config keys, catalog URLs, VM operations, network/firewall behavior, sudo model, and `virt-install` arguments | The refresh is UI-only |
| D7 | Prompts, form UI, spinners, progress, warnings, errors, and section headings go to **stderr**; final results go to **stdout** | Clean pipes and scriptability |
| D8 | Plain mode is a first-class renderer: no ANSI, no spinner, ASCII symbols, stable tab-separated tables | Automation, accessibility, and deterministic tests |
| D9 | `--yes` is fully non-interactive | Predictable automation |
| D10 | Non-TTY without `--yes` fails before a destructive action | Never accept a default deletion or overwrite silently |
| D11 | First interactive `deploy` without config runs a setup form | Restores the useful part of the legacy first-run experience |
| D12 | Resolution order is explicit flag > config value > built-in default | The config keys existed but were previously unused by deploy |
| D13 | Destructive confirmations default to **No** | Replacing or destroying a VM must never be accidental |
| D14 | Review/edit/change-image loop before creation | create-vite-like confidence without a silent final configuration |
| D15 | Mask the password in `config show` and interactive summaries | Stop printing secrets to the terminal |
| D16 | No `--json`, `--quiet`, no-arg home menu, or native download progress in this refresh | Each is a separate product surface |
| D17 | Do not add `internal/version`; inject the version from `main` | Avoid a package for build metadata |
| D18 | Add exactly one package, `internal/ui` | Keep `cmd` orchestration and `pkg` operations UI-free |
| D19 | `check` exits `1` when any dependency fails and `0` only when all pass | A diagnostic must be usable as a gate; deploy already uses the same dependency checks |
| D20 | Exit codes are `0`, `1`, and `130`; usage-error `2` is deferred | Simple contract with cancellation distinct from failure |
| D21 | VHS `v0.12.1` is a development-only demo/review tool, not a Go dependency | Reproducible terminal recordings without runtime or CI dependency |

## Behavior details

| ID | Decision | Reason |
|---|---|---|
| D22 | `ip` prints exactly one plain line to stdout, even on a TTY | It is commonly used in scripts |
| D23 | The download picker includes a Custom URL option and validates a plain final filename | Keep the catalog friendly without letting URL path traversal choose the destination |
| D24 | Download overwrite defaults to No; `--yes` overwrites; non-TTY without `--yes` fails | Safe interactive default with an explicit automation escape hatch |
| D25 | Native `wget -c` / `curl -L -C -` behavior is retained | Downloads are resumable; replacing the downloader is separate work |
| D26 | Deploy `--yes` uses the first image and form defaults; no image is an error | No silent network fetch during automation |
| D27 | Cancel at review and Ctrl+C in a form both exit `130` | Users can distinguish cancellation from failure |
| D28 | Destroy verifies `VMExists` after undefine and propagates cleanup errors | Never report a successful removal while the VM remains |
| D29 | `check` re-checks dependencies after `--install`; installer output is on stderr | Exit `0` means the install actually completed, and stdout stays report-only |
| D30 | VHS fixtures live under `/var/tmp/kdeploy-demo` by default; `KDEPLOY_DEMO_DIR` can override the setup script | `/tmp` may be a small tmpfs, while deploy preflight requires 20 GB free; `/var/tmp` is still disposable |

## Rejected libraries and approaches

| Rejected | Why |
|---|---|
| `gum` | Standalone executable, not a Go library; adds a runtime dependency and shell-out layer |
| `bubbles` imported directly | `huh` already provides the needed inputs, selects, and spinner |
| `progressbar` | Download progress stays with `wget`/`curl`; a native downloader is deferred |
| Cobra-only help/errors | Does not deliver the grouped, styled interaction refresh |
| Custom Bubble Tea dashboard | Overkill for Tier B; `huh` spinner covers silent work; would make Bubble Tea direct |
| Extra UI packages | One `internal/ui` boundary is enough; avoid fragmentation |
| Home menu as default invocation | Changes the command surface; `kdeploy` continues to show help |
| JSON/quiet modes | Requires a complete output contract across every command |
| Usage-error exit `2` now | Would change expectations mid-refresh; keep `1` until a typed error contract exists |

## Demo and verification decisions

| ID | Decision | Reason |
|---|---|---|
| D31 | Safe tapes use fake `virsh`, `id`, `qemu-img`, `cloud-localds`, and `virt-install`; deploy cancels at review and destroy keeps the default No | Record the real UI without touching a VM, disk, SSH config, or libvirt state |
| D32 | `make demo` renders only safe tapes and is not part of `make check` | VHS/ttyd/ffmpeg are developer tools, not build requirements |
| D33 | The first-run setup gets its own tape; deploy recordings start from a disposable config | Keeps each tape focused and avoids fragile form-to-form input timing |
| D34 | Styled terminal output is reviewed through VHS/PNG artifacts; Go golden tests remain the authority for plain output | Avoid brittle ANSI golden tests while keeping deterministic gates |

## Repository and release workflow

| ID | Decision | Reason |
|---|---|---|
| D42 | **Only the human pushes.** The agent commits locally, runs the gates, and stops with a handoff; it never runs `git push` and never creates, moves, or deletes remote refs or tags | A single owner needs to drop, reword, reset, or rebase local history before publishing; an agent push would race that review |
| D43 | Keep the remote layout `origin` = Codeberg, `lab` = GitLab, `hub` = GitHub, with `main` tracking `origin/main`; do not rename remotes | Preserves existing tracking and credentials; Codeberg is the canonical primary |
| D44 | `v3.4` stays as the legacy bash release; the Go rewrite is versioned `v0.0.1` (scaffold at `30ebdd1`) and `v0.1.0` (first usable Go release, alpha) | Tags label commits, not ranges; the bash and Go eras stay historically accurate without rewriting tags |
| D45 | Version bumps belong to program releases, not docs-only commits: `0.1.x` for fixes, `0.x.0` for features/UX, `1.0.0` for a frozen CLI/config/output contract | Keeps tags meaningful and avoids tagging every documentation change |
| D53 | Work branches merge into `main` with `git merge --no-ff`; keep the merge commit as the task boundary | Makes the whole task revertible with one `git revert -m 1`, and `git log --first-parent` reads as a task history. The linear `chore(br)` commits stay inside the bubble instead of flattening into `main`. |
| D54 | Follow beads_rust's session protocol for tracker history: claim with `br update --claim` (no commit), close with `br close --reason`, then `br sync --flush-only` and commit `.beads/` with the closing change. One tracker commit per task, never a separate claim commit | Matches upstream's "export, then commit everything" workflow and keeps tracker bookkeeping out of the review path. The only local deviation is timing: the close commit is made after human approval, because publishing is gated. |

## Deferred work

| ID | Deferred item | Why |
|---|---|---|
| D35 | Custom Bubble Tea progress dashboard | `huh` spinner is sufficient; direct dashboard can come with a dedicated design |
| D36 | No-arg home menu | A new default surface needs separate approval |
| D37 | `--json` and `--quiet` | Requires an output contract for every command |
| D38 | Native Go downloader with a styled progress bar | Separate downloader investigation already exists |
| D39 | `create` alias | Redundant with `deploy` |
| D40 | `man` command | Still disabled; `completion` is now enabled and grouped under Configuration |
| D41 | Usage-error exit code `2` | Needs a typed usage-error path and a deliberate compatibility change |

## Windows guests

| ID | Decision | Reason |
|---|---|---|
| D55 | Windows is a separate `windows-unattend` provisioner selected by `.iso` detection; the Linux cloud-init path stays untouched | Windows has no cloud-init or default SSH; branching by provisioner keeps Linux behavior stable |
| D56 | Generate `Autounattend.xml` ourselves instead of using `virt-install --unattended` | libosinfo's Windows template requires a product key, lacks preinstall VirtIO driver data for Win11, and gives less control over evaluation/unactivated installs, OOBE, and locales |
| D57 | Use UEFI for Win10/11 (Secure Boot + TPM 2.0 only on Win11), legacy BIOS/MBR for Win7; compatibility SATA/IDE + `e1000e` first | Matches guest requirements without depending on optional VirtIO driver injection; best-effort Win7 profile |
| D58 | Windows consumer ISOs resolve current official Microsoft connector URLs at download time; Win11 Enterprise Evaluation uses the official fwlink; Win7 is bring-your-own only | Microsoft signed URLs expire, and bundling/pirating Windows media or bypassing activation is not acceptable |
| D59 | Windows deploys return after starting the unattended installer and use `kdeploy view` (virt-viewer) instead of serial console/SSH | Installation takes 10–30 minutes and Windows has no serial-console/SSH setup by default; a long blocking wait would be misleading |
| D60 | Answer ISO contains the local admin password in plaintext and is written mode 0600; reuse `<vm>-seed.iso` cleanup | Windows unattend requires a plaintext password value; restrictive permissions and destroy cleanup limit exposure |
| D61 | Prepared Windows golden images are `.qcow2` files with the same `win10`/`win11`/`win7` filename detection and are deployed with overlays and no ISO/answer media; ISO tools are not required for this path | A customized Marbello/ShareX image can be built once and cloned in seconds, avoiding repeated Windows installation while keeping official-media unattended install for clean builds |

## Lab profiles

| ID | Decision | Reason |
|---|---|---|
| D46 | Lab profiles are embedded YAML, overridable by a file of the same name in `~/.config/kdeploy/labs/` | Profiles ship with the binary (offline, no extra download) and stay editable without a release. The name is the identity, so an override replaces the whole profile. |
| D47 | Static lab addressing uses cloud-init network-config v2 matched by MAC (`cloud-localds -N`), not Anaconda or kickstart | Cloud images are the supported base; the network is declarative and applied on first boot. Anaconda install-time topics (partitioning, package selection) remain manual exercises; a text-mode kickstart install is separate future work. |
| D48 | `rhcsa-ch01` defaults to the book's `192.168.0.0/24` on a `kdeploy`-owned `rhcsa-lab` network; the host's existing `rhcsa-net` (`172.16.1.0/24`) is not assumed | The book's addresses match the lab; the host network is a local accident. A user who wants the existing network overrides the profile, and `lab destroy` removes only networks `kdeploy` created. |
| D49 | `lab apply` is state-driven; `lab destroy` removes VMs, overlays, seed ISOs, data disks, SSH aliases, state, and — for a network it created — the UFW route rule and the network. `--keep-on-failure` preserves a partial lab | A lab is a set of resources, not just VMs; leaving disks, aliases, or a firewall rule for a deleted bridge behind breaks the next apply or leaks host state. State is the source of truth so destroy works without the profile. |
| D50 | Adopt the playbooks subset: `make spec/map/size/cov/review`, a non-writing `lint`, `docs/lab-runbook.md`, and `make lab-drill`; skip the ownership matrix, bootstrap, and full kit include | A single-owner alpha CLI gets the review and test-inventory value without matrix bookkeeping or a second build system. The drill is the lab analogue of a restore drill: a lab you have not destroyed and re-applied is not reproducible. |

## CLI surface

| ID | Decision | Reason |
|---|---|---|
| D51 | Only `--config` and `--yes` are persistent; `--ram`/`--cpu`/`--network` are local to `deploy`, `--image-path` to `deploy`/`download`/`lab apply`, and `--storage-path` to `deploy`/`destroy`/`lab apply`. `--reconfig` and `--show-config` are root-local | Inherited flags otherwise appear in help and completion on commands that ignore them; root-only shortcuts should fail loudly on a subcommand instead of silently doing nothing. |
| D52 | Disk size is the documented positional `<vm_name> [disk_size]`; the duplicate `-d/--size` flag is removed | Matches the legacy bash interface and the README, and leaves `--disk` as the one flag for extra data disks instead of two ways to set the primary disk. |

## References

- Approved plan: `~/.opencode/plan/kdeploy-charm-ui.md`
- UX contract and behavior matrix: `docs/ui-refresh.md`
- Safe demo instructions: `demo/README.md`
- Plain-output golden test: `internal/ui/testdata/table.golden`
