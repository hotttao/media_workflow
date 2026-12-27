package catalogmcp

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"html/template"
	"mime"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/protocol"
)

// OAuth is an optional, single-process authorization server for one pre-approved
// public client. Only its registered redirect URI is accepted. Restarting drops
// pending authorizations and bearer grants, but the public client ID is stable.
type OAuth struct {
	origin, host, callback, client, cookie string
	credentials                            auth
	mu                                     sync.Mutex
	tickets                                map[string]challenge
	codes                                  map[string]authorization
	tokens                                 map[string]*grant
	now                                    func() time.Time
}
type challenge struct {
	state, pkce, cookie string
	readOnly            bool
	until               time.Time
}
type authorization struct {
	principal principal
	pkce      string
	until     time.Time
}
type grant struct {
	principal       principal
	access, refresh string
	expires, until  time.Time
	revoked         bool
}

const maxOAuthEntries = 8192

var verifierPattern = regexp.MustCompile(`^[A-Za-z0-9._~-]{43,128}$`)

func fingerprint(value string) string {
	sum := sha256.Sum256([]byte(value))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}
func trustedURL(raw string, callback bool) (*url.URL, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Opaque != "" || u.RawPath != "" ||
		strings.ContainsAny(raw, "?#\\ \r\n\t") || u.Host != strings.ToLower(u.Host) || strings.HasSuffix(u.Host, ":") ||
		(u.Scheme != "https" && !(u.Scheme == "http" && u.Hostname() == "127.0.0.1")) {
		return nil, false
	}
	if u.Port() != "" {
		p, err := strconv.ParseUint(u.Port(), 10, 16)
		if err != nil || p == 0 {
			return nil, false
		}
	}
	if callback != (u.Path != "") || raw != u.String() {
		return nil, false
	}
	return u, true
}

