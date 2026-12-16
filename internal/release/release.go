// Package release holds what the Software Center and its release tooling
// must agree on: version ordering and the signature on SHA256SUMS.
package release

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"regexp"
	"strconv"
	"strings"
)

var semver = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z.-]+))?$`)

// Valid reports whether v is a version like 1.2.3 or v1.2.3-rc.1.
func Valid(v string) bool { return semver.MatchString(v) }

// Newer reports whether version a is newer than b. Invalid versions are never newer.
func Newer(a, b string) bool {
	x, y := semver.FindStringSubmatch(a), semver.FindStringSubmatch(b)
	if x == nil || y == nil {
		return false
	}
	for i := 1; i <= 3; i++ {
		p, _ := strconv.Atoi(x[i])
		q, _ := strconv.Atoi(y[i])
		if p != q {
			return p > q
		}
	}
	// 1.2.0 is newer than 1.2.0-rc.1; prerelease ordering is otherwise lexical.
	if x[4] == "" || y[4] == "" {
		return x[4] == "" && y[4] != ""
	}
	return x[4] > y[4]
}

// The signed message is bound to its purpose so the key signs nothing else.
const context = "vardir-software-center SHA256SUMS v1\n"

// Sign returns the base64 signature file contents for sums.
func Sign(seed []byte, sums []byte) []byte {
	sig := ed25519.Sign(ed25519.NewKeyFromSeed(seed), append([]byte(context), sums...))
	return []byte(base64.StdEncoding.EncodeToString(sig) + "\n")
}

// Verify checks a signature file against the public keys built into this program.
func Verify(sums, sigFile []byte) error {
	if len(PublicKeys) == 0 {
		return errors.New("this build has no update signing key")
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sigFile)))
	if err != nil || len(sig) != ed25519.SignatureSize {
		return errors.New("SHA256SUMS.sig is malformed")
	}
	msg := append([]byte(context), sums...)
	for _, k := range PublicKeys {
		if pub, err := ParseKey(k); err == nil && ed25519.Verify(pub, msg, sig) {
			return nil
		}
	}
	return errors.New("SHA256SUMS is not signed by a trusted Vardir key")
}

// ParseKey decodes a base64 public key.
func ParseKey(k string) (ed25519.PublicKey, error) {
	b, err := base64.StdEncoding.DecodeString(k)
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil, errors.New("invalid public key")
	}
	return b, nil
}
