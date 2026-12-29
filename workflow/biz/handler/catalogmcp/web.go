package catalogmcp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"

	"media_agent/workflow/biz/shared/catalog"
)

type webAPI struct {
	Access
	executor Executor
	ops      map[string]operation
	sessions *webSessions // nil in proxy-only deployments
}

// RegisterWeb is independent of /mcp. A server-side proxy can use Bearer
// credentials even when no standalone UI bundle is installed.
func RegisterWeb(h *server.Hertz, dist string, access Access, executor Executor, tools []catalog.Tool) error {
	api := &webAPI{Access: access, executor: executor, ops: make(map[string]operation)}
	for _, tool := range tools {
		if _, ok := api.ops[tool.Name]; ok || tool.Name == "" {
			return errors.New("invalid or duplicate web tool")
		}
		op, err := build(tool)
		if err != nil {
			return err
		}
		api.ops[tool.Name] = op
	}
	if dist != "" {
		index, err := readSiteFile(dist, "index.html")
		if err != nil {
			return err
		}
		api.sessions = newWebSessions()
		h.GET("/", func(_ context.Context, c *app.RequestContext) {
			if _, ok := webOrigin(c, false); !ok {
				return
			}
			c.Header("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; media-src 'self' data:; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
			c.Header("Referrer-Policy", "same-origin")
			c.Data(200, "text/html; charset=utf-8", index)
		})
		h.GET("/assets/*file", func(_ context.Context, c *app.RequestContext) {
			if _, ok := webOrigin(c, false); !ok {
				return
			}
			file := strings.TrimPrefix(c.Param("file"), "/")
			if !fs.ValidPath(file) || strings.Contains(file, "\\") {
				c.Status(404)
				return
			}
			raw, err := readSiteFile(dist, "assets/"+file)
			if err != nil {
				c.Status(404)
				return
			}
			kind := mime.TypeByExtension(path.Ext(file))
			if kind == "" {
				kind = "application/octet-stream"
			}
			c.Data(200, kind, raw)
		})
	}
	h.Any("/api/session", api.session)
	h.Any("/api/catalog", api.catalog)
	return nil
}

func readSiteFile(dist, name string) ([]byte, error) {
	f, err := os.OpenInRoot(dist, name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fs.ErrInvalid
	}
	return io.ReadAll(f)
}

func webError(c *app.RequestContext, status int, code string) {
	c.JSON(status, catalog.Failure{Code: code})
}

// Check the actual loopback authority, never X-Forwarded-Host. A cookie
// cannot authorize a mutation without the browser's matching Origin.
func webOrigin(c *app.RequestContext, required bool) (string, bool) {
	c.Header("Cache-Control", "no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	host := strings.ToLower(string(c.Request.Header.Host()))
	name, port, err := net.SplitHostPort(host)
	if err != nil {
		name, port = host, "80"
		if name == "[::1]" {
			name = "::1"
		}
	}
	n, portErr := strconv.ParseUint(port, 10, 16)
	ip, ipErr := netip.ParseAddr(name)
	loopback := name == "localhost" || (ipErr == nil && ip.IsLoopback() && ip.Zone() == "")
	origins := c.Request.Header.PeekAll("Origin")
	if !loopback || portErr != nil || n == 0 || len(origins) > 1 ||
		(required && len(origins) == 0) || (len(origins) == 1 && string(origins[0]) != "http://"+host) {
		webError(c, 403, "forbidden")
		return "", false
	}
	return webCookiePrefix + strconv.Itoa(int(n)), true
}

func webJSON(c *app.RequestContext, limit int) bool {
	if len(c.Request.Body()) > limit {
		webError(c, 413, "request_too_large")
		return false
	}
	media, _, err := mime.ParseMediaType(string(c.Request.Header.ContentType()))
	if err != nil || media != "application/json" {
		webError(c, 415, "json_required")
		return false
	}
	return true
}

func (a *webAPI) authenticate(ctx context.Context, c *app.RequestContext, write bool) (principal, bool) {
	header := http.Header{}
	for _, v := range c.Request.Header.PeekAll("Authorization") {
		header.Add("Authorization", string(v))
	}
	bearer := len(header.Values("Authorization")) != 0
	var key string
	var ok bool
	if bearer && a.infra != nil {
		c.Header("Cache-Control", "no-store")
		c.Header("X-Content-Type-Options", "nosniff")
		if len(c.Request.Header.PeekAll("Origin")) != 0 {
			webError(c, 403, "forbidden")
			return principal{}, false
		}
		ok = true
	} else if bearer && a.OAuth != nil && string(c.Request.Header.Host()) == a.OAuth.host {
		ok = a.OAuth.trusted(c, false)
	} else {
		key, ok = webOrigin(c, false)
	}
	if !ok {
		return principal{}, false
	}
	var p principal
	switch {
	case bearer:
		p, ok = a.caller(ctx, header, string(c.Method()), string(c.Request.Header.RequestURI()))
		if p.role == "worker" {
			ok = false
		}
	case a.sessions != nil:
		p, ok = a.sessions.lookup(c.Cookie(key), false)
		if ok && write && len(c.Request.Header.PeekAll("Origin")) != 1 {
			webError(c, 403, "forbidden")
			return principal{}, false
		}
	default:
		ok = false
	}
	if !ok {
		webError(c, 401, "unauthorized")
	}
	return p, ok
}

func (a *webAPI) catalog(ctx context.Context, c *app.RequestContext) {
	if !c.IsPost() {
		webError(c, 405, "method_not_allowed")
		return
	}
	p, ok := a.authenticate(ctx, c, true)
	if !ok || !webJSON(c, 2<<20) {
		return
	}
	var fields map[string]json.RawMessage
	var name string
	if json.Unmarshal(c.Request.Body(), &fields) != nil || json.Unmarshal(fields["name"], &name) != nil || name == "" {
		webError(c, 400, "invalid_input")
		return
	}
	op, ok := a.ops[name]
	if !ok {
		webError(c, 404, "unknown_tool")
		return
	}
	if !p.permits(op.tool.Name, op.tool.Write) {
		webError(c, 403, "forbidden")
		return
	}
	// App grants may approve replacements and creation independently.
	// Only the standalone and Infra Web editors use Save for both.
	if p.grant != nil && p.grant.Source == "app" && name == "save_workflow_draft" {
		var target struct {
			WorkflowID       *string `json:"workflow_id"`
			ExpectedRevision *int64  `json:"expected_revision"`
		}
		if json.Unmarshal(fields["input"], &target) != nil || target.WorkflowID == nil ||
			*target.WorkflowID == "" || target.ExpectedRevision == nil || *target.ExpectedRevision < 1 {
			webError(c, 403, "forbidden")
			return
		}
	}
	delete(fields, "name")
	item, err := json.Marshal(fields)
	if err != nil {
		webError(c, 400, "invalid_input")
		return
	}

	// Reuse MCP item validation, the same executor and safe error mapping.
	// RawMessage preserves numeric precision and the result's original shape.
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	actor := caller{principal: p, executor: a.executor}
	raw, err := actor.process(ctx, op, []json.RawMessage{item})
	var response struct {
		Content struct {
			Results []json.RawMessage `json:"results"`
		} `json:"structuredContent"`
	}
	if err != nil || json.Unmarshal(raw, &response) != nil || len(response.Content.Results) != 1 {
		webError(c, 500, "internal_error")
		return
	}
	c.Data(200, "application/json", response.Content.Results[0])
}
