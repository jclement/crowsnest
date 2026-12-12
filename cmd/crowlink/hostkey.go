package main

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/ssh"
)

// Only the signed host-bound login form reaches this function. User names
// have already been checked for printable ASCII, excluding the delimiters.
func hostScope(user string, host, key ssh.PublicKey) scope {
	return scope{"ssh-host", "User " + user + "\nHost key " + ssh.FingerprintSHA256(host) + "\nUser key " + ssh.FingerprintSHA256(key)}
}

// A local name is only a hint for the approval dialog. It never participates
// in matching and is never sent to the requesting computer.
func knownHostLabel(host ssh.PublicKey) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	file, err := os.Open(filepath.Join(home, ".ssh", "known_hosts")) //nolint:gosec // fixed local OpenSSH file
	if err != nil {
		return ""
	}
	defer func() { _ = file.Close() }()
	lines := bufio.NewScanner(file)
	for lines.Scan() {
		marker, names, key, _, _, e := ssh.ParseKnownHosts(lines.Bytes())
		if e != nil || marker != "" || ssh.FingerprintSHA256(key) != ssh.FingerprintSHA256(host) {
			continue
		}
		for _, name := range names {
			if clean.MatchString(name) && !strings.ContainsAny(name, "|*?!") {
				return name
			}
		}
	}
	return ""
}
