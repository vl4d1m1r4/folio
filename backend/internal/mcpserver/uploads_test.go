package mcpserver

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type requestUploadResult struct {
	UploadPath string `json:"upload_path"`
	UploadURL  string `json:"upload_url"`
	ExpiresAt  string `json:"expires_at"`
	Field      string `json:"field"`
	Curl       string `json:"curl"`
}

type uploadHTTPResult struct {
	ChangeSetID string `json:"change_set_id"`
	Existed     bool   `json:"existed"`
	Alt         string `json:"alt"`
	Error       string `json:"error"`
	Media       struct {
		ID           float64 `json:"id"`
		URL          string  `json:"url"`
		OriginalName string  `json:"original_name"`
	} `json:"media"`
}

func pngBytes(t *testing.T) []byte {
	t.Helper()
	b, err := base64.StdEncoding.DecodeString(pngBase64(t))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func requestUploadOK(t *testing.T, cs *mcp.ClientSession, args map[string]any) requestUploadResult {
	t.Helper()
	return decode[requestUploadResult](t, call(t, cs, "request_upload", args))
}

// postFile POSTs data as the multipart field "file" (or no file when field
// is "") to the upload server and returns the status and decoded body.
func (e *testEnv) postFile(path, field, filename string, data []byte) (int, uploadHTTPResult, string) {
	e.t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	if field != "" {
		fw, err := mw.CreateFormFile(field, filename)
		if err != nil {
			e.t.Fatal(err)
		}
		fw.Write(data)
	} else {
		mw.WriteField("other", "x")
	}
	mw.Close()
	resp, err := http.Post(e.up.URL+path, mw.FormDataContentType(), &body)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out uploadHTTPResult
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out, string(raw)
}

func TestRequestUploadHappyPath(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	tok, _ := e.pat("content")
	cs := e.client(tok)
	data := pngBytes(t)

	link := requestUploadOK(t, cs, map[string]any{"alt": "A dot"})
	if !strings.HasPrefix(link.UploadPath, UploadPathPrefix) || len(strings.TrimPrefix(link.UploadPath, UploadPathPrefix)) != 43 {
		t.Fatalf("upload_path = %q", link.UploadPath)
	}
	if link.UploadURL != testSite+link.UploadPath || link.Field != "file" ||
		link.Curl != "curl -sS -F 'file=@<path>' '"+link.UploadURL+"'" {
		t.Fatalf("link = %+v", link)
	}
	exp, err := time.Parse(time.RFC3339, link.ExpiresAt)
	if err != nil || exp.Before(time.Now().Add(9*time.Minute)) || exp.After(time.Now().Add(11*time.Minute)) {
		t.Fatalf("expires_at = %q (%v)", link.ExpiresAt, err)
	}

	status, out, raw := e.postFile(link.UploadPath, "file", "dot.png", data)
	if status != http.StatusOK || out.Existed || !strings.HasPrefix(out.Media.URL, "/uploads/") ||
		out.ChangeSetID == "" || out.Alt != "A dot" || out.Media.OriginalName != "dot.png" {
		t.Fatalf("upload = %d %s", status, raw)
	}
	set, _ := e.repo.GetChangeSet(context.Background(), out.ChangeSetID)
	if set == nil || set.Label != "upload_media" || set.Status != "closed" || set.Entities != 1 {
		t.Fatalf("change set = %+v", set)
	}

	// The same bytes through a new link (and a filename override) are the
	// first upload.
	link2 := requestUploadOK(t, cs, map[string]any{"filename": "renamed.png"})
	status, again, raw := e.postFile(link2.UploadPath, "file", "dot.png", data)
	if status != http.StatusOK || !again.Existed || again.Media.ID != out.Media.ID || again.ChangeSetID != "" {
		t.Fatalf("repeat upload = %d %s", status, raw)
	}

	u := decode[undoOut](t, call(t, cs, "undo_change", map[string]any{"change_set_id": out.ChangeSetID}))
	if len(u.Restored) != 1 || !strings.HasPrefix(u.Restored[0], "media:") {
		t.Fatalf("undo_change = %+v", u)
	}
	if m, _ := e.repo.GetMediaFile(context.Background(), int64(out.Media.ID)); m != nil {
		t.Fatal("media still present after undo")
	}
}

func TestUploadFilenameOverride(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	tok, _ := e.pat("content")
	link := requestUploadOK(t, e.client(tok), map[string]any{"filename": "logo.png"})
	status, out, raw := e.postFile(link.UploadPath, "file", "IMG_0001.png", pngBytes(t))
	if status != http.StatusOK || out.Media.OriginalName != "logo.png" {
		t.Fatalf("upload = %d %s", status, raw)
	}
}

func TestUploadTicketSingleUseExpiredUnknown(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	tok, _ := e.pat("content")
	cs := e.client(tok)
	data := pngBytes(t)

	link := requestUploadOK(t, cs, map[string]any{})
	if status, _, raw := e.postFile(link.UploadPath, "file", "a.png", data); status != http.StatusOK {
		t.Fatalf("first = %d %s", status, raw)
	}
	_, _, notFound := e.postFile(link.UploadPath, "file", "a.png", data)
	if status, out, _ := e.postFile(link.UploadPath, "file", "a.png", data); status != http.StatusNotFound || out.Error == "" {
		t.Fatalf("reused ticket = %d", status)
	}

	// Unknown.
	unknown := UploadPathPrefix + strings.Repeat("A", 43)
	if status, _, raw := e.postFile(unknown, "file", "a.png", data); status != http.StatusNotFound || raw != notFound {
		t.Fatalf("unknown ticket = %d %s", status, raw)
	}

	// Expired: the clock moves past the 10 minutes.
	link = requestUploadOK(t, cs, map[string]any{})
	e.deps.Tickets.mu.Lock()
	e.deps.Tickets.now = func() time.Time { return time.Now().Add(uploadTicketTTL + time.Second) }
	e.deps.Tickets.mu.Unlock()
	if status, _, raw := e.postFile(link.UploadPath, "file", "a.png", data); status != http.StatusNotFound || raw != notFound {
		t.Fatalf("expired ticket = %d %s", status, raw)
	}
}

func TestUploadRefusedTypeConsumesTicket(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	tok, _ := e.pat("content")
	cs := e.client(tok)

	link := requestUploadOK(t, cs, map[string]any{})
	page := []byte(`<!DOCTYPE html><html><body><svg xmlns="http://www.w3.org/2000/svg"></svg></body></html>`)
	status, out, raw := e.postFile(link.UploadPath, "file", "logo.svg", page)
	if status != http.StatusUnsupportedMediaType || !strings.Contains(out.Error, "SVG and PDF") {
		t.Fatalf("HTML = %d %s", status, raw)
	}
	if status, _, _ := e.postFile(link.UploadPath, "file", "a.png", pngBytes(t)); status != http.StatusNotFound {
		t.Fatalf("ticket after a refused upload = %d, want 404", status)
	}

	// A form without the file field is a 400, and also uses the ticket.
	link = requestUploadOK(t, cs, map[string]any{})
	if status, out, raw := e.postFile(link.UploadPath, "", "", nil); status != http.StatusBadRequest || !strings.Contains(out.Error, `"file"`) {
		t.Fatalf("missing field = %d %s", status, raw)
	}
	if status, _, _ := e.postFile(link.UploadPath, "file", "a.png", pngBytes(t)); status != http.StatusNotFound {
		t.Fatalf("ticket after a missing field = %d, want 404", status)
	}
	if n, _, _ := e.repo.ListMediaFiles(context.Background(), 10, 0); len(n) != 0 {
		t.Fatalf("media stored: %+v", n)
	}
}

func TestUploadDeadCredential(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	ctx := context.Background()
	tok, id := e.pat("content")
	link := requestUploadOK(t, e.client(tok), map[string]any{})
	if ok, err := e.repo.RevokeAgentToken(ctx, id); !ok || err != nil {
		t.Fatalf("revoke: %v %v", ok, err)
	}
	if status, _, raw := e.postFile(link.UploadPath, "file", "a.png", pngBytes(t)); status != http.StatusUnauthorized {
		t.Fatalf("revoked PAT = %d %s", status, raw)
	}

	// A password change after the link was made kills it too.
	tok2, _ := e.pat("content")
	link = requestUploadOK(t, e.client(tok2), map[string]any{})
	if err := e.repo.UpdateAdminPassword(ctx, e.uid, "h2", time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if status, _, raw := e.postFile(link.UploadPath, "file", "a.png", pngBytes(t)); status != http.StatusUnauthorized {
		t.Fatalf("after password change = %d %s", status, raw)
	}
}

func TestUploadOAuthGrant(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	ctx := context.Background()
	toks := e.oauthTokens(1)
	cs := e.client(toks[0])

	// The access token expiring or rotating doesn't matter, only the grant.
	link := requestUploadOK(t, cs, map[string]any{})
	if _, err := e.db.ExecContext(ctx, `UPDATE agent_tokens SET expires_at = datetime('now', '-1 minute')`); err != nil {
		t.Fatal(err)
	}
	if status, _, raw := e.postFile(link.UploadPath, "file", "a.png", pngBytes(t)); status != http.StatusOK {
		t.Fatalf("live grant, expired access token = %d %s", status, raw)
	}
	if _, err := e.db.ExecContext(ctx, `UPDATE agent_tokens SET expires_at = datetime('now', '+1 hour')`); err != nil {
		t.Fatal(err)
	}

	link = requestUploadOK(t, cs, map[string]any{})
	grants, _ := e.repo.ListGrants(ctx)
	if ok, err := e.repo.RevokeGrant(ctx, grants[0].ID); !ok || err != nil {
		t.Fatalf("revoke grant: %v %v", ok, err)
	}
	if status, _, raw := e.postFile(link.UploadPath, "file", "b.png", pngBytes(t)); status != http.StatusUnauthorized {
		t.Fatalf("revoked grant = %d %s", status, raw)
	}
}

func TestRequestUploadChangeSet(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	a, _ := e.pat("content")
	b, _ := e.pat("content")
	ca, cb := e.client(a), e.client(b)

	begun := decode[beginOut](t, call(t, ca, "begin_change", map[string]any{"label": "Logos"}))
	// Another credential's set is refused when the link is requested.
	res := call(t, cb, "request_upload", map[string]any{"change_set_id": begun.ChangeSetID})
	if !res.IsError || !strings.Contains(resultText(res), "belongs to another connection") {
		t.Fatalf("other set: %v %s", res.IsError, resultText(res))
	}

	link := requestUploadOK(t, ca, map[string]any{"change_set_id": begun.ChangeSetID})
	status, out, raw := e.postFile(link.UploadPath, "file", "a.png", pngBytes(t))
	if status != http.StatusOK || out.ChangeSetID != begun.ChangeSetID {
		t.Fatalf("upload = %d %s", status, raw)
	}
	set, _ := e.repo.GetChangeSet(context.Background(), begun.ChangeSetID)
	if set == nil || set.Status != "open" || set.Entities != 1 {
		t.Fatalf("set = %+v", set)
	}

	// The set closing between the request and the upload is a 409.
	link = requestUploadOK(t, ca, map[string]any{"change_set_id": begun.ChangeSetID})
	call(t, ca, "end_change", map[string]any{"change_set_id": begun.ChangeSetID})
	status, out, raw = e.postFile(link.UploadPath, "file", "b.gif", gifBytes())
	if status != http.StatusConflict || !strings.Contains(out.Error, "is closed or belongs to another connection") {
		t.Fatalf("closed set = %d %s", status, raw)
	}
}

func gifBytes() []byte {
	// A 1×1 GIF.
	b, _ := base64.StdEncoding.DecodeString("R0lGODlhAQABAIAAAP///wAAACH5BAEAAAAALAAAAAABAAEAAAICRAEAOw==")
	return b
}

func TestRequestUploadScope(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	design, _ := e.pat("design settings code")
	if toolNames(t, e.client(design))["request_upload"] {
		t.Error("a token without content lists request_upload")
	}
	content, _ := e.pat("content")
	if !toolNames(t, e.client(content))["request_upload"] {
		t.Error("a content token lacks request_upload")
	}
}

func TestRequestUploadLimitPerOwner(t *testing.T) {
	e := newEnv(t, 1000, 1000, nil)
	tok, _ := e.pat("content")
	cs := e.client(tok)
	for range maxTicketsPerOwner {
		requestUploadOK(t, cs, map[string]any{})
	}
	res := call(t, cs, "request_upload", map[string]any{})
	if !res.IsError || !strings.Contains(resultText(res), "unused upload links") {
		t.Fatalf("21st link: %v %s", res.IsError, resultText(res))
	}
	// Another credential has its own allowance.
	other, _ := e.pat("content")
	requestUploadOK(t, e.client(other), map[string]any{})
}

func TestRequestUploadWithoutCanonicalURL(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	tok, _ := e.pat("content")
	cs := e.client(tok)
	// The PAT works without a canonical URL; only OAuth needs one.
	t.Setenv("SITE_URL", "")
	link := requestUploadOK(t, cs, map[string]any{})
	if link.UploadURL != "" || link.Curl != "curl -sS -F 'file=@<path>' '"+link.UploadPath+"'" {
		t.Fatalf("link without a canonical URL = %+v", link)
	}
	if status, _, raw := e.postFile(link.UploadPath, "file", "a.png", pngBytes(t)); status != http.StatusOK {
		t.Fatalf("upload = %d %s", status, raw)
	}
}

func TestUploadNeverLogsTicket(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(io.Discard) })

	e := newEnv(t, 0, 0, nil)
	tok, id := e.pat("content")
	cs := e.client(tok)
	var tickets []string
	for _, step := range []func(path string){
		func(path string) { e.postFile(path, "file", "a.png", pngBytes(t)) },
		func(path string) { e.postFile(path, "file", "a.html", []byte("<html></html>")) },
		func(path string) { e.postFile(path, "", "", nil) },
		func(path string) {
			e.repo.RevokeAgentToken(context.Background(), id)
			e.postFile(path, "file", "a.png", pngBytes(t))
		},
	} {
		link := requestUploadOK(t, cs, map[string]any{})
		tickets = append(tickets, strings.TrimPrefix(link.UploadPath, UploadPathPrefix))
		step(link.UploadPath)
		step(link.UploadPath) // the 404
	}
	logged := buf.String()
	if !strings.Contains(logged, "[agent upload]") {
		t.Fatalf("no upload log lines: %q", logged)
	}
	for _, tk := range append(tickets, tok) {
		if strings.Contains(logged, tk) {
			t.Fatalf("log contains a secret: %q", logged)
		}
	}
}

