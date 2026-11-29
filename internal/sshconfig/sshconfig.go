// Package sshconfig reads the OpenSSH client config (~/.ssh/config) so SFTP
// connections can be pre-filled from hosts the user already set up.
//
// Supported: Host blocks (with * ? ! patterns), HostName, User, Port,
// IdentityFile and Include. Match blocks are skipped. As in OpenSSH, the
// first value found for a keyword wins.
package sshconfig

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

// Host is the resolved settings for one concrete Host alias.
type Host struct {
	Alias        string
	HostName     string // falls back to Alias when unset
	User         string
	Port         string
	IdentityFile string // absolute path, ~ expanded
}

type block struct {
	patterns []string
	opts     map[string]string // lower-case keyword -> first value
}

// DefaultPath returns %USERPROFILE%\.ssh\config.
func DefaultPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".ssh", "config")
}

// LoadDefault parses the user's ssh config. A missing file yields no hosts.
func LoadDefault() ([]Host, error) {
	p := DefaultPath()
	if p == "" {
		return nil, nil
	}
	return Load(p)
}

// Load parses path and returns every concrete (non-wildcard) Host alias with
// its options resolved, in file order.
func Load(path string) ([]Host, error) {
	var blocks []*block
	if err := parseFile(path, &blocks, 0); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	var hosts []Host
	seen := map[string]bool{}
	for _, b := range blocks {
		for _, p := range b.patterns {
			if p == "" || strings.ContainsAny(p, "*?!") || seen[p] {
				continue
			}
			seen[p] = true
			hosts = append(hosts, resolve(p, blocks))
		}
	}
	return hosts, nil
}

func resolve(alias string, blocks []*block) Host {
	get := func(key string) string {
		for _, b := range blocks {
			if !matches(alias, b.patterns) {
				continue
			}
			if v, ok := b.opts[key]; ok {
				return v
			}
		}
		return ""
	}
	h := Host{
		Alias:    alias,
		HostName: get("hostname"),
		User:     get("user"),
		Port:     get("port"),
	}
	if h.HostName == "" {
		h.HostName = alias
	} else {
		h.HostName = strings.ReplaceAll(h.HostName, "%h", alias)
	}
	if id := get("identityfile"); id != "" && !strings.EqualFold(id, "none") {
		h.IdentityFile = expandHome(id)
	}
	return h
}

// matches reports whether alias matches the Host pattern list. A negated
// pattern that matches excludes the host outright.
func matches(alias string, patterns []string) bool {
	ok := false
	for _, p := range patterns {
		neg := strings.HasPrefix(p, "!")
		if neg {
			p = p[1:]
		}
		if globMatch(strings.ToLower(p), strings.ToLower(alias)) {
			if neg {
				return false
			}
			ok = true
		}
	}
	return ok
}

// globMatch implements ssh's * and ? wildcards.
func globMatch(pat, s string) bool {
	for len(pat) > 0 {
		switch pat[0] {
		case '*':
			for i := 0; i <= len(s); i++ {
				if globMatch(pat[1:], s[i:]) {
					return true
				}
			}
			return false
		case '?':
			if s == "" {
				return false
			}
		default:
			if s == "" || s[0] != pat[0] {
				return false
			}
		}
		pat, s = pat[1:], s[1:]
	}
	return s == ""
}

func parseFile(path string, blocks *[]*block, depth int) error {
	if depth > 8 {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	// Options before the first Host line apply to every host.
	cur := &block{patterns: []string{"*"}, opts: map[string]string{}}
	*blocks = append(*blocks, cur)

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		key, args := splitLine(sc.Text())
		if key == "" {
			continue
		}
		switch key {
		case "host":
			cur = &block{patterns: args, opts: map[string]string{}}
			*blocks = append(*blocks, cur)
		case "match":
			// Unsupported: collect into a block that matches nothing.
			cur = &block{opts: map[string]string{}}
			*blocks = append(*blocks, cur)
		case "include":
			for _, a := range args {
				a = expandHome(a)
				if !filepath.IsAbs(a) {
					a = filepath.Join(filepath.Dir(DefaultPath()), a)
				}
				files, _ := filepath.Glob(a)
				for _, inc := range files {
					_ = parseFile(inc, blocks, depth+1)
				}
			}
			// Lines after an Include stay in the enclosing block.
			next := &block{patterns: cur.patterns, opts: map[string]string{}}
			*blocks = append(*blocks, next)
			cur = next
		default:
			if len(args) > 0 {
				if _, set := cur.opts[key]; !set {
					cur.opts[key] = args[0]
				}
			}
		}
	}
	return sc.Err()
}

// splitLine returns the lower-cased keyword and its arguments. It accepts
// both "Key value" and "Key=value" and honours double quotes.
func splitLine(line string) (string, []string) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return "", nil
	}
	i := strings.IndexAny(line, " \t=")
	if i < 0 {
		return strings.ToLower(line), nil
	}
	key := strings.ToLower(line[:i])
	rest := strings.TrimLeft(line[i:], " \t")
	rest = strings.TrimPrefix(rest, "=")
	rest = strings.TrimSpace(rest)

	var args []string
	for rest != "" {
		if rest[0] == '"' {
			end := strings.IndexByte(rest[1:], '"')
			if end < 0 {
				args = append(args, rest[1:])
				break
			}
			args = append(args, rest[1:end+1])
			rest = strings.TrimLeft(rest[end+2:], " \t")
			continue
		}
		j := strings.IndexAny(rest, " \t")
		if j < 0 {
			args = append(args, rest)
			break
		}
		args = append(args, rest[:j])
		rest = strings.TrimLeft(rest[j:], " \t")
	}
	return key, args
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[1:])
		}
	}
	if strings.HasPrefix(p, "%d") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[2:])
		}
	}
	return filepath.FromSlash(p)
}
