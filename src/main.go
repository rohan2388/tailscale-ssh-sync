package main

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

const help = `tailsync — manage SSH keys over Tailscale
  install | uninstall           set up binary and Bash completion or remove them
  import [KEY ...]              migrate simple Host blocks or copy named ~/.ssh keys
  ls | status | doctor | keys   inspect peers, setup or managed key fingerprints
  default MACHINE               save default peer (optionally user@machine)
  pull [MACHINE]                add missing local entries
  push [MACHINE]                add missing remote entries
  sync [MACHINE] [--reverse]    mirror remote to local or reverse
  diff [MACHINE]                preview a mirror
  backup | backups              snapshot or list backups
  backup prune --keep N         remove older snapshots after confirmation
  restore [ID | --latest]       restore SSH config and managed files
  --ssh                         ordinary OpenSSH instead of Tailscale SSH
  --dry-run                     preview import, transfer or restore
  --yes                         approve transfer and changes without prompting`

func confirm(q string) {
	fmt.Print(q, " [y/N] ")
	var a string
	fmt.Scanln(&a)
	require(a == "y" || a == "yes", "cancelled")
}

const legacyBashBlock = `
# >>> tailsync >>>
case ":$PATH:" in *":$HOME/.local/bin:"*) ;; *) export PATH="$HOME/.local/bin:$PATH";; esac
_tailsync() {
 local words='install uninstall pull push sync diff default ls keys import status doctor backup backups restore'
 if (( COMP_CWORD > 1 )); then
   case "${COMP_WORDS[1]}" in
     pull|push|diff|sync|default) words="$(tailsync _complete 2>/dev/null)" ;;
     restore) words="$(tailsync backups 2>/dev/null)" ;;
     *) words='' ;;
   esac
 fi
 COMPREPLY=( $(compgen -W "$words" -- "${COMP_WORDS[COMP_CWORD]}") )
}
complete -F _tailsync tailsync
# <<< tailsync <<<
`

const sshCompletion = `_tailsync_ssh() {
 local cur="${COMP_WORDS[COMP_CWORD]}" login= keyword alias rest candidate
 COMPREPLY=()
 if [[ ${_tailsync_ssh_base:-} == _sshcomplete ]]; then
   # Older completers expand Host * to every file in the working directory.
   local -
   set -f
   "$_tailsync_ssh_base" "$@" || :
   local -a saved=("${COMPREPLY[@]}")
   COMPREPLY=()
   for candidate in "${saved[@]}"; do
     [[ $candidate == *'*'* || $candidate == *'?'* ]] || COMPREPLY+=("$candidate")
   done
 elif [[ -n ${_tailsync_ssh_base:-} ]]; then
   "$_tailsync_ssh_base" "$@" || :
 fi
 [[ $COMP_CWORD == 1 && $cur != -* && -r $HOME/.ssh/ssh-sync-config ]] || return 0
 if [[ $cur == *@* ]]; then login=${cur%@*}@; fi
 while read -r keyword alias rest; do
   [[ ${keyword,,} == host && $alias =~ ^[[:alnum:]_][[:alnum:]_.@+-]*$ ]] || continue
   candidate=$login$alias
   [[ $candidate == "$cur"* && " ${COMPREPLY[*]} " != *" $candidate "* ]] || continue
   COMPREPLY+=("$candidate")
 done < "$HOME/.ssh/ssh-sync-config"
 return 0
}
_tailsync_register_ssh() {
 local -a spec
 local i
 if ! complete -p ssh &>/dev/null && declare -F _completion_loader >/dev/null; then
   _completion_loader ssh >/dev/null 2>&1 || :
 fi
 if ! complete -p ssh &>/dev/null; then
   _tailsync_ssh_base=
   complete -o default -F _tailsync_ssh ssh
   return
 fi
 read -ra spec < <(complete -p ssh)
 for ((i=1; i<${#spec[@]}; i++)); do
   [[ ${spec[i]} == -F ]] || continue
   [[ ${spec[i+1]} != _tailsync_ssh ]] || return 0
   _tailsync_ssh_base=${spec[i+1]}
   spec[i+1]=_tailsync_ssh
   complete "${spec[@]:1}"
   return
 done
}
_tailsync_register_ssh
unset -f _tailsync_register_ssh
`