// revokeOnRead revokes a token on the first read of the body, i.e. after
// the handler's first credential check and while the body streams.
type revokeOnRead struct {
	io.ReadCloser
	once   sync.Once
	revoke func()
}

func (b *revokeOnRead) Read(p []byte) (int, error) {
	b.once.Do(b.revoke)
	return b.ReadCloser.Read(p)
}

func TestUploadCredentialRevokedWhileStreaming(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	tok, id := e.pat("content")
	link := requestUploadOK(t, e.client(tok), map[string]any{})

	var revoked atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = &revokeOnRead{ReadCloser: r.Body, revoke: func() {
			ok, err := e.repo.RevokeAgentToken(context.Background(), id)
			revoked.Store(ok && err == nil)
		}}
		UploadHandler(e.deps).ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	up := e.up
	e.up = srv
	t.Cleanup(func() { e.up = up })

	status, _, raw := e.postFile(link.UploadPath, "file", "a.png", pngBytes(t))
	if !revoked.Load() {
		t.Fatal("the body was never read")
	}
	if status != http.StatusUnauthorized {
		t.Fatalf("revoked mid-upload = %d %s, want 401", status, raw)
	}
	if n, _, _ := e.repo.ListMediaFiles(context.Background(), 10, 0); len(n) != 0 {
		t.Fatalf("media stored: %+v", n)
	}
}

// SVG and PDF files go through request_upload too, stored by their content.
func TestUploadAcceptsSVGAndPDF(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	tok, _ := e.pat("content")
	cs := e.client(tok)
	for _, tc := range []struct {
		name, ext string
		data      []byte
	}{
		{"logo.png", ".svg", []byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg" width="4" height="4"></svg>`)},
		{"menu.html", ".pdf", []byte("%PDF-1.4\n%%EOF\n")},
	} {
		link := requestUploadOK(t, cs, map[string]any{})
		status, out, raw := e.postFile(link.UploadPath, "file", tc.name, tc.data)
		if status != http.StatusOK || !strings.HasSuffix(out.Media.URL, tc.ext) || out.Media.OriginalName != tc.name {
			t.Fatalf("%s = %d %s", tc.name, status, raw)
		}
	}
}
