package mcpserver

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"folio/internal/actor"
	"folio/internal/agentauth"
	"folio/internal/services"
	"folio/internal/siteurl"
)

// One-time upload links (request_upload): an agent asks for a link over MCP
// and uploads a file from its own shell with curl, so the bytes never pass
// through the model. The link's ticket is the credential: it works once,
// for 10 minutes, and only while the credential that asked for it is live.

// UploadPathPrefix is where the upload endpoint is mounted.
const UploadPathPrefix = "/api/v1/agent-uploads/"

const (
	uploadTicketTTL = 10 * time.Minute
	// maxTicketsPerOwner caps the live tickets of one credential; past it
	// request_upload is refused (unused tickets are not dropped).
	maxTicketsPerOwner = 20
	// uploadOverhead is the multipart framing allowed on top of the file.
	uploadOverhead = 1 << 20
)

// uploadTicket is what a ticket authorizes.
type uploadTicket struct {
	Owner       string
	UserID      int64
	TokenID     int64
	Scopes      actor.ScopeSet
	ChangeSetID string
	Alt         string
	Filename    string
	Created     time.Time
	Expires     time.Time
}

// UploadTickets is the in-memory store of one-time upload tickets, shared by
// the MCP handler (which issues them) and UploadHandler (which claims them).
// Only each ticket's SHA-256 is kept; tickets are lost on restart.
type UploadTickets struct {
	mu     sync.Mutex
	now    func() time.Time
	byHash map[string]uploadTicket
}

// NewUploadTickets returns an empty store.
func NewUploadTickets() *UploadTickets {
	return &UploadTickets{now: time.Now, byHash: map[string]uploadTicket{}}
}

func ticketHash(plain string) string {
	sum := sha256.Sum256([]byte(plain))
	return hex.EncodeToString(sum[:])
}

// purge drops expired tickets; the caller holds mu.
func (u *UploadTickets) purge(now time.Time) {
	for h, t := range u.byHash {
		if !now.Before(t.Expires) {
			delete(u.byHash, h)
		}
	}
}

// issue stores t (Created and Expires are set here) and returns the plain
// ticket. It is refused when t.Owner already has maxTicketsPerOwner live.
func (u *UploadTickets) issue(t uploadTicket) (string, uploadTicket, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", t, fmt.Errorf("generate upload ticket: %w", err)
	}
	plain := base64.RawURLEncoding.EncodeToString(raw[:])

	u.mu.Lock()
	defer u.mu.Unlock()
	now := u.now()
	u.purge(now)
	n := 0
	for _, o := range u.byHash {
		if o.Owner == t.Owner {
			n++
		}
	}
	if n >= maxTicketsPerOwner {
		return "", t, &services.Error{Status: http.StatusTooManyRequests, Code: "too_many_uploads",
			Message: fmt.Sprintf("this connection already has %d unused upload links; use them, or wait up to 10 minutes for them to expire", n)}
	}
	t.Created, t.Expires = now, now.Add(uploadTicketTTL)
	u.byHash[ticketHash(plain)] = t
	return plain, t, nil
}

// clock is the store's current time.
func (u *UploadTickets) clock() time.Time {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.now()
}

// claim removes and returns the ticket, if it is live. A ticket can be
// claimed once.
func (u *UploadTickets) claim(plain string) (uploadTicket, bool) {
	h := ticketHash(plain)
	u.mu.Lock()
	defer u.mu.Unlock()
	t, ok := u.byHash[h]
	if !ok {
		return uploadTicket{}, false
	}
	delete(u.byHash, h)
	if !u.now().Before(t.Expires) {
		return uploadTicket{}, false
	}
	return t, true
}

// ── request_upload ────────────────────────────────────────────────────────────

func addUploadTools(s *mcp.Server, d Deps, scopes actor.ScopeSet) {
	if d.Tickets == nil {
		return
	}
	addTool(s, scopes, actor.Content, &mcp.Tool{
		Name: "request_upload",
		Description: "Get a one-time link to upload a file from the local disk (a logo, photo or PDF in the project folder): " +
			"run the returned curl command from your shell, with <path> replaced by the file's path, so the bytes never pass through you. " +
			"The link works once and expires in 10 minutes; request a new one per file. " +
			"The curl response is the same JSON as upload_media's (media.url, existed, change_set_id, alt), with the same rules: JPEG, PNG, WebP, GIF, SVG or PDF only, judged by content; repeats return the first upload. " +
			"upload_url is built from the site's public address: if it is absent, or you reach Folio on another origin (localhost, a tunnel), prefix upload_path with the origin (scheme, host and port) of the Folio MCP URL you are connected to instead. " +
			"A connection may hold 20 unused links; further requests are refused until some are used or expire. " +
			"For a public image use upload_media with url instead. Pass change_set_id from begin_change.",
	}, func(ctx context.Context, in requestUploadIn) (requestUploadOut, error) {
		return requestUpload(ctx, d, in)
	})
}