func NewOAuth(origin, callback string, creds auth) (*OAuth, error) {
	if origin == "" && callback == "" {
		return nil, nil
	}
	service, ok := trustedURL(origin, false)
	_, trusted := trustedURL(callback, true)
	if !ok || !trusted {
		return nil, errors.New("configure CATALOG_OAUTH_ORIGIN and CATALOG_OAUTH_CALLBACK with HTTPS or HTTP on 127.0.0.1")
	}
	client := "nap_" + fingerprint(origin+"\x00"+callback)
	return &OAuth{origin: origin, host: service.Host, callback: callback, credentials: creds,
		client: client, cookie: "catalog_consent_" + client[:16], now: time.Now,
		tickets: map[string]challenge{}, codes: map[string]authorization{}, tokens: map[string]*grant{}}, nil
}
func (o *OAuth) bearer(token string) (principal, bool) {
	if o == nil || !strings.HasPrefix(token, "access_") {
		return principal{}, false
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	key := fingerprint(token)
	g := o.tokens[key]
	if g == nil || g.revoked || key != g.access || !o.now().Before(g.expires) {
		return principal{}, false
	}
	return g.principal, true
}
func (o *OAuth) sweep(now time.Time) {
	for k, v := range o.tickets {
		if !now.Before(v.until) {
			delete(o.tickets, k)
		}
	}
	for k, v := range o.codes {
		if !now.Before(v.until) {
			delete(o.codes, k)
		}
	}
	for k, v := range o.tokens {
		if v.revoked || !now.Before(v.until) {
			delete(o.tokens, k)
		}
	}
}
func oauthError(c *app.RequestContext, status int, code string) {
	c.JSON(status, map[string]string{"error": code})
}
func (o *OAuth) trusted(c *app.RequestContext, requireOrigin bool) bool {
	c.Header("Cache-Control", "no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	origins := c.Request.Header.PeekAll("Origin")
	if string(c.Request.Header.Host()) != o.host || len(origins) > 1 || (requireOrigin && len(origins) == 0) || len(origins) == 1 && string(origins[0]) != o.origin {
		oauthError(c, 403, "forbidden")
		return false
	}
	return true
}
func (o *OAuth) Register(h *server.Hertz) {
	if o == nil {
		return
	}
	bind := func(method, path string, fn func(*app.RequestContext)) {
		h.Handle(method, path, func(_ context.Context, c *app.RequestContext) {
			if !o.trusted(c, method == "POST" && path == "/oauth/authorize") {
				return
			}
			// A same-origin consent POST needs a non-opaque Origin.
			c.Header("Referrer-Policy", "same-origin")
			c.Header("X-Frame-Options", "DENY")
			if len(c.Request.Body()) > 8192 || len(c.Request.URI().QueryString()) > 4096 {
				oauthError(c, 400, "invalid_request")
				return
			}
			fn(c)
		})
	}
	bind("GET", "/.well-known/oauth-authorization-server", o.metadata)
	bind("POST", "/oauth/register", o.register)
	bind("GET", "/oauth/authorize", o.consent)
	bind("POST", "/oauth/authorize", o.decide)
	bind("POST", "/oauth/token", o.exchange)
	bind("POST", "/oauth/revoke", o.revoke)
}
func (o *OAuth) metadata(c *app.RequestContext) {
	c.JSON(200, map[string]any{
		"issuer": o.origin, "authorization_endpoint": o.origin + "/oauth/authorize",
		"registration_endpoint": o.origin + "/oauth/register", "token_endpoint": o.origin + "/oauth/token", "revocation_endpoint": o.origin + "/oauth/revoke",
		"response_types_supported": []string{"code"}, "grant_types_supported": []string{"authorization_code", "refresh_token"},
		"token_endpoint_auth_methods_supported": []string{"none"}, "code_challenge_methods_supported": []string{"S256"},
		"scopes_supported": []string{"read", "write"},
	})
}
func (o *OAuth) register(c *app.RequestContext) {
	var req struct {
		Redirects []string `json:"redirect_uris"`
		Grants    []string `json:"grant_types"`
		Responses []string `json:"response_types"`
		Method    string   `json:"token_endpoint_auth_method"`
		Name      string   `json:"client_name"`
	}
	kind, _, _ := mime.ParseMediaType(string(c.Request.Header.ContentType()))
	dec := json.NewDecoder(bytes.NewReader(c.Request.Body()))
	dec.DisallowUnknownFields()
	if kind != "application/json" || !json.Valid(c.Request.Body()) || dec.Decode(&req) != nil || len(req.Redirects) != 1 || req.Redirects[0] != o.callback {
		oauthError(c, 400, "invalid_redirect_uri")
		return
	}
	if req.Method != "none" || len(req.Responses) != 1 || req.Responses[0] != "code" {
		oauthError(c, 400, "invalid_client_metadata")
		return
	}
	for _, v := range req.Grants {
		if v != "authorization_code" && v != "refresh_token" {
			oauthError(c, 400, "invalid_client_metadata")
			return
		}
	}
	c.JSON(201, map[string]any{"client_id": o.client, "redirect_uris": req.Redirects, "grant_types": []string{"authorization_code", "refresh_token"}, "response_types": req.Responses, "token_endpoint_auth_method": "none"})
}
func parameters(c *app.RequestContext) (url.Values, bool) {
	raw := c.Request.URI().QueryString()
	if c.IsPost() {
		kind, _, _ := mime.ParseMediaType(string(c.Request.Header.ContentType()))
		if kind != "application/x-www-form-urlencoded" || len(raw) != 0 {
			oauthError(c, 400, "invalid_request")
			return nil, false
		}
		raw = c.Request.Body()
	}
	values, err := url.ParseQuery(string(raw))
	if err != nil {
		oauthError(c, 400, "invalid_request")
		return nil, false
	}
	for _, v := range values {
		if len(v) != 1 {
			oauthError(c, 400, "invalid_request")
			return nil, false
		}
	}
	return values, true
}

var consentPage = template.Must(template.New("oauth").Parse(`<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>授权访问 · Media</title><style>
body{margin:0;background:#f7f6f1;color:#24211e;font:15px/1.65 system-ui}main{max-width:420px;padding:32px;margin:10vh auto;background:white;border:1px solid #dedbd1;border-radius:16px}h1{margin:8px 0;font-size:24px}p,small{color:#635e53;overflow-wrap:anywhere}strong{background:#ffdc82;border-radius:5px;padding:3px 8px}label{display:block;margin:18px 0}input,select,button{box-sizing:border-box;font:inherit;border-radius:8px;border:1px solid #d6d2cc;background:white;padding:8px 12px}input,select{width:100%;margin-top:6px}button{cursor:pointer}button:first-of-type{color:white;background:#24211e;margin-right:8px}
</style></head><body><main><strong>NAP Platform</strong><h1>授权平台使用当前服务</h1>
<p>{{.Service}}</p><p>平台将可以按所选权限使用此凭据对应账号的工具和资源。同一平台用户的多个工作区可共用此次授权。</p>
<form method="post" action="/oauth/authorize">
<input type="hidden" name="ticket" value="{{.Ticket}}">
<label>本服务的访问令牌<input type="password" name="token" autocomplete="off" required maxlength="512"></label>
<label>授予权限<select name="access"><option value="read">只读</option>{{if not .ReadOnly}}<option value="write">读写（包括修改和执行）</option>{{end}}</select></label>
<p>授权后返回 {{.Callback}}</p>
<button name="decision" value="allow">同意授权</button><button name="decision" value="deny" formnovalidate>拒绝</button>
</form></main></body></html>`))

func (o *OAuth) consent(c *app.RequestContext) {
	v, ok := parameters(c)
	if !ok {
		return
	}
	pkce := v.Get("code_challenge")
	raw, err := base64.RawURLEncoding.Strict().DecodeString(pkce)
	scope := v.Get("scope")
	if v.Get("client_id") != o.client || v.Get("redirect_uri") != o.callback || v.Get("response_type") != "code" ||
		v.Get("code_challenge_method") != "S256" || err != nil || len(raw) != 32 || len(pkce) != 43 || v.Get("state") == "" ||
		(scope != "" && scope != "read" && scope != "read write") || v.Get("resource") != "" && v.Get("resource") != o.origin+"/mcp" {
		oauthError(c, 400, "invalid_request")
		return
	}
	ticket, cookie := rand.Text(), rand.Text()
	o.mu.Lock()
	now := o.now()
	o.sweep(now)
	if len(o.tickets) >= maxOAuthEntries {
		o.mu.Unlock()
		oauthError(c, 503, "temporarily_unavailable")
		return
	}
	o.tickets[fingerprint(ticket)] = challenge{state: v.Get("state"), pkce: pkce, cookie: fingerprint(cookie), readOnly: scope == "read", until: now.Add(5 * time.Minute)}
	o.mu.Unlock()
	var page bytes.Buffer
	if err = consentPage.Execute(&page, map[string]any{"Service": o.origin, "Ticket": ticket, "ReadOnly": scope == "read", "Callback": o.callback}); err != nil {
		oauthError(c, 500, "server_error")
		return
	}
	c.SetCookie(o.cookie, cookie, 300, "/oauth/authorize", "", protocol.CookieSameSiteStrictMode, strings.HasPrefix(o.origin, "https://"), true)
	c.Header("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; frame-ancestors 'none'; form-action 'self' "+o.callback)
	c.Data(200, "text/html; charset=utf-8", page.Bytes())
}
func (o *OAuth) decide(c *app.RequestContext) {
	v, ok := parameters(c)
	if !ok {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	now := o.now()
	key := fingerprint(v.Get("ticket"))
	t, ok := o.tickets[key]
	if !ok || !now.Before(t.until) || t.cookie != fingerprint(string(c.Cookie(o.cookie))) {
		oauthError(c, 403, "access_denied")
		return
	}
	delete(o.tickets, key)
	q := url.Values{"state": {t.state}}
	switch v.Get("decision") {
	case "deny":
		q.Set("error", "access_denied")
	case "allow":
		p, ok := o.credentials[sha256.Sum256([]byte(v.Get("token")))]
		requested := v.Get("access")
		if !ok || p.role == "worker" || (requested != "read" && requested != "write") || requested == "write" && (p.readOnly || t.readOnly) {
			oauthError(c, 403, "access_denied")
			return
		}
		if len(o.codes) >= maxOAuthEntries {
			oauthError(c, 503, "temporarily_unavailable")
			return
		}
		p.readOnly = requested == "read"
		code := rand.Text()
		o.codes[fingerprint(code)] = authorization{principal: p, pkce: t.pkce, until: now.Add(time.Minute)}
		q.Set("code", code)
	default:
		oauthError(c, 400, "invalid_request")
		return
	}
	c.Redirect(303, []byte(o.callback+"?"+q.Encode()))
}

func (o *OAuth) clientForm(c *app.RequestContext) (url.Values, bool) {
	v, ok := parameters(c)
	if !ok {
		return nil, false
	}
	if v.Get("client_id") != o.client || v.Has("client_secret") || len(c.Request.Header.PeekAll("Authorization")) != 0 {
		oauthError(c, 400, "invalid_client")
		return nil, false
	}
	return v, true
}
func (o *OAuth) exchange(c *app.RequestContext) {
	v, ok := o.clientForm(c)
	if !ok {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	now := o.now()
	o.sweep(now)
	if len(o.tokens)+2 > maxOAuthEntries {
		oauthError(c, 503, "temporarily_unavailable")
		return
	}
	var g *grant
	if v.Has("scope") || v.Has("resource") && v.Get("resource") != o.origin+"/mcp" {
		oauthError(c, 400, "invalid_scope")
		return
	}
	switch v.Get("grant_type") {
	case "authorization_code":
		key := fingerprint(v.Get("code"))
		a, ok := o.codes[key]
		delete(o.codes, key)
		verifier := v.Get("code_verifier")
		if !ok || v.Get("redirect_uri") != o.callback || !verifierPattern.MatchString(verifier) || fingerprint(verifier) != a.pkce {
			oauthError(c, 400, "invalid_grant")
			return
		}
		g = &grant{principal: a.principal, until: now.Add(24 * time.Hour)}
	case "refresh_token":
		key := fingerprint(v.Get("refresh_token"))
		g = o.tokens[key]
		if g == nil || !strings.HasPrefix(v.Get("refresh_token"), "refresh_") {
			oauthError(c, 400, "invalid_grant")
			return
		}
		if g.refresh != key {
			// Reuse of an already rotated refresh token invalidates its family.
			g.revoked = true
			oauthError(c, 400, "invalid_grant")
			return
		}
		delete(o.tokens, g.access)
	default:
		oauthError(c, 400, "unsupported_grant_type")
		return
	}
	access, refresh := "access_"+rand.Text(), "refresh_"+rand.Text()
	g.access = fingerprint(access)
	g.refresh = fingerprint(refresh)
	g.expires = now.Add(15 * time.Minute)
	if g.expires.After(g.until) {
		g.expires = g.until
	}
	o.tokens[g.access] = g
	o.tokens[g.refresh] = g
	scope := "read write"
	if g.principal.readOnly {
		scope = "read"
	}
	c.JSON(200, map[string]any{"access_token": access, "refresh_token": refresh, "token_type": "Bearer", "expires_in": int(g.expires.Sub(now).Seconds()), "scope": scope})
}
func (o *OAuth) revoke(c *app.RequestContext) {
	v, ok := o.clientForm(c)
	if !ok {
		return
	}
	if v.Get("token") == "" {
		oauthError(c, 400, "invalid_request")
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if g := o.tokens[fingerprint(v.Get("token"))]; g != nil {
		g.revoked = true
	}
	c.Status(200)
}
