package catalogmcp

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"slices"
	"sync"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/protocol"
)

const (
	webCookiePrefix = "media_workflow_catalog_"
	sessionLifetime = 15 * time.Minute
	maxSessions     = 2048
)

type webSession struct {
	principal principal
	expires   time.Time
}

type webSessions struct {
	mu     sync.Mutex
	active map[[32]byte]webSession
	now    func() time.Time
}

func newWebSessions() *webSessions {
	return &webSessions{active: make(map[[32]byte]webSession), now: time.Now}
}

// Mint a new opaque ID on every login. Neither credentials nor raw cookie
// values are retained. Cleanup on login bounds memory without a background job.
func (s *webSessions) login(old []byte, p principal) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for id, session := range s.active {
		if !now.Before(session.expires) {
			delete(s.active, id)
		}
	}
	delete(s.active, sha256.Sum256(old))
	if len(s.active) >= maxSessions {
		return "", false
	}
	id := rand.Text()
	s.active[sha256.Sum256([]byte(id))] = webSession{principal: p, expires: now.Add(sessionLifetime)}
	return id, true
}

func (s *webSessions) lookup(raw []byte, revoke bool) (principal, bool) {
	key := sha256.Sum256(raw)
	s.mu.Lock()
	defer s.mu.Unlock()
	session, ok := s.active[key]
	valid := ok && s.now().Before(session.expires)
	if !valid || revoke {
		delete(s.active, key)
	}
	return session.principal, valid
}

func (a *webAPI) session(ctx context.Context, c *app.RequestContext) {
	if c.IsGet() {
		if p, ok := a.authenticate(ctx, c, false); ok {
			if p.grant != nil {
				if !p.permits("session.read", false) {
					webError(c, 403, "forbidden")
					return
				}
				p.audit(ctx, "session.read")
			}
			a.sessionInfo(c, p)
		}
		return
	}
	if a.sessions == nil || (!c.IsPost() && string(c.Method()) != "DELETE") {
		webError(c, 405, "method_not_allowed")
		return
	}
	if len(c.Request.Header.PeekAll("Authorization")) != 0 {
		webError(c, 403, "forbidden")
		return
	}
	key, ok := webOrigin(c, true)
	if !ok {
		return
	}
	if !c.IsPost() {
		a.sessions.lookup(c.Cookie(key), true)
		setWebCookie(c, key, "", -1)
		c.Status(204)
		return
	}
	if !webJSON(c, 4<<10) {
		return
	}
	var body map[string]string
	if json.Unmarshal(c.Request.Body(), &body) != nil || len(body) != 1 || body["token"] == "" {
		webError(c, 400, "invalid_input")
		return
	}
	p, ok := a.credentials[sha256.Sum256([]byte(body["token"]))]
	if !ok || p.role == "worker" || a.infra != nil && p.role != "" {
		webError(c, 401, "unauthorized")
		return
	}
	if a.infra != nil {
		p.role = "standalone"
	}
	id, ok := a.sessions.login(c.Cookie(key), p)
	if !ok {
		webError(c, 503, "session_limit")
		return
	}
	setWebCookie(c, key, id, int(sessionLifetime.Seconds()))
	a.sessionInfo(c, p)
}

// In Infra the GET grant only supplies hints for the editor. Each POST
// requires a separate credential carrying the requested operation.
func (a *webAPI) sessionInfo(c *app.RequestContext, p principal) {
	writes := []string{}
	for name, op := range a.ops {
		if op.tool.Write && p.permits(name, true) {
			writes = append(writes, name)
		}
	}
	slices.Sort(writes)
	c.JSON(200, map[string]any{
		"owner": p.owner, "read_only": len(writes) == 0, "write_operations": writes,
		"can_publish_capability": slices.Contains(writes, "publish_workflow_capability"),
		"can_retire_capability":  slices.Contains(writes, "retire_workflow_capability"),
		"can_resume_job":         slices.Contains(writes, "resume_job"),
		"can_cancel_job":         slices.Contains(writes, "cancel_job"),
	})
}

func setWebCookie(c *app.RequestContext, key, value string, maxAge int) {
	// The standalone listener accepts HTTP on loopback only.
	c.SetCookie(key, value, maxAge, "/api", "", protocol.CookieSameSiteStrictMode, false, true)
}
