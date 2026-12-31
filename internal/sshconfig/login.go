package sshconfig

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// Login is what the configuration says about the keys for one host.
type Login struct {
	Agent string   // "" when nothing is said, or "none"
	Files []string // in order; a .pub names a key that the agent has
	Only  bool     // no other keys of the agent
	Off   bool     // no keys at all
}

// Login finds the options for the host at address. name is what the user calls
// it: that counts when the configuration has it for the same address.
func (c *Config) Login(name, address, user string, port int) (l Login, err error) {
	host := address
	opts, err := c.Options(address, user)
	if err == nil && name != "" && !strings.EqualFold(name, address) {
		alias, e := c.Options(name, user)
		for _, o := range alias {
			if o.Key == "hostname" {
				if strings.EqualFold(Fill(o.Args[0], map[byte]string{'h': name, '%': "%"}), address) {
					opts, host = alias, name
				}
				break
			}
		}
		err = e
	}
	if err != nil {
		return l, err
	}
	tokens := map[byte]string{'%': "%", 'd': c.home, 'h': address, 'n': host, 'p': strconv.Itoa(port), 'r': user}
	seen := map[string]bool{}
	for _, o := range opts {
		v := o.Args[0]
		if o.Key == "identityfile" {
			if f := c.keyPath(v, tokens); f != "" && len(l.Files) < 20 {
				l.Files = append(l.Files, f)
			}
			continue
		}
		if seen[o.Key] {
			continue
		}
		seen[o.Key] = true
		switch o.Key {
		case "identityagent":
			l.Agent = c.agent(v, tokens)
		case "identitiesonly":
			l.Only = strings.EqualFold(v, "yes")
		case "pubkeyauthentication":
			l.Off = strings.EqualFold(v, "no")
		}
	}
	return l, nil
}

func (c *Config) keyPath(v string, tokens map[byte]string) string {
	v = c.Expand(v, tokens)
	if v == "" || strings.EqualFold(v, "none") || Network(v) {
		return ""
	}
	if !filepath.IsAbs(v) {
		v = filepath.Join(c.home, ".ssh", v)
	}
	return filepath.Clean(v)
}

func (c *Config) agent(v string, tokens map[byte]string) string {
	switch {
	case strings.EqualFold(v, "none"):
		return "none"
	case v == "SSH_AUTH_SOCK":
		return ""
	case strings.HasPrefix(v, "$") && !strings.HasPrefix(v, "${"):
		v = os.Getenv(v[1:])
	default:
		v = c.Expand(v, tokens)
	}
	v = filepath.FromSlash(v)
	if runtime.GOOS == "windows" && Network(v) && !LocalPipe(v) {
		return ""
	}
	return v
}
