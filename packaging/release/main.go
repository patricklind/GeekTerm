// Command release makes the key that signs new versions of GeekTerm, and signs
// the description of a release. See docs/RELEASING.md.
//
//	go run ./packaging/release key <file for the private key>
//	UPDATE_KEY=… go run ./packaging/release sign <version> <folder> <notes>
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/geekterm/geekterm/internal/update"
)

const keyFile = "internal/update/key.go"

func main() {
	err := errors.New("usage: release key <file> | release sign <version> <folder> <notes>")
	switch a := os.Args[1:]; {
	case len(a) == 2 && a[0] == "key":
		err = key(a[1])
	case len(a) == 4 && a[0] == "sign":
		err = sign(a[1], a[2], a[3])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// key writes the private half in a new file and the public half in the source.
func key(file string) error {
	src, err := os.ReadFile(keyFile)
	if err != nil {
		return err
	}
	empty := regexp.MustCompile(`(?m)^var Key = ""$`)
	if !empty.Match(src) {
		return errors.New("there is a key already. Programs that are installed trust only that one")
	}
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(base64.StdEncoding.EncodeToString(private.Seed()))
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	src = empty.ReplaceAll(src, []byte(`var Key = "`+base64.StdEncoding.EncodeToString(public)+`"`))
	if err := os.WriteFile(keyFile, src, 0o644); err != nil {
		return err
	}
	fmt.Println("The private key is in", file, "and the public key in", keyFile)
	return nil
}

func sign(version, dir, notes string) error {
	if update.Key == "" {
		fmt.Println("::warning::No key for updates has been made, so installed programs will not find this version. See docs/RELEASING.md.")
		return nil
	}
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(os.Getenv("UPDATE_KEY")))
	if err != nil || len(seed) != ed25519.SeedSize {
		return errors.New("UPDATE_KEY is missing or not a key")
	}
	private := ed25519.NewKeyFromSeed(seed)
	public := private.Public().(ed25519.PublicKey)
	if base64.StdEncoding.EncodeToString(public) != update.Key {
		return errors.New("UPDATE_KEY does not belong to the public key in " + keyFile)
	}
	text, err := os.ReadFile(notes)
	if err != nil {
		return err
	}
	feed := update.Feed{Version: version, Published: time.Now().UTC().Truncate(time.Second), Notes: strings.TrimSpace(string(text))}
	for _, x := range []update.File{
		{OS: "darwin", Name: "GeekTerm-" + version + "-macos.zip"},
		{OS: "windows", Arch: "amd64", Name: "GeekTerm-" + version + "-windows-amd64.exe"},
		{OS: "windows", Arch: "arm64", Name: "GeekTerm-" + version + "-windows-arm64.exe"},
		// For copies that are installed for everybody. Older versions of
		// GeekTerm do not know these and pass over them.
		{OS: "windows-" + update.Setup, Name: "GeekTerm-" + version + "-setup.exe"},
		{OS: "windows-" + update.MSI, Arch: "amd64", Name: "GeekTerm-" + version + "-x64.msi"},
		{OS: "windows-" + update.MSI, Arch: "arm64", Name: "GeekTerm-" + version + "-arm64.msi"},
	} {
		if err := measure(filepath.Join(dir, x.Name), &x); err != nil {
			return err
		}
		feed.Files = append(feed.Files, x)
	}
	b, err := update.Seal(feed, private)
	if err != nil {
		return err
	}
	if _, err := update.Open(b, public); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, update.Name), b, 0o644)
}

func measure(path string, x *update.File) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha512.New()
	if x.Size, err = io.Copy(h, f); err != nil {
		return err
	}
	x.SHA512 = hex.EncodeToString(h.Sum(nil))
	return nil
}
