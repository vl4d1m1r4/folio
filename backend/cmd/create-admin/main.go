package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"flag"
	"fmt"
	"log"
	"os"
	"time"

	"folio/internal/db"
	"folio/internal/models"

	"golang.org/x/crypto/bcrypt"
)

func main() {
	dbPath := flag.String("db", "./blog.db", "Path to SQLite database")
	username := flag.String("user", "admin", "Admin username")
	password := flag.String("pass", "", "Admin password (leave empty to auto-generate)")
	disable2FA := flag.Bool("disable-2fa", false, "Turn off two-factor auth for -user (rescue); the password is untouched")
	flag.Parse()

	conn, err := db.Open(*dbPath)
	if err != nil {
		log.Fatal(err)
	}
	defer conn.Close()

	if *disable2FA {
		repo := models.NewRepository(conn)
		u, err := repo.GetAdminByUsername(context.Background(), *username)
		if err != nil {
			log.Fatal(err)
		}
		if u == nil {
			fmt.Fprintln(os.Stderr, "no such user")
			conn.Close()
			os.Exit(1)
		}
		if err := repo.DisableAdminTOTP(context.Background(), u.ID, time.Now()); err != nil {
			log.Fatal(err)
		}
		fmt.Printf("2FA disabled for %q\n", *username)
		return
	}

	pwd := *password
	if pwd == "" {
		b := make([]byte, 16)
		rand.Read(b)
		pwd = hex.EncodeToString(b)
		fmt.Fprintf(os.Stderr, "Generated password: %s\n", pwd)
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(pwd), bcrypt.DefaultCost)
	if err != nil {
		log.Fatal(err)
	}

	// Sessions issued before now stop working (same layout JWTMiddleware reads).
	cutoff := time.Now().UTC().Truncate(time.Second).Format("2006-01-02 15:04:05")
	_, err = conn.Exec(
		`INSERT INTO admin_users (username, password_hash, sessions_valid_after) VALUES (?, ?, ?)
		 ON CONFLICT(username) DO UPDATE SET password_hash=excluded.password_hash,
		   sessions_valid_after=excluded.sessions_valid_after`,
		*username, string(hash), cutoff,
	)
	if err != nil {
		log.Fatal(err)
	}

	fmt.Printf("Admin user %q created/updated.\n", *username)
}
