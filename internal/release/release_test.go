package release

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"testing"
)

func TestNewer(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{"1.2.4", "1.2.3", true}, {"v1.10.0", "1.9.9", true}, {"2.0.0", "10.0.0", false},
		{"1.2.3", "1.2.3", false}, {"1.2.3", "1.2.3-rc.1", true}, {"1.2.3-rc.1", "1.2.3", false},
		{"1.2.3-rc.2", "1.2.3-rc.1", true}, {"1.0.0", "dev", false}, {"latest", "1.0.0", false},
	} {
		if Newer(tc.a, tc.b) != tc.want {
			t.Error(tc)
		}
	}
}

func TestSignature(t *testing.T) {
	defer func(k []string) { PublicKeys = k }(PublicKeys)
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	sums := []byte("abc  file.zip\n")
	sig := Sign(priv.Seed(), sums)
	PublicKeys = nil
	if Verify(sums, sig) == nil {
		t.Fatal("verified without a key")
	}
	PublicKeys = []string{"bad", base64.StdEncoding.EncodeToString(pub)}
	if err := Verify(sums, sig); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string][2][]byte{
		"changed sums": {[]byte("abd  file.zip\n"), sig},
		"other key":    {sums, Sign(other.Seed(), sums)},
		"malformed":    {sums, []byte("not base64!")},
		"no context":   {sums, []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(priv, sums)))},
	} {
		if Verify(tc[0], tc[1]) == nil {
			t.Error(name)
		}
	}
}