type requestUploadIn struct {
	ChangeArg
	Filename string `json:"filename,omitempty" jsonschema:"A name for the upload; default the uploaded file's own name"`
	Alt      string `json:"alt,omitempty" jsonschema:"Alt text; echoed back in the upload's response for the block that shows the image"`
}

type requestUploadOut struct {
	UploadPath string `json:"upload_path"`
	UploadURL  string `json:"upload_url,omitempty"`
	ExpiresAt  string `json:"expires_at"`
	Field      string `json:"field"`
	Curl       string `json:"curl"`
}

func requestUpload(ctx context.Context, d Deps, in requestUploadIn) (requestUploadOut, error) {
	a := actor.From(ctx)
	ti := tokenInfoFrom(ctx)
	var tokenID int64
	if ti != nil {
		tokenID, _ = ti.Extra["token_id"].(int64)
	}
	if a.Owner == "" || tokenID == 0 {
		return requestUploadOut{}, services.Forbidden("this call carries no agent credential")
	}
	csID := strings.TrimSpace(in.ChangeSetID)
	if csID != "" {
		if err := checkOpenSet(ctx, d, a.Owner, csID); err != nil {
			return requestUploadOut{}, err
		}
	}
	plain, t, err := d.Tickets.issue(uploadTicket{
		Owner: a.Owner, UserID: a.UserID, TokenID: tokenID, Scopes: a.Scopes,
		ChangeSetID: csID, Alt: in.Alt, Filename: strings.TrimSpace(in.Filename),
	})
	if err != nil {
		return requestUploadOut{}, err
	}
	out := requestUploadOut{
		UploadPath: UploadPathPrefix + plain,
		ExpiresAt:  t.Expires.UTC().Format(time.RFC3339),
		Field:      "file",
	}
	target := out.UploadPath
	if u, _, ok := siteurl.Resolve(ctx, d.Repo); ok {
		out.UploadURL = u + out.UploadPath
		target = out.UploadURL
	}
	out.Curl = "curl -sS -F 'file=@<path>' '" + target + "'"
	return out, nil
}

// ── Upload endpoint ───────────────────────────────────────────────────────────

const ticketNotFound = "this upload link is unknown, used or expired; call request_upload for a new one"

// UploadHandler serves POST /api/v1/agent-uploads/:ticket: a multipart form
// with one file in the field "file", stored like upload_media as the agent
// that requested the link. The ticket is consumed by the first request,
// whatever its outcome. It is never logged.
func UploadHandler(d Deps) http.Handler {
	d = d.withDefaults()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		owner, status := serveUpload(w, r, d)
		if owner == "" {
			owner = "-"
		}
		log.Printf("[agent upload] %s %s %s… %d", owner, r.Method, UploadPathPrefix, status)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) int {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false) // curl prints it: keep "<path>" readable
	_ = enc.Encode(v)
	return status
}

func writeUploadError(w http.ResponseWriter, status int, msg string) int {
	return writeJSON(w, status, map[string]string{"error": msg})
}

