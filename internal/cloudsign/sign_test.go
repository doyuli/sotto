package cloudsign

import (
	"encoding/hex"
	"strings"
	"testing"
	"time"
)

// TestTC3Authorization pins the signer to Tencent Cloud's documented
// signature-v3 example (cvm DescribeInstances, 2019-02-25). The doc
// masks the example SecretKey, so the key-derivation chain is checked
// against the doc's signing-key hex: HMAC over the documented string to
// sign with the documented key reproduces the documented signature.
func TestTC3Authorization(t *testing.T) {
	// The example's exact request payload, spaces included.
	payload := `{"Limit": 1, "Filters": [{"Values": ["\u672a\u547d\u540d"], "Name": "instance-name"}]}`
	if got := sha256hex([]byte(payload)); got != "35e9c5b0e3ae67532d3c9f17ead6c90222632e5b1ff7f6e89887f1398934f064" {
		t.Fatalf("hashed payload = %s", got)
	}
	canonical := tc3CanonicalRequest("cvm.tencentcloudapi.com", "DescribeInstances", []byte(payload))
	if got := sha256hex([]byte(canonical)); got != "7019a55be8395899b900fb5564e4200d984910f34794a27cb3fb7d10ff6a1e84" {
		t.Errorf("hashed canonical request = %s", got)
	}
	sts := tc3StringToSign("1551113065", "2019-02-25/cvm/tc3_request",
		"7019a55be8395899b900fb5564e4200d984910f34794a27cb3fb7d10ff6a1e84")
	wantSTS := "TC3-HMAC-SHA256\n1551113065\n2019-02-25/cvm/tc3_request\n" +
		"7019a55be8395899b900fb5564e4200d984910f34794a27cb3fb7d10ff6a1e84"
	if sts != wantSTS {
		t.Errorf("string to sign = %q, want %q", sts, wantSTS)
	}
	kSigning, err := hex.DecodeString("b596b923aad85185e2d1f6659d2a062e0a86731226e021e61bfe06f7ed05f5af")
	if err != nil {
		t.Fatal(err)
	}
	if got := hex.EncodeToString(hmacSHA256(kSigning, []byte(sts))); got != "10b1a37a7301a02ca19a647ad722d5e43b4b3cff309d421d85b46093f6ab6c4f" {
		t.Errorf("signature = %s, want the documented one", got)
	}
	// The header assembles as the doc specifies.
	now := time.Unix(1551113065, 0)
	auth := TC3Authorization("AKIDz8krbsJ5yKBZQpn74WFkmLPx5EXAMPLE", "k", "cvm",
		"cvm.tencentcloudapi.com", "DescribeInstances", []byte(payload), now)
	wantPrefix := "TC3-HMAC-SHA256 " +
		"Credential=AKIDz8krbsJ5yKBZQpn74WFkmLPx5EXAMPLE/2019-02-25/cvm/tc3_request" +
		", SignedHeaders=content-type;host;x-tc-action, Signature="
	if !strings.HasPrefix(auth, wantPrefix) {
		t.Errorf("authorization = %s, want prefix %s", auth, wantPrefix)
	}
}
