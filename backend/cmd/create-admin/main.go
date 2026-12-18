// create-admin creates or resets an admin user, or turns 2FA off for one.
//
// The database defaults to $DB_PATH (as the server reads it), else ./blog.db.
// It must already exist (the server creates it on first start), so a wrong
// path can't silently change a throwaway database. Passing -db explicitly
// may create a new database, but never with -disable-2fa.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"time"

	"folio/internal/db"
	"folio/internal/models"

	"golang.org/x/crypto/bcrypt"
)

func main() {
	os.Exit(run(os.Args[1:], os.Getenv, os.Stdout, os.Stderr))
}

func run(args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	defaultDB := "./blog.db"
	if p := getenv("DB_PATH"); p != "" {
		defaultDB = p
	}

	fset := flag.NewFlagSet("create-admin", flag.ContinueOnError)
	fset.SetOutput(stderr)
	dbPath := fset.String("db", defaultDB, "Path to the SQLite database (default: $DB_PATH, else ./blog.db)")
	username := fset.String("user", "admin", "Admin username")
	password := fset.String("pass", "", "Admin password (leave empty to auto-generate)")
	disable2FA := fset.Bool("disable-2fa", false, "Turn off two-factor auth for -user (rescue); the password is untouched")
	if err := fset.Parse(args); err != nil {
		return 2
	}
	explicitDB := false
	fset.Visit(func(f *flag.Flag) {
		if f.Name == "db" {
			explicitDB = true
		}
	})

	fail := func(format string, a ...any) int {
		fmt.Fprintf(stderr, format+"\n", a...)
		return 1
	}

	if *disable2FA && *password != "" {
		return fail("-pass can't be combined with -disable-2fa: -disable-2fa leaves the password untouched; run them separately")
	}

	_, err := os.Stat(*dbPath)
	missing := errors.Is(err, fs.ErrNotExist)
	if err != nil && !missing {
		return fail("database %s: %v", *dbPath, err)
	}
	if missing && (*disable2FA || !explicitDB) {
		return fail("database %s does not exist. Check -db or $DB_PATH (start the server once to create the database).", *dbPath)
	}
	if missing {
		fmt.Fprintf(stdout, "Database: %s (new)\n", *dbPath)
	} else {
		fmt.Fprintf(stdout, "Database: %s\n", *dbPath)
	}

	conn, err := db.Open(*dbPath)
	if err != nil {
		return fail("open %s: %v", *dbPath, err)
	}
	defer conn.Close()
	ctx := context.Background()

	if *disable2FA {
		repo := models.NewRepository(conn)
		u, err := repo.GetAdminByUsername(ctx, *username)
		if err != nil {
			return fail("look up %q: %v", *username, err)
		}
		if u == nil {
			return fail("no such user %q in %s", *username, *dbPath)
		}
		if err := repo.DisableAdminTOTP(ctx, u.ID, time.Now()); err != nil {
			return fail("disable 2fa: %v", err)
		}
		fmt.Fprintf(stdout, "2FA disabled for %q\n", *username)
		return 0
	}

	pwd := *password
	if pwd == "" {
		b := make([]byte, 16)
		if _, err := rand.Read(b); err != nil {
			return fail("generate password: %v", err)
		}
		pwd = hex.EncodeToString(b)
		fmt.Fprintf(stderr, "Generated password: %s\n", pwd)
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(pwd), bcrypt.DefaultCost)
	if err != nil {
		return fail("hash password: %v", err)
	}

	// Sessions issued before now stop working (same layout JWTMiddleware reads).
	cutoff := time.Now().UTC().Truncate(time.Second).Format("2006-01-02 15:04:05")
	_, err = conn.ExecContext(ctx,
		`INSERT INTO admin_users (username, password_hash, sessions_valid_after) VALUES (?, ?, ?)
		 ON CONFLICT(username) DO UPDATE SET password_hash=excluded.password_hash,
		   sessions_valid_after=excluded.sessions_valid_after`,
		*username, string(hash), cutoff,
	)
	if err != nil {
		return fail("save admin: %v", err)
	}

	fmt.Fprintf(stdout, "Admin user %q created/updated.\n", *username)
	return 0
}
