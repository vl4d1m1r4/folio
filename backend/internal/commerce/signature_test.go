package commerce

import (
	"testing"
	"time"
)

// The shared vector from the plan's Global Constraints; commerce's Sign is
// pinned by the same one.
const (
	vecSecret = "test-secret-0123456789abcdef0123456789"
	vecTS     = "1765000000"
	vecBody   = `{"id":"evt_1"}`
	vecSig    = "1d2f525f43dd250e9551166c1ef6c77ead946d60faef8d0a46b35e5ec460fb6b"
)

func TestVerify_Vector(t *testing.T) {
	now := time.Unix(1765000000, 0)
	if err := Verify(vecSecret, vecTS, vecSig, []byte(vecBody), now); err != nil {
		t.Fatalf("vector rejected: %v", err)
	}
	if got := Sign(vecSecret, 1765000000, []byte(vecBody)); got != vecSig {
		t.Fatalf("Sign = %s, want %s", got, vecSig)
	}
}

func TestVerify_Rejects(t *testing.T) {
	now := time.Unix(1765000000, 0)
	cases := []struct {
		name, ts, sig, body string
		now                 time.Time
	}{
		{"wrong body", vecTS, vecSig, `{"id":"evt_2"}`, now},
		{"wrong signature", vecTS, "00" + vecSig[2:], vecBody, now},
		{"uppercase signature", vecTS, "1D2F" + vecSig[4:], vecBody, now},
		{"empty signature", vecTS, "", vecBody, now},
		{"empty timestamp", "", vecSig, vecBody, now},
		{"bad timestamp", "abc", vecSig, vecBody, now},
		{"301 s late", vecTS, vecSig, vecBody, now.Add(301 * time.Second)},
		{"301 s early", vecTS, vecSig, vecBody, now.Add(-301 * time.Second)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := Verify(vecSecret, c.ts, c.sig, []byte(c.body), c.now); err == nil {
				t.Fatal("accepted")
			}
		})
	}
	// The edge of the window is still accepted.
	if err := Verify(vecSecret, vecTS, vecSig, []byte(vecBody), now.Add(300*time.Second)); err != nil {
		t.Fatalf("300 s skew rejected: %v", err)
	}
}
