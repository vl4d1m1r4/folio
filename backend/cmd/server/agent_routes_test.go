package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"

	"folio/internal/actor"
	"folio/internal/agentauth"
	"folio/internal/blocks"
	"folio/internal/builds"
	"folio/internal/db"
	"folio/internal/mcpserver"
	"folio/internal/models"
	"folio/internal/services"
)

// TestAgentUploadNotInAccessLog mounts the agent routes and the access log
// as main does, gets a link through /mcp and uploads with it: the access
// log records /mcp but neither the upload path nor the ticket.
func TestAgentUploadNotInAccessLog(t *testing.T) {
	t.Setenv("SITE_URL", "")
	var stdlog bytes.Buffer
	log.SetOutput(&stdlog)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	conn, err := db.Open(filepath.Join(t.TempDir(), "folio.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	res, err := conn.Exec(`INSERT INTO admin_users (username, password_hash) VALUES ('admin', 'h')`)
	if err != nil {
		t.Fatal(err)
	}
	uid, _ := res.LastInsertId()
	repo := models.NewRepository(conn)
	reg := blocks.Default()
	mgr := builds.NewManager(func(context.Context) ([]byte, error) { return nil, nil }, 50)
	core := services.NewCore(services.CoreConfig{Repo: repo, Blocks: reg, Builds: mgr, UploadDir: t.TempDir(),
		MediaOptimize: func(data []byte, dst string, _, _ int, _ bool) error { return os.WriteFile(dst, data, 0o644) },
		MediaWebP: func(_ image.Image, dst string, _ int) error {
			return os.WriteFile(dst, []byte("RIFF\x00\x00\x00\x00WEBP"), 0o644)
		},
	})

	var access bytes.Buffer
	e := echo.New()
	e.Use(accessLogger(&access))
	registerAgentRoutes(e, e.Group("/api/v1"), mcpserver.Deps{Core: core, Repo: repo, Blocks: reg, Builds: mgr,
		Version: "test", Tickets: mcpserver.NewUploadTickets()})
	srv := httptest.NewServer(e)
	t.Cleanup(srv.Close)

	scopes, _ := actor.ParseScopes("content")
	tok, _, err := agentauth.IssuePAT(context.Background(), repo, uid, "test", scopes, nil)
	if err != nil {
		t.Fatal(err)
	}

	// request_upload over /mcp.
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": "request_upload", "arguments": map[string]any{}}})
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/mcp", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var msg struct {
		Result struct {
			StructuredContent struct {
				UploadPath string `json:"upload_path"`
			} `json:"structuredContent"`
		} `json:"result"`
	}
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		if data, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
			json.Unmarshal([]byte(data), &msg)
			break
		}
	}
	resp.Body.Close()
	path := msg.Result.StructuredContent.UploadPath
	ticket := strings.TrimPrefix(path, mcpserver.UploadPathPrefix)
	if ticket == "" || ticket == path {
		t.Fatalf("upload_path = %q", path)
	}

	img := image.NewRGBA(image.Rect(0, 0, 3, 3))
	img.Set(1, 1, color.RGBA{G: 200, A: 255})
	var pngBuf, form bytes.Buffer
	png.Encode(&pngBuf, img)
	mw := multipart.NewWriter(&form)
	fw, _ := mw.CreateFormFile("file", "dot.png")
	fw.Write(pngBuf.Bytes())
	mw.Close()
	for _, want := range []int{http.StatusOK, http.StatusNotFound} {
		resp, err := http.Post(srv.URL+path, mw.FormDataContentType(), bytes.NewReader(form.Bytes()))
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("upload = %d %s, want %d", resp.StatusCode, b, want)
		}
	}

	logged := access.String() + stdlog.String()
	if !strings.Contains(access.String(), `"uri":"/mcp"`) {
		t.Fatalf("access log doesn't record /mcp: %q", access.String())
	}
	if !strings.Contains(stdlog.String(), "[agent upload]") {
		t.Fatalf("no redacted upload line: %q", stdlog.String())
	}
	for _, secret := range []string{ticket, tok} {
		if strings.Contains(logged, secret) {
			t.Fatalf("log contains a secret: %q", logged)
		}
	}
}