var bashBlock = strings.Replace(legacyBashBlock, "# <<< tailsync <<<", sshCompletion+"# <<< tailsync <<<", 1)

func install(remove, yes bool) {
	bin := join(home, ".local/bin")
	target := join(bin, "tailsync")
	rc := join(home, ".bashrc")
	s := ""
	if exists(rc) {
		s = string(read(rc))
	}
	original := s
	s = strings.Replace(s, legacyBashBlock, bashBlock, 1)
	if remove {
		if strings.Contains(s, bashBlock) {
			put(rc, []byte(strings.Replace(s, bashBlock, "", 1)))
		}
		if exists(target) {
			safe(target, false)
			require(hash(read(target)) == string(read(join(state, "installed"))), "installed binary changed")
			check(os.Remove(target))
		}
		return
	}
	for _, dep := range []string{"ssh", "rsync", "tailscale"} {
		if _, e := exec.LookPath(dep); e != nil {
			pkg := dep
			if dep == "ssh" {
				pkg = "openssh-client"
			}
			if dep == "tailscale" {
				fmt.Print("Install optional Tailscale via apt (requires configured repository)? [y/N] ")
				var answer string
				fmt.Scanln(&answer)
				if answer != "y" && answer != "yes" {
					continue
				}
			} else {
				confirm("Install " + pkg + " using apt?")
			}
			if os.Getuid() == 0 {
				run("apt-get", "install", "-y", pkg)
			} else {
				run("sudo", "apt-get", "install", "-y", pkg)
			}
		}
	}
	if _, err := exec.LookPath("tailscale"); err != nil {
		fmt.Println("Optional Tailscale SSH setup: https://tailscale.com/download/linux (or use --ssh)")
	}
	ensureBin(bin)
	exe, e := os.Executable()
	check(e)
	b, e := os.ReadFile(exe)
	check(e)
	if exists(target) && hash(read(target)) != hash(b) {
		require(exists(join(state, "installed")) && hash(read(target)) == string(read(join(state, "installed"))), "unmanaged binary at "+target)
	}
	old := snapshot(ssh, true)
	next := snapshot(ssh, true)
	attach(next)
	apply(old, next, "install", "local", false, yes)
	mkdir(ssh)
	mkdir(join(ssh, keys))
	put(target, b)
	check(os.Chmod(target, 0700))
	put(join(state, "installed"), []byte(hash(b)))
	if !strings.Contains(s, bashBlock) {
		s += bashBlock
	}
	if s != original {
		put(rc, []byte(s))
	}
	fmt.Println("Installed. Open a new Bash terminal or run source ~/.bashrc")
}
func main() {
	defer func() {
		if r := recover(); r != nil {
			fmt.Fprintln(os.Stderr, "tailsync:", r)
			os.Exit(1)
		}
	}()
	var e error
	home, e = os.UserHomeDir()
	check(e)
	ssh = join(home, ".ssh")
	state = join(home, ".local/state/tailsync")
	if len(os.Args) < 2 {
		fmt.Println(help)
		return
	}
	op := os.Args[1]
	if op == "_rsh" {
		// rsync supplies the remote login as -l USER, which tailscale ssh does not accept.
		a := os.Args[2:]
		require(len(a) > 1, "invalid rsync invocation")
		if a[0] == "-l" {
			require(len(a) > 3, "missing remote user")
			a[2] = a[1] + "@" + a[2]
			a = a[2:]
		}
		run("tailscale", append([]string{"ssh"}, a...)...)
		return
	}
	var args []string
	var dry, yes, reverse, latest, direct bool
	for _, a := range os.Args[2:] {
		switch a {
		case "--ssh":
			direct = true
		case "--dry-run":
			dry = true
		case "--yes":
			yes = true
		case "--reverse":
			reverse = true
		case "--latest":
			latest = true
		default:
			args = append(args, a)
		}
	}
	require(!latest || op == "restore", "--latest requires restore")
	require(!reverse || op == "sync", "--reverse requires sync")
	require(!dry || strings.Contains(" pull push sync diff restore import ", " "+op+" "), "unsupported dry run")
	switch op {
	case "help", "--help", "-h":
		fmt.Println(help)
		return
	case "ls", "_complete":
		for _, p := range status().Peer {
			if valid(p.HostName) {
				if op == "ls" {
					fmt.Printf("%s %v online=%t\n", p.HostName, p.TailscaleIPs, p.Online)
				} else {
					fmt.Println(p.HostName)
				}
			}
		}
		return
	case "status", "doctor":
		for _, d := range []string{"ssh", "ssh-keygen", "rsync"} {
			p, e := exec.LookPath(d)
			fmt.Println(d, p)
			check(e)
		}
		m := snapshot(ssh, true)
		fmt.Println("Managed config:", strings.HasPrefix(string(m["config"]), include), "Hosts:", len(blocks(m[conf])))
		fmt.Println("Binary installed:", exists(join(home, ".local/bin/tailsync")))
		if _, err := exec.LookPath("tailscale"); err != nil || direct {
			fmt.Println("OpenSSH mode (--ssh)")
			return
		}
		s := status()
		fmt.Println(s.BackendState, s.Self.HostName, s.Self.TailscaleIPs, "Peers:", len(s.Peer))
		return
	}
	defer lock()()
	if strings.HasPrefix(op, "_") {
		internal(op, args)
		return
	}
	def := join(state, "default")
	switch op {
	case "install", "uninstall":
		install(op == "uninstall", yes)
	case "default":
		require(len(args) == 1, help)
		if !direct {
			resolve(status(), args[0])
		} else {
			require(valid(args[0]), "invalid peer")
		}
		put(def, []byte(args[0]))
	case "pull", "push", "sync", "diff":
		if len(args) == 0 && exists(def) {
			args = append(args, string(read(def)))
		}
		require(len(args) == 1, help)
		transfer(op, args[0], dry || op == "diff", yes, reverse, direct)
	case "keys":
		for _, n := range names(snapshot(ssh, false)) {
			if strings.HasPrefix(n, keys+"/") && !strings.HasSuffix(n, ".pub") {
				fmt.Println(n, output("ssh-keygen", "-lf", join(ssh, n)))
			}
		}
	case "import":
		old := snapshot(ssh, true)
		apply(old, importLocal(old, args), op, "local", dry, yes)
	case "backup":
		if len(args) == 0 {
			backup(snapshot(ssh, true), op, "local")
			return
		}
		require(len(args) == 3 && args[0] == "prune" && args[1] == "--keep", help)
		n, e := strconv.Atoi(args[2])
		check(e)
		require(n > 0, "keep at least one")
		ids := backups()
		if len(ids) > n {
			confirm(fmt.Sprintf("Remove %d backups?", len(ids)-n))
			for _, id := range ids[:n] {
				verify(id)
			}
			for _, id := range ids[n:] {
				check(os.RemoveAll(join(state, "backups", id)))
			}
		}
	case "backups":
		for _, id := range backups() {
			fmt.Println(id)
		}
	case "restore":
		ids := backups()
		require(len(ids) > 0, "no backups")
		id := ids[0]
		if len(args) == 1 && !latest {
			id = args[0]
		} else if len(args) == 0 && !latest {
			for _, s := range ids {
				fmt.Println(s)
			}
			fmt.Print("Backup ID: ")
			_, e := fmt.Scanln(&id)
			check(e)
		} else {
			require(len(args) == 0, help)
		}
		apply(snapshot(ssh, true), verify(id), op, id, dry, yes)
	default:
		panic(help)
	}
}
