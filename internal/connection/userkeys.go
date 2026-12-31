package connection

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/geekterm/geekterm/internal/keys"
	"github.com/geekterm/geekterm/internal/sshconfig"
	"golang.org/x/crypto/ssh"
)

// The keys that ssh itself would use: those of ~/.ssh/config for the host, or
// else the ones with the usual names.

// ownKey is a key the user has in a file, or names with its public half.
type ownKey struct {
	pub    ssh.PublicKey
	cert   *ssh.Certificate
	signer ssh.Signer // nil when only the agent has it
}

func (a *auth) sshConfig() (l sshconfig.Login) {
	if a.d.NoDefaultKeys {
		return l
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return l
	}
	say := func(path string, err error) bool {
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			a.d.UI.Notice(path + ": " + err.Error())
			return true
		}
		return false
	}
	c, err := sshconfig.Read(filepath.Join(home, ".ssh", "config"), home, nil)
	if say("~/.ssh/config", err) {
		return l
	}
	if p := systemConfig(); p != "" && say(p, c.Also(p)) {
		// What the user has written counts all the same.
		if c, err = sshconfig.Read(filepath.Join(home, ".ssh", "config"), home, nil); err != nil {
			return l
		}
	}
	if l, err = c.Login(a.t.Name, a.t.Host, a.user, a.t.Port); err != nil {
		say("~/.ssh/config", err)
	}
	return l
}

// systemConfig is the file for all users of the computer. ssh reads it after
// the user's own, so it only says what that one does not.
var systemConfig = func() string {
	if runtime.GOOS != "windows" {
		return "/etc/ssh/ssh_config"
	}
	if d := os.Getenv("ProgramData"); filepath.IsAbs(d) && !sshconfig.Network(d) {
		// Any user may make a folder there, if nobody has yet.
		if p := filepath.Join(d, "ssh", "ssh_config"); ofTheSystem(filepath.Dir(p)) && ofTheSystem(p) {
			return p
		}
	}
	return ""
}

func usualKeys() (out []string) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	for _, n := range []string{"id_ed25519", "id_ecdsa", "id_rsa"} {
		out = append(out, filepath.Join(home, ".ssh", n))
	}
	return out
}

// ownKeys reads the files. A file that is not there or cannot be read is
// passed over, like ssh does.
func (a *auth) ownKeys(files []string) (out []ownKey) {
	for _, f := range files {
		var k ownKey
		if b, err := keys.Read(f); err == nil {
			s, err := keys.Parse(b, nil)
			var locked *ssh.PassphraseMissingError
			switch {
			case err == nil:
				if k.signer, err = ssh.NewSignerFromSigner(s); err == nil {
					k.pub = k.signer.PublicKey()
				}
			case errors.As(err, &locked):
				if k.pub = locked.PublicKey; k.pub == nil {
					k.pub = publicKey(f + ".pub")
				}
				if k.pub != nil && !a.t.noLocked {
					k.signer = &lockedKey{a: a, path: f, pub: k.pub}
				}
			default:
				k.pub, _, _, _, _ = ssh.ParseAuthorizedKey(b)
			}
			clear(b)
		} else {
			k.pub = publicKey(f + ".pub") // the agent may have the rest
		}
		if k.pub == nil {
			continue
		}
		if c, err := keys.Certificate(keys.CertFor(f)); err == nil && !keys.Expired(c, time.Now()) {
			k.cert = c
		}
		out = append(out, k)
	}
	return out
}

func publicKey(path string) ssh.PublicKey {
	b, err := keys.Read(path)
	if err != nil {
		return nil
	}
	k, _, _, _, _ := ssh.ParseAuthorizedKey(b)
	return k
}

// lockedKey is a key file with a passphrase. It is asked for when the server
// has said that it accepts the key, and never for nothing.
type lockedKey struct {
	a    *auth
	path string
	pub  ssh.PublicKey
	open ssh.AlgorithmSigner
}

func (k *lockedKey) PublicKey() ssh.PublicKey { return k.pub }

func (k *lockedKey) Sign(r io.Reader, data []byte) (*ssh.Signature, error) {
	return k.SignWithAlgorithm(r, data, "")
}

func (k *lockedKey) SignWithAlgorithm(r io.Reader, data []byte, algorithm string) (*ssh.Signature, error) {
	if k.open == nil {
		if err := k.unlock(); err != nil {
			k.a.declined = true
			return nil, err
		}
	}
	return k.open.SignWithAlgorithm(r, data, algorithm)
}

func (k *lockedKey) unlock() error {
	b, err := keys.Read(k.path)
	if err != nil {
		return err
	}
	defer clear(b)
	try := func(pass string) error {
		s, err := keys.Parse(b, []byte(pass))
		if err != nil {
			return err
		}
		x, err := ssh.NewSignerFromSigner(s)
		if err != nil {
			return err
		}
		k.open = x.(ssh.AlgorithmSigner)
		return nil
	}
	a, what := k.a, "passphrase\x00"+k.path
	if pass, ok := a.d.Memory.Get(what); ok {
		if try(pass) == nil {
			return nil
		}
		a.d.Memory.Drop(what, pass) // the file has changed
	}
	text := "Passphrase for " + k.path
	for range 3 {
		r, err := a.prompt(Question{Text: text, Fields: []Field{{Label: "Passphrase"}}, Remember: true})
		if err != nil {
			return err
		}
		if !r.OK || len(r.Values) != 1 {
			return errCancelled
		}
		if err = try(r.Values[0]); err == nil {
			if r.Remember {
				a.d.Memory.Put(what, r.Values[0], r.asked)
			}
			return nil
		}
		text = "That passphrase did not open the key. Passphrase for " + k.path
	}
	return errors.New("the passphrase was wrong")
}

// trying notes which keys were shown to the server, as it may hang up before
// it has seen them all.
type trying struct {
	ssh.AlgorithmSigner
	a *auth
}

func (s trying) PublicKey() ssh.PublicKey {
	k := s.AlgorithmSigner.PublicKey()
	s.a.last = string(k.Marshal())
	s.a.t.shown[s.a.last] = true
	return k
}

func (s trying) SignWithAlgorithm(r io.Reader, data []byte, algorithm string) (*ssh.Signature, error) {
	s.a.signed = true // the server wants this one
	s.a.w.restart()   // the user may have to approve it in the agent
	sig, err := s.AlgorithmSigner.SignWithAlgorithm(r, data, algorithm)
	if err != nil && s.a.over() == errTimeout {
		s.a.fail(errAgent)
	} else if err != nil && !s.a.declined {
		s.a.unsigned = true
		s.a.d.UI.Notice("The server accepts the SSH key, but it could not be used: " + err.Error())
	} else if err == nil {
		s.a.w.restart() // now it is up to the server again
	}
	return sig, err
}

type tryingSome struct {
	trying
	m ssh.MultiAlgorithmSigner
}

func (s tryingSome) Algorithms() []string { return s.m.Algorithms() }

func (a *auth) watch(s ssh.Signer) ssh.Signer {
	if m, ok := s.(ssh.MultiAlgorithmSigner); ok {
		return tryingSome{trying{m, a}, m}
	}
	if x, ok := s.(ssh.AlgorithmSigner); ok {
		return trying{x, a}
	}
	return s
}
