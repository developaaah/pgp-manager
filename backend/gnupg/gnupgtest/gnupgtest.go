// Package gnupgtest replaces the gpg binary in tests, so that they never touch
// the keyring of the developer.
package gnupgtest

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/gopenpgp/v3/crypto"
)

const script = `#!/bin/sh
cd "$(dirname "$0")/keyring" || exit 1
for fingerprint; do :; done
case "$*" in
*--list-secret-keys*) cat secret.list ;;
*--export-secret-keys*)
	read -r passphrase
	[ "$passphrase" = "$(cat passphrase)" ] || exit 2
	cat "$fingerprint.secret.asc" ;;
*--export) cat public.asc ;;
*--export*) cat "$fingerprint.public.asc" ;;
*) exit 2 ;;
esac
`

// Install puts a fake gpg on the PATH that serves the given keys. Like the real
// gpg it exports all public keys in a single armored block.
func Install(t *testing.T, passphrase string, keys ...*crypto.Key) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake gpg is a shell script")
	}
	binDir := t.TempDir()
	keyring := filepath.Join(binDir, "keyring")
	if err := os.Mkdir(keyring, 0700); err != nil {
		t.Fatal(err)
	}

	var publicPackets bytes.Buffer
	var secretList strings.Builder
	for _, key := range keys {
		fingerprint := strings.ToUpper(key.GetFingerprint())
		public := key
		if key.IsPrivate() {
			var err error
			if public, err = key.ToPublic(); err != nil {
				t.Fatal(err)
			}
			secretList.WriteString("sec:u:255:22:0000000000000000:0:::u:::scESC:::+:::23::0:\nfpr:::::::::" + fingerprint + ":\n")
			writeKey(t, filepath.Join(keyring, fingerprint+".secret.asc"), key)
		}
		packets, err := public.Serialize()
		if err != nil {
			t.Fatal(err)
		}
		publicPackets.Write(packets)
		writeKey(t, filepath.Join(keyring, fingerprint+".public.asc"), public)
	}

	var publicArmor bytes.Buffer
	armorWriter, err := armor.Encode(&publicArmor, "PGP PUBLIC KEY BLOCK", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := armorWriter.Write(publicPackets.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err := armorWriter.Close(); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(keyring, "public.asc"), publicArmor.Bytes(), 0600)
	writeFile(t, filepath.Join(keyring, "secret.list"), []byte(secretList.String()), 0600)
	writeFile(t, filepath.Join(keyring, "passphrase"), []byte(passphrase), 0600)
	writeFile(t, filepath.Join(binDir, "gpg"), []byte(script), 0700)
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+"/usr/bin"+string(os.PathListSeparator)+"/bin")
}

func writeKey(t *testing.T, path string, key *crypto.Key) {
	t.Helper()
	armored, err := key.Armor()
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, []byte(armored), 0600)
}

func writeFile(t *testing.T, path string, content []byte, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, content, mode); err != nil {
		t.Fatal(err)
	}
}
