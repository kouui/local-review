package workspace

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Which paths of the working tree local-review shows and touches: the one rule that listing,
// reading (the Snapshot view, comments, the HTML preview) and writing (the editor, the file
// operations) all go by. A path is
//
//   - never listed, read or written when it is in a .git directory (InGit) or looks like it holds
//     a secret (Secret), whatever the reviewer asks for: by the name it is asked for, and by
//     where its symlinks lead (Denied);
//   - hidden, unless the reviewer asks to see hidden paths, when the workspace hides it: in a
//     git worktree, when git ignores it (Hidden, and HiddenEntries to list such paths). The
//     Snapshot view's "show ignored files" asks for them (Rule.ShowHidden).
//
// Denied and the first part of Rule.Check are the same for every workspace. A workspace without
// git (issue #8) only has its own Hidden and HiddenEntries: default-hidden folders such as
// node_modules and .venv, plus configuration, instead of git's ignore rules.
//
// The workspace's own operations refuse what Denied refuses on their own (reads, writes, the
// entries of a folder copied or listed); a Check given to them adds the rest of the rule, for the
// path as named and for where its symlinks lead.

var (
	// ErrSecret is returned for a path that looks like it holds a secret (see Secret).
	ErrSecret = errors.New("secret-looking files (.env, keys and the like) are off limits")
	// ErrHidden is returned for a path the workspace hides (git ignores it) when hidden paths
	// are not shown.
	ErrHidden = errors.New("ignored files are shown only with “show ignored files” on")
)

// Check refuses paths (slash-separated, relative to the root) that an operation may not touch,
// with the first refusal. Operations call it with the path as named and, when they differ, with
// its symlinks resolved; a folder copy with the entries of each folder copied, all at once.
type Check func(paths ...string) error

// secretExact are names that hold credentials and little else; secretSuffix are the extensions
// of key files and key stores; secretPrefix the names of SSH keys (and their .pub halves).
var (
	secretExact  = []string{".env", ".netrc", "_netrc", ".pypirc", ".git-credentials", ".htpasswd", "credentials.json"}
	secretSuffix = []string{".key", ".pem", ".p12", ".pfx", ".ppk", ".keystore", ".jks"}
	secretPrefix = []string{"id_rsa", "id_dsa", "id_ecdsa", "id_ed25519"}
	// envTemplate are the last parts of .env.* names that are templates, not secrets.
	envTemplate = []string{"example", "sample", "template", "dist"}
)

// SecretName reports whether a file or folder name looks like it holds a secret, in any letter
// case:
//
//	.env  .env.*  (but not .env.example, .env.sample, .env.template, .env.dist, nor
//	              .env.<anything>.example and so on: templates meant to be shared)
//	*.key  *.pem  *.p12  *.pfx  *.ppk  *.keystore  *.jks
//	id_rsa*  id_dsa*  id_ecdsa*  id_ed25519*
//	.netrc  _netrc  .pypirc  .git-credentials  .htpasswd  credentials.json
//
// Left out on purpose: .npmrc (usually a project's registry settings, which must stay
// reviewable; a token in it is the exception), *.env such as app.env (ordinary names), and
// certificates (*.crt, *.cer), which are public.
func SecretName(name string) bool {
	n := strings.ToLower(name)
	for _, s := range secretExact {
		if n == s {
			return true
		}
	}
	if strings.HasPrefix(n, ".env.") {
		last := n[strings.LastIndex(n, ".")+1:]
		for _, t := range envTemplate {
			if last == t {
				return false
			}
		}
		return true
	}
	for _, s := range secretSuffix {
		if strings.HasSuffix(n, s) {
			return true
		}
	}
	for _, s := range secretPrefix {
		if strings.HasPrefix(n, s) {
			return true
		}
	}
	return false
}

// Secret reports whether a slash-separated path is, or is in, something secret-looking (see
// SecretName): a folder named like one is off limits with all that is in it.
func Secret(p string) bool {
	for _, seg := range strings.Split(p, "/") {
		if SecretName(seg) {
			return true
		}
	}
	return false
}

// Denied refuses what is never listed, read or written, whatever is asked: a path in .git
// (ErrGitDir) or a secret-looking one (ErrSecret). It applies to tracked files too, and to the
// files of every revision: the rule goes by names alone, the same with git and without.
func Denied(p string) error {
	switch {
	case InGit(p):
		return fmt.Errorf("%w: %s", ErrGitDir, p)
	case Secret(p):
		return fmt.Errorf("%w: %s", ErrSecret, p)
	}
	return nil
}

// Rule is the whole rule for one request: what Denied refuses, and what the workspace hides
// unless ShowHidden (the Snapshot view's "show ignored files").
type Rule struct {
	WS         Workspace
	ShowHidden bool
}

