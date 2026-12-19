// create-token prints a new personal API token for an agent (spec §3), for
// scripted or headless setups:
//
//	create-token -name ci -scopes all
//	create-token -name deploy -scopes content,design -user alice -expires-days 90
//
// The database is -db, else $DB_PATH, else ./blog.db, like create-admin. It
// must already exist: a wrong path never creates a database. -user may be
// left out when there is only one admin. Only the token goes to stdout, so
// `TOKEN=$(create-token …)` works; everything else goes to stderr.
package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"folio/internal/actor"
	"folio/internal/agentauth"
	"folio/internal/db"
	"folio/internal/models"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

const maxNameLen = 100

func run(args []string, stdout, stderr io.Writer) int {
	defaultDB := "./blog.db"
	if p := os.Getenv("DB_PATH"); p != "" {
		defaultDB = p
	}

	fset := flag.NewFlagSet("create-token", flag.ContinueOnError)
	fset.SetOutput(stderr)
	dbPath := fset.String("db", defaultDB, "Path to the SQLite database (default: $DB_PATH, else ./blog.db)")
	name := fset.String("name", "", "Token name, shown in Settings → Agents (required)")
	scopeArg := fset.String("scopes", "", `"all" or a comma-separated list of: content, design, settings, code, catalog, booking (required)`)
	username := fset.String("user", "", "Admin the token acts as (default: the only admin)")
	expiresDays := fset.Int("expires-days", 0, "Days until the token expires (0 = never)")
	if err := fset.Parse(args); err != nil {
		return 2
	}

	fail := func(format string, a ...any) int {
		fmt.Fprintf(stderr, format+"\n", a...)
		return 1
	}

	tokenName := strings.TrimSpace(*name)
	if n := utf8.RuneCountInString(tokenName); n < 1 || n > maxNameLen {
		return fail("-name is required (1–%d characters)", maxNameLen)
	}
	scopes, err := actor.ParseScopes(*scopeArg)
	if err != nil {
		return fail("-scopes: %v", err)
	}
	if scopes == 0 {
		return fail("-scopes is required: all, or a comma-separated list of content, design, settings, code, catalog, booking")
	}
	if *expiresDays < 0 {
		return fail("-expires-days must be 0 (never) or more")
	}

	if _, err := os.Stat(*dbPath); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fail("database %s does not exist. Check -db or $DB_PATH (start the server once to create the database).", *dbPath)
		}
		return fail("database %s: %v", *dbPath, err)
	}
	fmt.Fprintf(stderr, "Database: %s\n", *dbPath)

	conn, err := db.Open(*dbPath)
	if err != nil {
		return fail("open %s: %v", *dbPath, err)
	}
	defer conn.Close()
	ctx := context.Background()
	repo := models.NewRepository(conn)

	userID, err := resolveUser(ctx, conn, repo, *username)
	if err != nil {
		return fail("%v", err)
	}

	var expiresAt *time.Time
	if *expiresDays > 0 {
		t := time.Now().UTC().Add(time.Duration(*expiresDays) * 24 * time.Hour).Truncate(time.Second)
		expiresAt = &t
	}
	plain, id, err := agentauth.IssuePAT(ctx, repo, userID, tokenName, scopes, expiresAt)
	if err != nil {
		return fail("create token: %v", err)
	}
	fmt.Fprintf(stderr, "Created token %q (id %d, scopes: %s). It is shown only once.\n", tokenName, id, scopes)
	fmt.Fprintln(stdout, plain)
	return 0
}

// resolveUser returns the id of the named admin, or of the only admin when
// username is empty.
func resolveUser(ctx context.Context, conn *sql.DB, repo *models.Repository, username string) (int64, error) {
	if username != "" {
		u, err := repo.GetAdminByUsername(ctx, username)
		if err != nil {
			return 0, fmt.Errorf("look up %q: %v", username, err)
		}
		if u == nil {
			return 0, fmt.Errorf("no such admin user %q", username)
		}
		return u.ID, nil
	}
	rows, err := conn.QueryContext(ctx, `SELECT id FROM admin_users ORDER BY id LIMIT 2`)
	if err != nil {
		return 0, fmt.Errorf("list admins: %v", err)
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return 0, fmt.Errorf("list admins: %v", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("list admins: %v", err)
	}
	switch len(ids) {
	case 0:
		return 0, errors.New("there is no admin user; create one with create-admin first")
	case 1:
		return ids[0], nil
	default:
		return 0, errors.New("there are several admin users; choose one with -user")
	}
}
