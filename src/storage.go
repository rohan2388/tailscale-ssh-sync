package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

var home, ssh, state string

const keys = "ssh-sync-keys"
const conf = "ssh-sync-config"
const include = "Include ~/.ssh/ssh-sync-config\nHost *\n"

type files map[string][]byte

func check(e error) {
	if e != nil {
		panic(e)
	}
}
func require(ok bool, msg string) {
	if !ok {
		panic(msg)
	}
}
func join(s ...string) string { return filepath.Join(s...) }
func names[T any](m map[string]T) []string {
	var n []string
	for k := range m {
		n = append(n, k)
	}
	slices.Sort(n)
	return n
}
func exists(p string) bool {
	_, e := os.Lstat(p)
	if os.IsNotExist(e) {
		return false
	}
	check(e)
	return true
}
func safe(p string, dir bool) {
	checkPath(p, dir, 0022)
}

// A private ~/.local prevents group members from traversing into bin.
// Only relax group write for this directory, never for SSH or state files.
func ensureBin(bin string) {
	parent := filepath.Dir(bin)
	safe(parent, true)
	info, err := os.Lstat(parent)
	check(err)
	if exists(bin) && info.Mode().Perm()&0011 == 0 {
		checkPath(bin, true, 0002)
		return
	}
	mkdir(bin)
}

func checkPath(p string, dir bool, forbidden os.FileMode) {
	i, e := os.Lstat(p)
	check(e)
	require((dir && i.IsDir() || !dir && i.Mode().IsRegular()) && i.Sys().(*syscall.Stat_t).Uid == uint32(os.Getuid()) && i.Mode().Perm()&forbidden == 0, "unsafe ownership, permissions or file type: "+p)
}
func mkdir(p string) {
	if !exists(p) {
		check(os.Mkdir(p, 0700))
	}
	safe(p, true)
}
func read(p string) []byte { safe(p, false); b, e := os.ReadFile(p); check(e); return b }
func put(p string, b []byte) {
	if exists(p) {
		safe(p, false)
	}
	f, e := os.CreateTemp(filepath.Dir(p), ".tailsync-")
	check(e)
	defer os.Remove(f.Name())
	_, e = f.Write(b)
	if e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	check(e)
	check(ce)
	check(os.Rename(f.Name(), p))
}
func entries(p string) []os.DirEntry { safe(p, true); d, e := os.ReadDir(p); check(e); return d }
func snapshot(root string, local bool) files {
	m := files{}
	if !exists(root) {
		return m
	}
	safe(root, true)
	for _, n := range []string{"config", conf} {
		if (local || n == conf) && exists(join(root, n)) {
			m[n] = read(join(root, n))
		}
	}
	dir := join(root, keys)
	if exists(dir) {
		for _, d := range entries(dir) {
			require(valid(d.Name()), "unsupported key filename "+d.Name())
			m[keys+"/"+d.Name()] = read(join(dir, d.Name()))
		}
	}
	return m
}
func lock() func() {
	for _, p := range []string{".local", ".local/state", ".local/state/tailsync", ".local/state/tailsync/backups"} {
		mkdir(join(home, p))
	}
	f, e := os.Open(state)
	check(e)
	check(syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB))
	return func() { f.Close() }
}

type manifest struct {
	Time, Operation, Source, Destination string
	Hashes                               map[string]string
	Modes                                map[string]os.FileMode
}

func hash(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func verify(id string) files {
	require(valid(id), "invalid backup ID")
	p := join(state, "backups", id)
	safe(p, true)
	var meta manifest
	check(json.Unmarshal(read(join(p, "manifest.json")), &meta))
	m := snapshot(p, true)
	require(meta.Hashes != nil && len(m) == len(meta.Hashes), "incomplete backup")
	for n, b := range m {
		require(hash(b) == meta.Hashes[n], "backup checksum mismatch: "+n)
	}
	return m
}
func backup(m files, op, src string) string {
	now := time.Now().UTC()
	host, _ := os.Hostname()
	meta := manifest{now.Format(time.RFC3339Nano), op, src, host, map[string]string{}, map[string]os.FileMode{}}
	base := join(state, "backups")
	id := now.Format("2006-01-02_15-04-05.000000000Z") + "_" + op
	p, e := os.MkdirTemp(base, ".pending-")
	check(e)
	defer os.RemoveAll(p)
	mkdir(join(p, keys))
	for n, b := range m {
		info, e := os.Stat(join(ssh, n))
		check(e)
		meta.Modes[n] = info.Mode().Perm()
		meta.Hashes[n] = hash(b)
		put(join(p, n), b)
	}
	b, e := json.MarshalIndent(meta, "", "  ")
	check(e)
	put(join(p, "manifest.json"), b)
	check(os.Rename(p, join(base, id)))
	verify(id)
	fmt.Println("Verified backup", id)
	return id
}
func writeState(old, next files) {
	mkdir(ssh)
	mkdir(join(ssh, keys))
	for _, n := range names(next) {
		if v, ok := old[n]; !ok || !bytes.Equal(v, next[n]) {
			put(join(ssh, n), next[n])
		}
	}
	for n := range old {
		if _, ok := next[n]; !ok {
			check(os.Remove(join(ssh, n)))
		}
	}
}
func apply(old, next files, op, src string, dry, yes bool) {
	count := 0
	destructive := false
	for _, n := range names(old) {
		if b, ok := next[n]; !ok {
			fmt.Println("-", n)
			count++
			destructive = true
		} else if !bytes.Equal(b, old[n]) {
			fmt.Println("~", n)
			count++
			destructive = true
		}
	}
	for _, n := range names(next) {
		if _, ok := old[n]; !ok {
			fmt.Println("+", n)
			count++
		}
	}
	if count == 0 {
		fmt.Println("Already up to date")
		return
	}
	if dry {
		return
	}
	if op != "restore" && op != "install" {
		validate(next)
	}
	if !yes && (destructive || op != "install") {
		confirm("Apply these changes?")
	}
	require(equal(snapshot(ssh, true), old), "SSH files changed, retry")
	id := backup(old, op, src)
	defer func() {
		if r := recover(); r != nil {
			fmt.Fprintln(os.Stderr, "Rolling back from", id)
			writeState(snapshot(ssh, true), verify(id))
			panic(r)
		}
	}()
	writeState(old, next)
	require(equal(snapshot(ssh, true), next), "post-write verification failed")
}
func equal(a, b files) bool {
	if len(a) != len(b) {
		return false
	}
	for n, v := range a {
		if w, ok := b[n]; !ok || !bytes.Equal(v, w) {
			return false
		}
	}
	return true
}
func backups() []string {
	var ids []string
	for _, d := range entries(join(state, "backups")) {
		if d.IsDir() && !strings.HasPrefix(d.Name(), ".") {
			ids = append(ids, d.Name())
		}
	}
	slices.Reverse(ids)
	return ids
}
