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
		rejected(t, func() { blocks([]byte(s)) })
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

func TestImportKeepsPatternsLocal(t *testing.T) {
	defaults := "Host *\n  ServerAliveInterval 30\n  IdentityFile ~/.ssh/local-only\n"
	pattern := "Host *.internal !excluded\n  ProxyJump gateway\n"
	named := "Host work\n    User git\n"
	for _, input := range []string{defaults + named + pattern, named + defaults + pattern, defaults + pattern + named} {
		got := importLocal(files{"config": []byte(include + input)}, nil)
		if string(got[conf]) != named || string(got["config"]) != include+defaults+pattern {
			t.Fatalf("incorrect split: %q", got)
		}
		if !equal(got, importLocal(got, nil)) {
			t.Fatal("reimport changed files")
		}
	}
	rejected(t, func() { importLocal(files{"config": []byte(include + named + defaults + named)}, nil) })
}

func TestImportIdentityPaths(t *testing.T) {
	home = t.TempDir()
	ssh = join(home, ".ssh")
	state = join(home, ".local/state/tailsync")
	mkdir(ssh)
	mkdir(join(ssh, "team"))
	mkdir(join(home, "other"))
	put(join(ssh, "team", "key"), []byte("one"))
	put(join(home, "other", "key"), []byte("two"))
	local := "Host disabled\n IdentityFile none\nHost missing\n IdentityFile ~/.ssh/gone\nHost relative\n IdentityFile ./key\n"
	input := "Host a\n IdentityFile ~/.ssh/team/key\nHost b\n IdentityFile " + home + "/other/key\n" + local
	got := importLocal(files{"config": []byte(include + input)}, nil)
	if string(got["config"]) != include+local || len(got) != 4 {
		t.Fatalf("unexpected migration: %v", names(got))
	}
	for alias, want := range map[string]string{"a": "one", "b": "two"} {
		block := blocks(got[conf])[alias]
		fields := strings.Fields(block)
		if len(fields) != 4 || string(got[strings.TrimPrefix(fields[3], "~/.ssh/")]) != want {
			t.Errorf("wrong identity for %s", alias)
		}
	}
}
