# tailsync

A single Go binary for moving selected SSH identities and host definitions between trusted Linux accounts. Runs on demand with no background service.

## Build and install

Build once for machines with the same OS and architecture. The generated binary is excluded from Git.

```bash
# With Docker
./build.sh

# Or with Go 1.22+
CGO_ENABLED=0 go build -o ./dist/tailsync ./src
```

The Go source and unit tests live in `src/`. Both builds write `dist/tailsync`. Copy the executable to the same relative path on both machines, or adjust the install command to its location. Run these commands as the account that owns the SSH files on each machine.

```bash
./dist/tailsync install
source ~/.bashrc
tailsync doctor
```

Installation adds a marked Bash block for PATH and completion, copies the executable to `~/.local/bin/tailsync`, and adds an Include followed by a Host reset at the top of `~/.ssh/config`. It prompts before installing missing packages via apt. The optional Tailscale package needs its apt repository configured. See the [Linux setup instructions](https://tailscale.com/download/linux).

After reloading Bash, type `ssh ` followed by Tab to complete managed aliases. Prefixes such as `ssh user@wo` work too. The wrapper reads the managed config on each completion and keeps existing Bash SSH suggestions.

Both sides need rsync and OpenSSH client tools. By default tailsync uses `tailscale ssh` for the remote helper and rsync. Sign in on both devices, enable Tailscale SSH on receiving devices and allow the account in your [SSH policy](https://tailscale.com/docs/features/tailscale-ssh). Check access with `tailscale ssh bob@desktop whoami`. Use a unique peer hostname or MagicDNS name. Tailsync requires an online peer with a Tailscale IPv4 address.

For ordinary SSH, pass `--ssh` on each transfer and when setting a default. This uses normal OpenSSH host resolution and authentication. Check the server fingerprint on first connection. The connection identity should be independent of keys you might replace. No automatic fallback occurs when a Tailscale connection fails.

## Usage guide

### First pull from a desktop to a laptop

Suppose Bob has an SSH alias called `work` on his desktop and wants to use it on his laptop. After installation, run the following on the **desktop** to review and import the existing definitions. Check the preview carefully because a full import includes every supported host and its referenced identities.

```bash
tailsync import --dry-run
tailsync import
tailsync keys
```

On the **laptop**, replace `bob@desktop` with the source account and machine. Check the preview before accepting the pull.

```bash
tailsync pull bob@desktop --dry-run
tailsync pull bob@desktop
tailsync keys
ssh -G work | grep '^identityfile '
```

For a key named `work`, look for `identityfile ~/.ssh/ssh-sync-keys/work`. Compare the fingerprints from `tailsync keys` on both machines. If using ordinary SSH, add `--ssh` to both pull commands.

### What import changes

Import migrates simple Host blocks into `~/.ssh/ssh-sync-config`, replacing the migrated text in the main config with the managed include and reset. It copies referenced identities and available .pub files into `~/.ssh/ssh-sync-keys/`. Originals stay in place. Literal absolute and `~/` paths, including nested directories and files outside `~/.ssh`, become portable paths such as `~/.ssh/ssh-sync-keys/work`. Review the preview before sharing. Different keys with the same filename get distinct managed names. Hosts with missing, symlinked, relative or tokenized identities, including `IdentityFile none`, stay local. Import unreferenced keys separately with `tailsync import work personal`. Only put shareable keys in the managed directory. All its files are included in a transfer.

Supported syntax is deliberately limited to literal aliases and simple whitespace-separated directives such as HostName, User, Port, IdentityFile and IdentitiesOnly. Multiple aliases become separate blocks. Comments and formatting are discarded on migration. Import leaves wildcard and negated Host blocks, Match blocks and leading global options in the local config. Managed blocks reject wildcard aliases, nested Include, proxy commands, duplicate aliases and unmanaged identity paths. The managed include comes first, so check option precedence with `ssh -G alias` before and after migration. For complex configurations keep your main config local and add only the simple blocks you want to share to the managed config. Check effective settings with `ssh -G alias`. Existing unmanaged wildcard rules can still affect them.

### Choose the transfer direction

Run these commands from the local machine. The destination holds the backup for each change.

| Command | Source | Destination | Deletes destination-only managed files? |
| --- | --- | --- | --- |
| `tailsync pull desktop` | Desktop | Local | No |
| `tailsync push desktop` | Local | Desktop | No |
| `tailsync sync desktop` | Desktop | Local | Yes |
| `tailsync sync desktop --reverse` | Local | Desktop | Yes |

**Start with pull when setting up a new machine.** Use sync only when the source has the complete set you want to keep. The following commands are independent examples.

```bash
tailsync ls
tailsync default bob@desktop
tailsync diff
tailsync pull
tailsync push bob@desktop
tailsync sync bob@desktop --dry-run
tailsync sync bob@desktop
tailsync sync bob@desktop --reverse
tailsync pull bob@192.168.1.20 --ssh
```

- Pull and push add missing items. A different key with the same name or conflicting managed host stops the operation.
- Sync mirrors the remote managed set locally, including deletions. Reverse mirrors local to remote. Completely empty sources are rejected.
- Diff previews a normal mirror. Transfer previews compare key digests and host definitions without transferring private key contents. A live pull stages keys before asking to apply them. Push asks before sending private keys. Use `--yes` only for trusted destinations.
- Status and doctor report local dependencies and connectivity. Use `tailsync status --ssh` without the tailnet. Peer listing and peer completion use Tailscale.

## Recovery

Before changing SSH files, the destination saves the full main config, managed config and managed keys in `~/.local/state/tailsync/backups/<UTC timestamp>_<operation>/`. A manifest records source, destination, original modes and SHA-256 digests. Backup verification must succeed before writing. Backups contain private key material and are protected by filesystem permissions, without additional encryption. Keep a separate secure copy for disk failure.

```bash
tailsync backup
tailsync backups
tailsync restore --latest
tailsync restore                 # select by ID
tailsync restore BACKUP_ID --dry-run
tailsync backup prune --keep 10
```

Run restore on the affected machine. It replaces the entire main config as well as managed files and creates a new backup first. Rewritten files use mode 0600. Failed writes trigger an attempted rollback. Individual files are atomically replaced, but a crash or full disk can require manual recovery. A lost connection can leave private staging folders under the state directory. Check both ends after interruptions. Backups persist until explicitly pruned. Uninstall removes the installed binary and Bash block while preserving SSH setup and backups.

### Undo a push

Log in to the destination and run `tailsync backups`. Choose the timestamped entry ending in `_push`. Replace `BACKUP_ID` with that full folder name in both commands.

```bash
tailsync restore BACKUP_ID --dry-run
tailsync restore BACKUP_ID
```

### Uninstall

Run `tailsync uninstall` and open a new Bash session. The managed identities, SSH configuration and backup history remain available.

## Troubleshooting

| Symptom | What to check |
| --- | --- |
| Bash cannot find tailsync | Run `source ~/.bashrc` and check `command -v tailsync`. |
| Remote helper missing | Run `./dist/tailsync install` as the remote login user. The helper must exist at `~/.local/bin/tailsync`. |
| Unknown or offline peer | Check `tailsync ls` and test `tailscale ssh bob@desktop whoami`. For an ordinary SSH host, use `--ssh`. |
| Conflicting key or alias | Compare fingerprints and host definitions on both machines. Rename one and update its IdentityFile references if you need both. |
| Backup verification fails | Stop and inspect the destination’s free space and backup permissions. Keep existing snapshots until you have verified recovery. |

## Tests
Go unit tests live alongside the source in `src/`. The Docker integration suite, fixtures and test policy live in `tests/`. The root `test.sh` runs both suites.

Run `./test.sh` from a Linux amd64 Docker host with /dev/net/tun, curl and network access. It builds and tests Go in Docker, creates two disposable Ubuntu 24.04 containers with NET_ADMIN and a dedicated Headscale control server inside the first, generates test identities, and runs Tailscale SSH with sshd stopped. It also checks ordinary SSH over the Docker bridge. The script removes its containers and network on exit. No home directory, SSH agent or host SSH files are mounted. The test-only policy and HTTP control server are for this disposable network only.
