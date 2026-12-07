package workspace

import (
	"errors"
	"strings"
	"testing"
)

func TestSecretNames(t *testing.T) {
	for name, want := range map[string]bool{
		".env": true, ".ENV": true, ".env.local": true, ".env.production": true, ".env.": true,
		".env.example": false, ".env.sample": false, ".env.template": false, ".env.dist": false, ".env.local.example": false,
		".environment": false, "env": false, "app.env": false, ".envrc": false,
		"server.key": true, "a.pem": true, "cert.PEM": true, "x.p12": true, "x.pfx": true, "x.ppk": true, "debug.keystore": true,
		"release.jks": true, ".keystore": true, "keys.go": false, "monkey": false, "pem.txt": false,
		"id_rsa": true, "id_rsa.pub": true, "id_dsa": true, "id_ecdsa": true, "id_ecdsa_sk": true, "id_ed25519": true, "ID_RSA": true,
		"id_rs": false, "my_id_rsa": false,
		".netrc": true, "_netrc": true, ".pypirc": true, ".git-credentials": true, ".htpasswd": true, "credentials.json": true,
		".npmrc": false, "credentials.txt": false, "server.crt": false, "README.md": false,
	} {
		if got := SecretName(name); got != want {
			t.Errorf("SecretName(%q) = %v; want %v", name, got, want)
		}
	}
	for p, want := range map[string]bool{"a/b/.env": true, ".env/lib/x.py": true, "certs/server.key": true, "keys.p12/x": true,
		"src/env.ts": false, "docs/.env.example": false} {
		if got := Secret(p); got != want {
			t.Errorf("Secret(%q) = %v; want %v", p, got, want)
		}
	}
	for p, want := range map[string]error{".git/config": ErrGitDir, "a/.GIT/x": ErrGitDir, "a/.env": ErrSecret, "a/b.txt": nil} {
		if err := Denied(p); !errors.Is(err, want) || (want == nil) != (err == nil) {
			t.Errorf("Denied(%q) = %v; want %v", p, err, want)
		}
	}
}

// hiding is a workspace that hides what its map says.
type hiding struct {
	Workspace
	hidden map[string]bool
	asked  int
}

func (h *hiding) Hidden(paths []string) (map[string]bool, error) {
	h.asked++
	out := map[string]bool{}
	for _, p := range paths {
		out[p] = h.hidden[p]
	}
	return out, nil
}

func TestRuleChecksAndFilters(t *testing.T) {
	ws := &hiding{hidden: map[string]bool{"debug.log": true}}
	off, on := Rule{WS: ws}, Rule{WS: ws, ShowHidden: true}
	for p, want := range map[string][2]error{
		"a.txt": {nil, nil}, "debug.log": {ErrHidden, nil}, ".env": {ErrSecret, ErrSecret}, ".git/HEAD": {ErrGitDir, ErrGitDir},
	} {
		for i, r := range []Rule{off, on} {
			if err := r.Check(p); !errors.Is(err, want[i]) || (want[i] == nil) != (err == nil) {
				t.Errorf("Check(%q) with ShowHidden %v = %v; want %v", p, r.ShowHidden, err, want[i])
			}
		}
	}
	ws.asked = 0
	all := []string{"a.txt", ".env", "debug.log", ".git/HEAD", "b/c.txt"}
	if got, _ := off.Filter(all); len(got) != 2 || got[0] != "a.txt" || got[1] != "b/c.txt" || ws.asked != 1 {
		t.Errorf("Filter off: %v (asked %d times)", got, ws.asked)
	}
	if got, _ := on.Filter(all); len(got) != 3 || got[1] != "debug.log" || ws.asked != 1 {
		t.Errorf("Filter on: %v (asked %d times)", got, ws.asked)
	}
	// Several paths at once (a folder's entries, as a copy checks them): asked once.
	ws.asked = 0
	if err := off.Check("a.txt", "b/c.txt", "debug.log"); !errors.Is(err, ErrHidden) || !strings.Contains(err.Error(), "debug.log") || ws.asked != 1 {
		t.Errorf("Check off of several: %v (asked %d times)", err, ws.asked)
	}
	if err := off.Check("a.txt", "b/c.txt"); err != nil || on.Check("a.txt", "debug.log") != nil {
		t.Errorf("Check of shown paths: %v", err)
	}
}
