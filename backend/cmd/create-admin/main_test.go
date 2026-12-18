package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"folio/internal/db"
	"folio/internal/models"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func runCLI(t *testing.T, getenv func(string) string, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := run(args, getenv, &out, &errOut)
	return code, out.String(), errOut.String()
}

// existingDB creates a migrated database with one admin that has 2FA on.
func existingDB(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "blog.db")
	conn, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	res, err := conn.Exec(`INSERT INTO admin_users (username, password_hash) VALUES ('admin', 'h')`)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	repo := models.NewRepository(conn)
	ctx := context.Background()
	if err := repo.SetAdminTOTPPending(ctx, id, "SECRET"); err != nil {
		t.Fatal(err)
	}
	if ok, err := repo.EnableAdminTOTP(ctx, id, "SECRET", 1, []string{"a"}, time.Unix(0, 0)); err != nil || !ok {
		t.Fatalf("enable: %v %v", ok, err)
	}
	return path
}

func totpEnabled(t *testing.T, path string) bool {
	t.Helper()
	conn, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	u, err := models.NewRepository(conn).GetAdminByUsername(context.Background(), "admin")
	if err != nil || u == nil {
		t.Fatalf("get admin: %v", err)
	}
	return u.TOTPEnabled
}

func TestDisable2FAUsesDBPathEnv(t *testing.T) {
	path := existingDB(t)
	code, out, errOut := runCLI(t, env(map[string]string{"DB_PATH": path}), "-user", "admin", "-disable-2fa")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if !strings.Contains(out, path) {
		t.Errorf("stdout should name the database: %q", out)
	}
	if totpEnabled(t, path) {
		t.Error("2fa still on in $DB_PATH")
	}
}

func TestMissingDatabaseRefused(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "nope.db")
	for name, tc := range map[string]struct {
		env  map[string]string
		args []string
	}{
		"disable via env":  {map[string]string{"DB_PATH": missing}, []string{"-disable-2fa"}},
		"disable via flag": {nil, []string{"-db", missing, "-disable-2fa"}},
		"password via env": {map[string]string{"DB_PATH": missing}, []string{"-pass", "x"}},
	} {
		code, _, errOut := runCLI(t, env(tc.env), tc.args...)
		if code != 1 || !strings.Contains(errOut, missing) {
			t.Errorf("%s: exit %d, stderr %q", name, code, errOut)
		}
		if _, err := os.Stat(missing); !os.IsNotExist(err) {
			t.Fatalf("%s: created %s", name, missing)
		}
	}
}

func TestDefaultPathMissingRefused(t *testing.T) {
	t.Chdir(t.TempDir())
	code, _, errOut := runCLI(t, env(nil), "-pass", "x")
	if code != 1 || !strings.Contains(errOut, "blog.db") {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	if _, err := os.Stat("blog.db"); !os.IsNotExist(err) {
		t.Fatal("created ./blog.db")
	}
}

func TestExplicitDBCreatesNewDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new.db")
	code, out, errOut := runCLI(t, env(map[string]string{"DB_PATH": "/elsewhere.db"}), "-db", path, "-user", "admin", "-pass", "some-pass")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if !strings.Contains(out, path) {
		t.Errorf("stdout should name the database: %q", out)
	}
	if totpEnabled(t, path) {
		t.Error("new admin has 2fa on")
	}
}

func TestPassWithDisable2FARefused(t *testing.T) {
	path := existingDB(t)
	code, _, errOut := runCLI(t, env(nil), "-db", path, "-pass", "x", "-disable-2fa")
	if code != 1 || !strings.Contains(errOut, "-pass") {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	if !totpEnabled(t, path) {
		t.Error("2fa turned off despite the refusal")
	}
}