// Check refuses paths the rule doesn't show: Denied, or hidden while hidden paths aren't shown
// (ErrHidden), asking the workspace once about all of them. It is a Check for the workspace's
// operations.
func (r Rule) Check(paths ...string) error {
	for _, p := range paths {
		if err := Denied(p); err != nil {
			return err
		}
	}
	if r.ShowHidden || len(paths) == 0 {
		return nil
	}
	hidden, err := r.WS.Hidden(paths)
	if err != nil {
		return err
	}
	for _, p := range paths {
		if hidden[p] {
			return fmt.Errorf("%w: %s", ErrHidden, p)
		}
	}
	return nil
}

// Filter keeps the paths the rule shows, in their order, asking the workspace once about all of
// them.
func (r Rule) Filter(paths []string) ([]string, error) {
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		if Denied(p) == nil {
			out = append(out, p)
		}
	}
	if r.ShowHidden || len(out) == 0 {
		return out, nil
	}
	hidden, err := r.WS.Hidden(out)
	if err != nil {
		return nil, err
	}
	kept := out[:0]
	for _, p := range out {
		if !hidden[p] {
			kept = append(kept, p)
		}
	}
	return kept, nil
}

// Listed keeps the entries of a listing (paths the rule shows by their names) whose symlinks
// lead where the rule shows too: a link to .env, or to a file git ignores while ignored files
// aren't shown, is not listed, as it could not be read; nor is a file reached through a link to
// such a folder (a tracked public/config.txt once public is a link to .env). A link that leads
// nowhere, or out of the root, is listed as it is (reading it fails).
func (r Rule) Listed(paths []string) ([]string, error) {
	real := map[string]string{}
	var reals []string
	links := map[string]bool{}
	for _, p := range paths {
		if !beyondLink(r.WS.Root(), p, links) {
			fi, err := os.Lstat(filepath.Join(r.WS.Root(), filepath.FromSlash(p)))
			if err != nil || fi.Mode()&fs.ModeSymlink == 0 {
				continue
			}
		}
		if q, err := r.WS.RealPath(p); err == nil && q != p {
			real[p] = q
			reals = append(reals, q)
		}
	}
	if len(real) == 0 {
		return paths, nil
	}
	shown, err := r.Filter(reals)
	if err != nil {
		return nil, err
	}
	ok := map[string]bool{}
	for _, q := range shown {
		ok[q] = true
	}
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		if q, link := real[p]; !link || ok[q] {
			out = append(out, p)
		}
	}
	return out, nil
}

// Hidden is which of paths git ignores (git check-ignore: a tracked file never is). A path beyond
// a symlink to a folder is none of git's (git refuses to say): it is judged by where the link
// leads, which the operations check as well.
func (w *gitWorkspace) Hidden(paths []string) (map[string]bool, error) {
	links := map[string]bool{} // folders on the way, and whether each is a link
	var asked []string
	for _, p := range paths {
		if !beyondLink(w.repo.Root, p, links) {
			asked = append(asked, p)
		}
	}
	return w.repo.IgnoredOf(asked)
}

// beyondLink reports whether a folder on the way to p (under root) is a symlink, each looked up
// once in links.
func beyondLink(root, p string, links map[string]bool) bool {
	for i := strings.IndexByte(p, '/'); i >= 0; i = nextSlash(p, i) {
		d := p[:i]
		link, seen := links[d]
		if !seen {
			fi, err := os.Lstat(filepath.Join(root, filepath.FromSlash(d)))
			link = err == nil && fi.Mode()&fs.ModeSymlink != 0
			links[d] = link
			if err != nil {
				return false // nothing there: no link on the way
			}
		}
		if link {
			return true
		}
	}
	return false
}

func nextSlash(p string, i int) int {
	j := strings.IndexByte(p[i+1:], '/')
	if j < 0 {
		return -1
	}
	return i + 1 + j
}

// HiddenEntries lists what git ignores: ignored files one by one, and folders git ignores as a
// whole once, without what is in them (they may be as big as node_modules).
func (w *gitWorkspace) HiddenEntries() (files, dirs []string, err error) {
	return w.repo.IgnoredEntries()
}

// denied is Denied for a path and, when it is another, where its symlinks lead; then check, if
// any, for both.
func denied(p, real string, check Check) error {
	for i, q := range []string{p, real} {
		if i == 1 && (q == p || q == "") {
			break
		}
		if err := Denied(q); err != nil {
			return err
		}
		if check != nil {
			if err := check(q); err != nil {
				return err
			}
		}
	}
	return nil
}

// childPath is a folder's entry's path ("" is the root).
func childPath(dir, name string) string {
	if dir == "" {
		return name
	}
	return path.Join(dir, name)
}