// serveUpload handles one upload and returns the credential owner (when the
// ticket was valid) and the status sent.
func serveUpload(w http.ResponseWriter, r *http.Request, d Deps) (string, int) {
	if d.Tickets == nil {
		return "", writeUploadError(w, http.StatusNotFound, ticketNotFound)
	}
	t, ok := d.Tickets.claim(path.Base(r.URL.Path))
	if !ok {
		return "", writeUploadError(w, http.StatusNotFound, ticketNotFound)
	}
	ctx := r.Context()
	if status := checkLive(w, r, d, t); status != 0 {
		return t.Owner, status
	}
	if !t.Scopes.Has(actor.Content) {
		return t.Owner, writeUploadError(w, http.StatusForbidden, "uploads need the content scope")
	}

	r.Body = http.MaxBytesReader(w, r.Body, services.MaxUploadSize+uploadOverhead)
	data, name, status, msg := readUploadFile(r)
	if status != 0 {
		return t.Owner, writeUploadError(w, status, msg)
	}
	if t.Filename != "" {
		name = t.Filename
	}
	// The body may have streamed for a while: a credential revoked
	// meanwhile must not get its upload stored.
	if status := checkLive(w, r, d, t); status != 0 {
		return t.Owner, status
	}

	ctx = actor.With(ctx, actor.Actor{Kind: actor.Agent, UserID: t.UserID, Owner: t.Owner, Scopes: t.Scopes})
	out, err := storeUpload(ctx, d, t, data, name)
	if err != nil {
		if se, ok := services.AsError(err); ok {
			return t.Owner, writeUploadError(w, se.Status, se.Error())
		}
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return t.Owner, writeUploadError(w, http.StatusServiceUnavailable, "the upload was cancelled")
		}
		log.Printf("[agent upload] %s: %v", t.Owner, err)
		return t.Owner, writeUploadError(w, http.StatusInternalServerError, "failed to save file")
	}
	return t.Owner, writeJSON(w, http.StatusOK, out)
}

// checkLive answers 401 (or 500) unless the ticket's credential is still
// live, and returns the status sent, or 0 when it is live.
func checkLive(w http.ResponseWriter, r *http.Request, d Deps, t uploadTicket) int {
	live, err := agentauth.StillLive(r.Context(), d.Repo, t.TokenID, t.Created, d.Tickets.clock())
	if err != nil {
		log.Printf("[agent upload] %s: check credential: %v", t.Owner, err)
		return writeUploadError(w, http.StatusInternalServerError, "failed to check the credential")
	}
	if !live {
		return writeUploadError(w, http.StatusUnauthorized,
			"the connection that requested this upload link was revoked or expired; reconnect and request a new link")
	}
	return 0
}

// readUploadFile reads the one file in the multipart field "file". A
// non-zero status is the error to send.
func readUploadFile(r *http.Request) (data []byte, name string, status int, msg string) {
	const want = `send the image as multipart/form-data with exactly one file in the field "file" (curl -F 'file=@<path>')`
	mr, err := r.MultipartReader()
	if err != nil {
		return nil, "", http.StatusBadRequest, want
	}
	found := false
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			if tooBig(err) {
				return nil, "", http.StatusRequestEntityTooLarge, "file exceeds 20 MB limit"
			}
			return nil, "", http.StatusBadRequest, want
		}
		if part.FormName() != "file" || part.FileName() == "" {
			if _, err := io.Copy(io.Discard, part); err != nil && tooBig(err) {
				return nil, "", http.StatusRequestEntityTooLarge, "file exceeds 20 MB limit"
			}
			continue
		}
		if found {
			return nil, "", http.StatusBadRequest, want
		}
		found = true
		name = part.FileName()
		data, err = io.ReadAll(io.LimitReader(part, services.MaxUploadSize+1))
		if err != nil {
			if tooBig(err) {
				return nil, "", http.StatusRequestEntityTooLarge, "file exceeds 20 MB limit"
			}
			return nil, "", http.StatusBadRequest, "failed to read the upload"
		}
		if len(data) > services.MaxUploadSize {
			return nil, "", http.StatusRequestEntityTooLarge, "file exceeds 20 MB limit"
		}
	}
	if !found {
		return nil, "", http.StatusBadRequest, want
	}
	return data, name, 0, ""
}

func tooBig(err error) bool {
	var mbe *http.MaxBytesError
	return errors.As(err, &mbe)
}

// storeUpload stores the file like upload_media, in the ticket's change set
// (re-checked now) or in a new set labelled upload_media.
func storeUpload(ctx context.Context, d Deps, t uploadTicket, data []byte, name string) (uploadMediaOut, error) {
	ctx, done, err := withChangeSet(ctx, d, ChangeArg{ChangeSetID: t.ChangeSetID}, "upload_media")
	if err != nil {
		return uploadMediaOut{}, err
	}
	defer done()
	m, existed, res, err := d.Core.UploadMediaBytes(ctx, data, name)
	if err != nil {
		return uploadMediaOut{}, err
	}
	return uploadMediaOut{WriteMeta: writeMeta(res), Media: toMediaOut(m), Existed: existed, Alt: t.Alt}, nil
}
