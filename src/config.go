package main

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var simple = regexp.MustCompile("^[a-zA-Z0-9_][a-zA-Z0-9_.@+-]*$")

func valid(s string) bool { return simple.MatchString(s) }

const prefix = "~/.ssh/" + keys + "/"

func attach(m files) {
	s := string(m["config"])
	if !strings.HasPrefix(s, include) {
		require(!strings.Contains(s, "~/.ssh/"+conf), "existing managed Include needs review")
		m["config"] = []byte(include + s)
	}
	if _, ok := m[conf]; !ok {
		m[conf] = []byte{}
	}
}

// Only accept literal aliases and a small, non-executable subset of ssh_config.
func blocks(data []byte, imported files) map[string]string {
	out := map[string]string{}
	var aliases []string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if i := strings.Index(line, " #"); i >= 0 {
			line = line[:i]
		}
		f := strings.Fields(line)
		require(len(f) >= 2, "unsupported SSH syntax: "+f[0])
		k := strings.ToLower(f[0])
		if k == "host" {
			aliases = f[1:]
			for _, a := range aliases {
				a = strings.ToLower(a)
				require(valid(a) && out[a] == "", "unsupported or duplicate alias: "+a)
				out[a] = "Host " + a + "\n"
			}
			continue
		}
		require(len(aliases) > 0 && len(f) == 2, "expected simple Host blocks, found "+k)
		v := f[1]
		switch k {
		case "identityfile":
			v = strings.Trim(v, "\"")
			name := filepath.Base(v)
			require(valid(name), "invalid key filename")
			if imported != nil {
				if strings.HasPrefix(v, "~/") {
					v = join(home, v[2:])
				}
				require(filepath.Dir(v) == ssh || filepath.Dir(v) == join(ssh, keys), "identity must be directly under ~/.ssh or "+prefix)
				for _, suffix := range []string{"", ".pub"} {
					if suffix != "" && !exists(v+suffix) {
						continue
					}
					b := read(v + suffix)
					n := keys + "/" + name + suffix
					if old, ok := imported[n]; ok {
						require(bytes.Equal(old, b), "duplicate key "+name)
					}
					imported[n] = b
				}
			} else {
				require(v == prefix+name, "unmanaged identity path")
			}
			v = prefix + name
		case "hostname", "user", "port", "identitiesonly", "serveraliveinterval", "serveralivecountmax", "addressfamily", "connecttimeout", "compression", "preferredauthentications":
			require(valid(v) || regexp.MustCompile("^[a-fA-F0-9:]+$").MatchString(v), "unsupported value for "+k)
		default:
			panic("unsupported SSH directive: " + k)
		}
		for _, a := range aliases {
			out[strings.ToLower(a)] += "    " + f[0] + " " + v + "\n"
		}
	}
	return out
}
func render(m map[string]string) []byte {
	var b strings.Builder
	for _, n := range names(m) {
		b.WriteString(m[n])
	}
	return []byte(b.String())
}
func merge(old, in files, mirror bool) files {
	next := maps.Clone(old)
	attach(next)
	a, b := blocks(old[conf], nil), blocks(in[conf], nil)
	if _, local := in["config"]; !local {
		for _, line := range strings.Split(strings.TrimPrefix(string(old["config"]), include), "\n") {
			f := strings.Fields(line)
			if len(f) < 2 || !strings.EqualFold(f[0], "Host") {
				continue
			}
			for _, alias := range f[1:] {
				require(b[strings.ToLower(alias)] == "", "conflict with unmanaged Host "+alias)
			}
		}
	}
	if mirror {
		hasKeys := false
		for n := range in {
			if strings.HasPrefix(n, keys+"/") {
				hasKeys = true
			}
		}
		require(hasKeys || len(b) > 0, "refusing empty mirror source")
		for n := range next {
			if strings.HasPrefix(n, keys+"/") {
				delete(next, n)
			}
		}
		for n := range a {
			if b[n] == "" {
				fmt.Println("- Host", n)
			}
		}
		a = map[string]string{}
	}
	for n, v := range in {
		if !strings.HasPrefix(n, keys+"/") {
			continue
		}
		if prev, ok := next[n]; ok {
			require(bytes.Equal(prev, v), "conflicting key: "+n)
		}
		next[n] = v
	}
	for n, v := range b {
		require(a[n] == "" || a[n] == v, "conflicting Host: "+n)
		if a[n] != v {
			fmt.Println("Set Host", n)
		}
		a[n] = v
	}
	next[conf] = render(a)
	for _, l := range strings.Split(string(next[conf]), "\n") {
		f := strings.Fields(l)
		if len(f) == 2 && strings.EqualFold(f[0], "IdentityFile") {
			require(len(next[strings.TrimPrefix(f[1], "~/.ssh/")]) > 0, "missing "+f[1])
		}
	}
	return next
}
func importLocal(old files, args []string) files {
	in := files{}
	data := strings.TrimPrefix(string(old["config"]), include)
	if len(args) > 0 {
		data = ""
		for _, n := range args {
			require(valid(n), "invalid key name")
			in[keys+"/"+n] = read(join(ssh, n))
			if exists(join(ssh, n+".pub")) {
				in[keys+"/"+n+".pub"] = read(join(ssh, n+".pub"))
			}
		}
	}
	in[conf] = render(blocks([]byte(data), in))
	in["config"] = nil
	next := merge(old, in, false)
	if len(args) == 0 {
		next["config"] = []byte(include)
	}
	return next
}

// Validate only the normalized, allowlisted managed config, never local Match exec rules.
func validate(m files) {
	p, e := os.MkdirTemp(state, "validate-")
	check(e)
	defer os.RemoveAll(p)
	for n, b := range m {
		if strings.HasPrefix(n, keys+"/") {
			file := join(p, filepath.Base(n))
			put(file, b)
			output("ssh-keygen", "-lf", file)
		}
	}
	file := join(p, ".config")
	put(file, m[conf])
	output("ssh", "-G", "-T", "-F", file, "tailsync-check.invalid")
}
