package totp

import (
	"regexp"
	"strings"
	"testing"
	"time"

	ptotp "github.com/pquerna/otp/totp"
)

const rfcSecret = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"

func TestVerifyRFC6238(t *testing.T) {
	step, ok := Verify(rfcSecret, "287082", time.Unix(59, 0))
	if !ok || step != 1 {
		t.Fatalf("got %d %v", step, ok)
	}
	// skew: step 1 code at step 2 (t=89) accepted; at t=150 (step 5) rejected
	if step, ok := Verify(rfcSecret, "287082", time.Unix(89, 0)); !ok || step != 1 {
		t.Fatalf("skew: got %d %v", step, ok)
	}
	if _, ok := Verify(rfcSecret, "287082", time.Unix(150, 0)); ok {
		t.Fatal("expected reject outside skew")
	}
	for _, c := range []string{"28708", "abcdef", ""} {
		if _, ok := Verify(rfcSecret, c, time.Unix(59, 0)); ok {
			t.Fatalf("%q should fail", c)
		}
	}
	if _, ok := Verify(rfcSecret, " 287082 ", time.Unix(59, 0)); !ok {
		t.Fatal("spaces should be trimmed")
	}
}

func TestLooksLikeTOTP(t *testing.T) {
	if !LooksLikeTOTP(" 123456 ") || LooksLikeTOTP("12345") || LooksLikeTOTP("ABCDE-FGHJK") {
		t.Fatal("unexpected")
	}
}

func TestRecoveryCodes(t *testing.T) {
	d, h, err := NewRecoveryCodes()
	if err != nil {
		t.Fatal(err)
	}
	if len(d) != 10 || len(h) != 10 {
		t.Fatalf("len %d %d", len(d), len(h))
	}
	re := regexp.MustCompile(`^[A-HJ-NP-Z2-9]{5}-[A-HJ-NP-Z2-9]{5}$`)
	seen := map[string]bool{}
	for _, c := range d {
		if !re.MatchString(c) || seen[c] {
			t.Fatalf("bad or duplicate %q", c)
		}
		seen[c] = true
	}
	if HashRecoveryCode(strings.ToLower(strings.ReplaceAll(d[0], "-", " "))) != h[0] {
		t.Fatal("hash mismatch")
	}
}

func TestNewSecret(t *testing.T) {
	secret, url, png, err := NewSecret("Folio", "admin")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(url, "otpauth://totp/") || !strings.Contains(url, "issuer=") {
		t.Fatal(url)
	}
	if !strings.HasPrefix(string(png), "\x89PNG") {
		t.Fatal("not png")
	}
	code, _ := ptotp.GenerateCode(secret, time.Now())
	if _, ok := Verify(secret, code, time.Now()); !ok {
		t.Fatal("generated secret does not verify")
	}
}

func TestInnerWhitespace(t *testing.T) {
	for _, code := range []string{"287 082", " 287\t082 ", "28 70 82", "287 082"} {
		if !LooksLikeTOTP(code) {
			t.Errorf("LooksLikeTOTP(%q) = false", code)
		}
		if step, ok := Verify(rfcSecret, code, time.Unix(59, 0)); !ok || step != 1 {
			t.Errorf("Verify(%q) = %d %v", code, step, ok)
		}
	}
	if LooksLikeTOTP("287 08") {
		t.Error("5 digits with a space must not look like a TOTP")
	}
}
