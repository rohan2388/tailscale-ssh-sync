package main

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"strings"
)

type peer struct {
	HostName, DNSName string
	TailscaleIPs      []string
	Online            bool
}
type network struct {
	BackendState string
	Self         peer
	Peer         map[string]peer
}

func output(name string, args ...string) string {
	c := exec.Command(name, args...)
	c.Stderr = os.Stderr
	b, e := c.Output()
	check(e)
	return strings.TrimSpace(string(b))
}
func run(name string, args ...string) {
	c := exec.Command(name, args...)
	c.Stdin = os.Stdin
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	check(c.Run())
}
func status() network {
	var s network
	check(json.Unmarshal([]byte(output("tailscale", "status", "--json")), &s))
	require(s.BackendState == "Running", "connect using tailscale up")
	return s
}
func resolve(s network, machine string) string {
	user, name, ok := strings.Cut(machine, "@")
	if !ok {
		name = user
		user = ""
	} else {
		require(valid(user) && !strings.Contains(user, "@"), "invalid SSH user")
		user += "@"
	}
	require(valid(name), "invalid machine")
	var dest string
	for _, p := range s.Peer {
		dns := strings.TrimSuffix(p.DNSName, ".")
		if !strings.EqualFold(name, p.HostName) && !strings.EqualFold(name, dns) && !strings.EqualFold(name, strings.Split(dns, ".")[0]) {
			continue
		}
		require(dest == "", "ambiguous peer")
		require(p.Online, "peer offline")
		require(len(p.TailscaleIPs) > 0, "peer has no address")
		ip, e := netip.ParseAddr(p.TailscaleIPs[0])
		check(e)
		require(netip.MustParsePrefix("100.64.0.0/10").Contains(ip), "expected Tailscale IPv4")
		dest = user + ip.String()
	}
	require(dest != "", "unknown Tailscale peer")
	return dest
}

const remoteBase = ".local/state/tailsync/"
const helper = "$HOME/.local/bin/tailsync"

var opts = []string{"-o", "UpdateHostKeys=no", "-o", "ConnectTimeout=10", "-o", "ForwardAgent=no", "-o", "ClearAllForwardings=yes"}

func remote(dest string, args ...string) []string {
	return append(append(append([]string{}, opts...), dest, helper), args...)
}
func stage(m files) string {
	p, e := os.MkdirTemp(state, "stage-")
	check(e)
	mkdir(join(p, keys))
	for n, b := range m {
		if n != "config" {
			put(join(p, n), b)
		}
	}
	return strings.TrimPrefix(p, state+"/")
}
func transfer(op, machine string, dry, yes, reverse, direct bool) {
	require(valid(machine) && strings.Count(machine, "@") <= 1 && !strings.Contains(machine, "@-") && !strings.HasSuffix(machine, "@"), "invalid machine")
	dest := machine
	host, e := os.Hostname()
	check(e)
	client := "ssh"
	shell := "ssh " + strings.Join(opts, " ")
	if !direct {
		s := status()
		dest = resolve(s, machine)
		host = s.Self.HostName
		client = "tailscale"
		opts = []string{"ssh"}
		exe, e := os.Executable()
		check(e)
		shell = "'" + strings.ReplaceAll(exe, "'", "''") + "' _rsh"
	}
	push := op == "push" || reverse
	if !yes && push && !dry {
		confirm("Send managed private keys to " + machine + " (" + dest + ")?")
	}
	previewPush := dry && push
	push = push && !dry
	mode := "_export"
	if dry {
		mode = "_preview"
	} else if push {
		mode = "_receive"
	}
	id := output(client, remote(dest, mode)...)
	require(valid(id) && strings.HasPrefix(id, "stage-"), "invalid remote stage")
	defer func() {
		if e := exec.Command(client, remote(dest, "_clean", id)...).Run(); e != nil {
			fmt.Fprintln(os.Stderr, "Check remote staging directory", id)
		}
	}()
	old := snapshot(ssh, true)
	m := files{}
	if push {
		blocks(old[conf], nil)
		validate(old)
		m = old
	}
	local := join(state, stage(m))
	defer os.RemoveAll(local)
	from, to := dest+":"+remoteBase+id+"/", local+"/"
	if push {
		from, to = to, from
	}
	run("rsync", "-r", "--chmod=D700,F600", "-e", shell, from, to)
	if push {
		require(valid(host), "invalid local name")
		run(client, remote(dest, "_apply", id, op, host, fmt.Sprint(dry), fmt.Sprint(yes))...)
		return
	}
	in := snapshot(local, false)
	_, ok := in[conf]
	require(ok, "peer not initialized")
	if dry {
		redact(old)
	}
	if previewPush {
		old, in = in, old
		old["config"] = []byte(include)
	}
	apply(old, merge(old, in, op == "sync" || op == "diff"), op, machine, dry, yes)
}
func internal(op string, args []string) {
	if op == "_export" || op == "_preview" || op == "_receive" {
		m := files{}
		if op != "_receive" {
			m = snapshot(ssh, false)
			if op == "_preview" {
				redact(m)
			}
		}
		fmt.Println(stage(m))
		return
	}
	require(len(args) > 0 && valid(args[0]) && strings.HasPrefix(args[0], "stage-"), "invalid stage")
	p := join(state, args[0])
	safe(p, true)
	if op == "_clean" {
		check(os.RemoveAll(p))
		return
	}
	require(op == "_apply" && len(args) == 5 && (args[1] == "push" || args[1] == "sync"), "invalid operation")
	old := snapshot(ssh, true)
	in := snapshot(p, false)
	_, ok := in[conf]
	require(ok, "source not initialized")
	apply(old, merge(old, in, args[1] == "sync"), args[1], args[2], args[3] == "true", args[4] == "true")
}

// Dry runs compare file digests without moving the keys themselves.
func redact(m files) {
	for n, b := range m {
		if strings.HasPrefix(n, keys+"/") {
			m[n] = []byte(hash(b))
		}
	}
}
