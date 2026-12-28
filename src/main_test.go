package main

import (
	"os"
	"strings"
	"testing"
)

func rejected(t *testing.T, f func()) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Error("expected rejection")
		}
	}()
	f()
}

func TestRejectUntrustedInput(t *testing.T) {
	for _, s := range []string{"Host *", "Host a\n Match exec foo", "Host a\n Include /tmp/file", "Host a\n IdentityFile ~/.ssh/id_rsa", "Host a\n LocalCommand whoami", "Host a\nHost A"} {
		rejected(t, func() { blocks([]byte(s), nil) })
	}
	rejected(t, func() { merge(files{}, files{conf: nil}, true) })
	rejected(t, func() { merge(files{conf: []byte("Host a\n User x")}, files{conf: []byte("Host a\n User y")}, false) })
}
func TestPeerResolution(t *testing.T) {
	p := peer{HostName: "box", DNSName: "box.test.", TailscaleIPs: []string{"100.64.0.1"}, Online: true}
	s := network{Peer: map[string]peer{"a": p}}
	if resolve(s, "alice@box.test") != "alice@100.64.0.1" {
		t.Fatal("wrong peer")
	}
	s.Peer["b"] = p
	rejected(t, func() { resolve(s, "box") })
	p.TailscaleIPs = []string{"192.0.2.5"}
	s.Peer = map[string]peer{"a": p}
	rejected(t, func() { resolve(s, "box") })
}
func TestSnapshotIsolation(t *testing.T) {
	home = t.TempDir()
	ssh = join(home, ".ssh")
	state = join(home, ".local/state/tailsync")
	defer lock()()
	rejected(t, func() { lock()() })
	mkdir(ssh)
	mkdir(join(ssh, keys))
	put(join(ssh, "config"), []byte("Host local\n"))
	put(join(ssh, "authorized_keys"), []byte("leave alone"))
	old := snapshot(ssh, true)
	id := backup(old, "backup", "local")
	if len(old) != 1 || !equal(verify(id), old) {
		t.Fatal("wrong snapshot")
	}
	check(os.Symlink(join(ssh, "authorized_keys"), join(ssh, keys, "link")))
	rejected(t, func() { snapshot(ssh, true) })
	if !strings.Contains(string(read(join(ssh, "authorized_keys"))), "leave alone") {
		t.Fatal("changed unrelated file")
	}
}
