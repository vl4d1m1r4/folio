package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"folio/internal/agentauth"
	"folio/internal/db"
	"folio/internal/models"
)

func runCLI(args ...string) (int, string, string) {
	var out, errOut bytes.Buffer
	code := run(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func dbWithAdmins(t *testing.T, names ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "blog.db")
	conn, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	for _, n := range names {
		if _, err := conn.Exec(`INSERT INTO admin_users (username, password_hash) VALUES (?, 'h')`, n); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func verify(t *testing.T, path, token string) *agentauth.Credential {
	t.Helper()
	conn, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	cred, err := agentauth.Verify(context.Background(), models.NewRepository(conn), token, time.Now(), "")
	if err != nil {
		t.Fatalf("token does not verify: %v", err)
	}
	return cred
}

var tokenLine = regexp.MustCompile(`^folio_pat_[A-Za-z0-9_-]{43}\n$`)

func TestCreateTokenCLI(t *testing.T) {
	path := dbWithAdmins(t, "admin")
	t.Setenv("DB_PATH", path)
	code, out, errOut := runCLI("-name", "ci", "-scopes", "all")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if !tokenLine.MatchString(out) {
		t.Fatalf("stdout is not just the token: %q", out)
	}
	cred := verify(t, path, strings.TrimSpace(out))
	if cred.Scopes.String() != "content design settings code catalog booking" {
		t.Fatalf("scopes = %q", cred.Scopes)
	}
	if strings.Contains(errOut, strings.TrimSpace(out)) {
		t.Fatal("token echoed on stderr")
	}

	// --double-dash flags, a scope list, an expiry and an explicit -db.
	t.Setenv("DB_PATH", "/nonexistent/blog.db")
	code, out, errOut = runCLI("--db", path, "--name", "deploy", "--scopes", "content,design", "--expires-days", "30")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	cred = verify(t, path, strings.TrimSpace(out))
	if cred.Scopes.String() != "content design" {
		t.Fatalf("scopes = %q", cred.Scopes)
	}
	conn, _ := db.Open(path)
	defer conn.Close()
	pats, _ := models.NewRepository(conn).ListPATs(context.Background())
	var found bool
	for _, p := range pats {
		if p.Name == "deploy" {
			found = true
			if p.ExpiresAt == nil || time.Until(*p.ExpiresAt) < 29*24*time.Hour {
				t.Fatalf("expiry = %v", p.ExpiresAt)
			}
		}
	}
	if !found {
		t.Fatal("deploy token not listed")
	}
}

func TestCreateTokenCLIMissingDB(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nope.db")
	t.Setenv("DB_PATH", missing)
	if code, out, errOut := runCLI("-name", "ci", "-scopes", "all"); code == 0 || out != "" || !strings.Contains(errOut, missing) {
		t.Fatalf("env path: exit %d, out %q, err %q", code, out, errOut)
	}
	if code, _, _ := runCLI("-db", missing, "-name", "ci", "-scopes", "all"); code == 0 {
		t.Fatal("explicit missing -db accepted")
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatal("created the database")
	}
	t.Setenv("DB_PATH", "")
	t.Chdir(t.TempDir())
	if code, _, errOut := runCLI("-name", "ci", "-scopes", "all"); code == 0 || !strings.Contains(errOut, "blog.db") {
		t.Fatalf("default path: exit %d, err %q", code, errOut)
	}
}

func TestCreateTokenCLIInputErrors(t *testing.T) {
	path := dbWithAdmins(t, "alice", "bob")
	t.Setenv("DB_PATH", path)
	for name, args := range map[string][]string{
		"no name":         {"-scopes", "all", "-user", "alice"},
		"no scopes":       {"-name", "ci", "-user", "alice"},
		"bad scope":       {"-name", "ci", "-scopes", "content,root", "-user", "alice"},
		"several admins":  {"-name", "ci", "-scopes", "all"},
		"unknown user":    {"-name", "ci", "-scopes", "all", "-user", "carol"},
		"negative expiry": {"-name", "ci", "-scopes", "all", "-user", "alice", "-expires-days", "-1"},
		"long name":       {"-name", strings.Repeat("n", 101), "-scopes", "all", "-user", "alice"},
	} {
		if code, out, _ := runCLI(args...); code == 0 || out != "" {
			t.Errorf("%s: exit %d, out %q", name, code, out)
		}
	}
	code, out, errOut := runCLI("-name", "ci", "-scopes", "booking", "-user", "bob")
	if code != 0 {
		t.Fatalf("with -user: exit %d: %s", code, errOut)
	}
	cred := verify(t, path, strings.TrimSpace(out))
	conn, _ := db.Open(path)
	defer conn.Close()
	bob, _ := models.NewRepository(conn).GetAdminByUsername(context.Background(), "bob")
	if cred.UserID != bob.ID {
		t.Fatalf("token for user %d, want bob %d", cred.UserID, bob.ID)
	}
}
