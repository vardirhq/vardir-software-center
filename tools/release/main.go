// Command release manages the Software Center's update signing key and
// checks release versions. Run it from the repository root.
//
//	keygen          create a key pair: writes the public key to
//	                internal/release/key.go and prints the private key
//	keycheck        fail unless $UPDATE_SIGNING_KEY matches a built-in public key
//	sign FILE       write FILE.sig using the private key in $UPDATE_SIGNING_KEY
//	check VERSION   fail unless VERSION is newer than every version on stdin
package main

import (
	"bufio"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
	"strings"

	"github.com/vardirhq/vardir-software-center/internal/release"
)

const keyFile = "internal/release/key.go"

func main() {
	if len(os.Args) < 2 {
		fail("usage: release keygen | keycheck | sign FILE | check VERSION")
	}
	switch os.Args[1] {
	case "keygen":
		keygen()
	case "keycheck":
		signingKey()
	case "sign":
		if len(os.Args) != 3 {
			fail("usage: release sign FILE")
		}
		sign(os.Args[2])
	case "check":
		if len(os.Args) != 3 {
			fail("usage: release check VERSION < published-versions")
		}
		check(os.Args[2])
	default:
		fail("unknown command " + os.Args[1])
	}
}

func fail(msg string) {
	fmt.Fprintln(os.Stderr, msg)
	os.Exit(1)
}

func keygen() {
	if len(release.PublicKeys) > 0 && os.Getenv("ROTATE") == "" {
		fail(keyFile + " already has a key. Set ROTATE=1 to add another one.")
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		fail(err.Error())
	}
	keys := append(append([]string{}, release.PublicKeys...), base64.StdEncoding.EncodeToString(pub))
	src := "package release\n\n" +
		"// PublicKeys verify Software Center updates. Generate the key pair with\n" +
		"// `go run ./tools/release keygen`, which rewrites this file. Keep an old key\n" +
		"// listed until every supported version trusts its replacement.\n" +
		"var PublicKeys = []string{\n"
	for _, k := range keys {
		src += "\t" + fmt.Sprintf("%q", k) + ",\n"
	}
	if err = os.WriteFile(keyFile, []byte(src+"}\n"), 0644); err != nil {
		fail(err.Error())
	}
	// Only the private key goes to stdout, so it can be piped into `gh secret set`.
	fmt.Println(base64.StdEncoding.EncodeToString(priv.Seed()))
	fmt.Fprintln(os.Stderr, "Wrote the public key to "+keyFile+". Commit it.")
	fmt.Fprintln(os.Stderr, "Store the private key as the UPDATE_SIGNING_KEY repository secret, and keep a private backup.")
}

// signingKey returns the private key from the environment once it is known to be trusted.
func signingKey() []byte {
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(os.Getenv("UPDATE_SIGNING_KEY")))
	if err != nil || len(seed) != ed25519.SeedSize {
		fail("UPDATE_SIGNING_KEY is missing or invalid. See README → Releases.")
	}
	pub := base64.StdEncoding.EncodeToString(ed25519.NewKeyFromSeed(seed).Public().(ed25519.PublicKey))
	trusted := false
	for _, k := range release.PublicKeys {
		trusted = trusted || k == pub
	}
	if !trusted {
		fail("UPDATE_SIGNING_KEY does not match a key in " + keyFile + ". Released copies could not verify this update.")
	}
	return seed
}

func sign(path string) {
	seed := signingKey()
	data, err := os.ReadFile(path)
	if err != nil {
		fail(err.Error())
	}
	sig := release.Sign(seed, data)
	if err = release.Verify(data, sig); err != nil {
		fail(err.Error())
	}
	if err = os.WriteFile(path+".sig", sig, 0644); err != nil {
		fail(err.Error())
	}
}

func check(version string) {
	if !release.Valid(version) {
		fail(version + " is not a version like 1.2.3 or 1.2.3-rc.1")
	}
	scan := bufio.NewScanner(os.Stdin)
	for scan.Scan() {
		other := strings.TrimSpace(scan.Text())
		if release.Valid(other) && strings.TrimPrefix(other, "v") != strings.TrimPrefix(version, "v") && !release.Newer(version, other) {
			fail(fmt.Sprintf("%s is not newer than the published release %s. The updater would never offer it.", version, other))
		}
	}
}
