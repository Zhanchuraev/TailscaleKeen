package pathreport

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"testing"
)

func TestSignatureAndScope(t *testing.T) {
	pub, priv, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	v := Sample{"a", "100.64.1.1", "b", "100.64.1.2", 10000, "derp", 20}
	signed, e := Sign(priv, v)
	k := hex.EncodeToString(pub)
	if e != nil || !signed.Verify(k, 10002) || signed.Verify(k, 10901) {
		t.Fatal(e)
	}
	signed.Sample.Path = "relay"
	if signed.Verify(k, 10001) {
		t.Fatal("tamper")
	}
	for _, ip := range []string{"8.8.8.8", "127.0.0.1", "192.168.1.1", "100.100.100.100", v.SourceIP} {
		v.TargetIP = ip
		if _, e = Sign(priv, v); e == nil {
			t.Fatal(ip)
		}
	}
}
