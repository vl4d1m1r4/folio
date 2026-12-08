package main

import (
	"log"
	"net"
	"os"
	"strings"

	"folio-commerce/internal/api"
	"folio-commerce/internal/db"
	"folio-commerce/internal/store"
)

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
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

	d, err := db.Open(dbPath)
	if err != nil {
		log.Fatalf("open db: %v", err)
	}
	defer d.Close()

	e := api.New(store.New(d), api.Config{Secret: secret, SecureCookies: secure})
	addr := net.JoinHostPort("127.0.0.1", port)
	log.Printf("commerce listening on %s", addr)
	e.Logger.Fatal(e.Start(addr))
}
