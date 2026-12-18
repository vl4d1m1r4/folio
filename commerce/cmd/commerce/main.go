package main

import (
	"context"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"time"
	_ "time/tzdata" // IANA zones for calendars in images without /usr/share/zoneinfo

	"folio-commerce/internal/api"
	"folio-commerce/internal/db"
	"folio-commerce/internal/outbox"
	"folio-commerce/internal/payments"
	"folio-commerce/internal/store"
)

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// parseCIDRs reads a comma separated list of networks; a bare address is a
// single-host network.
func parseCIDRs(list string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, part := range strings.Split(list, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		p, err := netip.ParsePrefix(part)
		if err != nil {
			a, aerr := netip.ParseAddr(part)
			if aerr != nil {
				return nil, err
			}
			p = netip.PrefixFrom(a, a.BitLen())
		}
		out = append(out, p)
	}
	return out, nil
}

func main() {
	secret := os.Getenv("COMMERCE_SECRET")
	if len(secret) < 32 {
		log.Println("COMMERCE_SECRET must be at least 32 characters")
		os.Exit(1)
	}
	port := env("COMMERCE_PORT", "8090")
	dbPath := env("COMMERCE_DB_PATH", "./commerce.db")
	secure := strings.ToLower(env("COMMERCE_SECURE_COOKIES", "true")) != "false"
	folioURL := env("FOLIO_URL", "http://127.0.0.1:8080")
	publicURL := env("COMMERCE_PUBLIC_URL", folioURL)

	d, err := db.Open(dbPath)
	if err != nil {
		log.Fatalf("open db: %v", err)
	}
	defer d.Close()

	st := store.New(d)
	st.Cipher = payments.NewCipher(secret)
	st.MockAllowed = strings.ToLower(os.Getenv("COMMERCE_PAYMENT_MOCK")) == "true"
	st.PublicURL = publicURL
	if !store.PublicURLReachable(publicURL) {
		log.Printf("warning: COMMERCE_PUBLIC_URL (%q) is not a public https address; live card payments stay off and test-mode bank returns will not reach this shop", publicURL)
	}
	pushCIDRs, err := parseCIDRs(os.Getenv("COMMERCE_CPAY_PUSH_CIDRS"))
	if err != nil {
		log.Fatalf("COMMERCE_CPAY_PUSH_CIDRS: %v", err)
	}
	w := &outbox.Worker{Store: st, URL: folioURL, Secret: secret, HTTP: &http.Client{Timeout: 10 * time.Second}}
	go w.Run(context.Background())
	// Carts outlive their cookie by nothing: sweep them at start and hourly.
	go (&store.CartSweeper{Store: st}).Run(context.Background())
	// Run-out holds and unpaid bookings past pay_by: at start and every minute.
	go (&store.BookingSweeper{Store: st}).Run(context.Background())
	log.Printf("delivering order events to %s%s", folioURL, outbox.EventsPath)

	e := api.New(st, api.Config{Secret: secret, SecureCookies: secure, CPayPushCIDRs: pushCIDRs, PublicURL: publicURL})
	addr := net.JoinHostPort("127.0.0.1", port)
	log.Printf("commerce listening on %s", addr)
	e.Logger.Fatal(e.Start(addr))
}
