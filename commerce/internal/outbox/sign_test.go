package outbox_test

import (
	"testing"

	"folio-commerce/internal/outbox"
)

// The Global Constraints vector, pinned on both sides of the webhook.
func TestSign_Vector(t *testing.T) {
	got := outbox.Sign("test-secret-0123456789abcdef0123456789", 1765000000, []byte(`{"id":"evt_1"}`))
	if got != "1d2f525f43dd250e9551166c1ef6c77ead946d60faef8d0a46b35e5ec460fb6b" {
		t.Fatalf("signature %s", got)
	}
}
