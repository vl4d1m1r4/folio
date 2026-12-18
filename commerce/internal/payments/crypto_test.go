package payments

import (
	"bytes"
	"errors"
	"testing"
)

func TestCipherRoundTrip(t *testing.T) {
	c := NewCipher("a-commerce-secret-of-at-least-32-chars")
	sealed, err := c.Seal("cpay:test", []byte("s3cret"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte("s3cret")) {
		t.Fatal("plaintext visible in sealed blob")
	}
	again, _ := c.Seal("cpay:test", []byte("s3cret"))
	if bytes.Equal(sealed, again) {
		t.Fatal("nonce reused")
	}
	got, err := c.Open("cpay:test", sealed)
	if err != nil || string(got) != "s3cret" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestCipherWrongSecret(t *testing.T) {
	sealed, _ := NewCipher("a-commerce-secret-of-at-least-32-chars").Seal("cpay:test", []byte("x"))
	_, err := NewCipher("another-commerce-secret-32-chars-long").Open("cpay:test", sealed)
	if !errors.Is(err, ErrUnreadable) {
		t.Fatalf("want ErrUnreadable, got %v", err)
	}
}

func TestCipherWrongAAD(t *testing.T) {
	c := NewCipher("a-commerce-secret-of-at-least-32-chars")
	sealed, _ := c.Seal("cpay:test", []byte("x"))
	if _, err := c.Open("cpay:prod", sealed); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("want ErrUnreadable, got %v", err)
	}
}

func TestCipherCorruptOrShort(t *testing.T) {
	c := NewCipher("a-commerce-secret-of-at-least-32-chars")
	for _, b := range [][]byte{nil, {1, 2, 3}, make([]byte, 12), make([]byte, 40)} {
		if _, err := c.Open("cpay:test", b); !errors.Is(err, ErrUnreadable) {
			t.Fatalf("len %d: want ErrUnreadable, got %v", len(b), err)
		}
	}
}
