package catalogmcp

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"

	"media_agent/workflow/biz/shared/catalog"
)

const (
	editorToken = "a-local-editor-token-long-enough-for-tests"
	viewerToken = "a-local-viewer-token-long-enough-for-tests"
	address     = "127.0.0.1:18093"
	loginBody   = `{"token":"` + editorToken + `"}`
	editBody    = `{"name":"edit","input":{"value":9007199254740993},"request_key":"save-1"}`
)

type webExecutor struct {
	calls      int
	owner, key string
}

func (e *webExecutor) Run(ctx context.Context, t catalog.Tool, owner, key string, raw json.RawMessage) (json.RawMessage, error) {
	e.calls++
	e.owner, e.key = owner, key
	if t.Name == "inspect" {
		return nil, catalog.Fail("conflict", map[string]string{"reason": "changed"})
	}
	return raw, nil
}

func testWeb(t *testing.T, site bool) (*server.Hertz, *webExecutor) {
	t.Helper()
	creds := auth{
		sha256.Sum256([]byte(editorToken)): {owner: "alpha"},
		sha256.Sum256([]byte(viewerToken)): {owner: "beta", readOnly: true},
	}
	var dist string
	if site {
		root := t.TempDir()
		dist = filepath.Join(root, "dist")
		assets := filepath.Join(dist, "assets")
		if err := os.MkdirAll(assets, 0700); err != nil {
			t.Fatal(err)
		}
		for file, content := range map[string]string{"dist/index.html": "<main>Catalog</main>", "dist/assets/index.js": "export {}", "private": "hidden"} {
			if err := os.WriteFile(filepath.Join(root, file), []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Symlink(filepath.Join(root, "private"), filepath.Join(assets, "escape.js")); err != nil {
			t.Fatal(err)
		}
	}
	h := server.New()
	e := new(webExecutor)
	type sample struct {
		Value int64 `json:"value"`
	}
	run := func(_ context.Context, _ string, in sample) (sample, error) { return in, nil }
	tools := []catalog.Tool{catalog.Define("inspect", "read", false, run), catalog.Define("edit", "save", true, run)}
	if err := RegisterWeb(h, dist, Access{credentials: creds}, e, tools); err != nil {
		t.Fatal(err)
	}
	return h, e
}

func requestWeb(t *testing.T, h *server.Hertz, status int, method, url, body string, headers ...ut.Header) *ut.ResponseRecorder {
	t.Helper()
	var payload *ut.Body
	if body != "" {
		payload = &ut.Body{Body: strings.NewReader(body), Len: len(body)}
	}
	headers = append(headers, ut.Header{Key: "Host", Value: address})
	r := ut.PerformRequest(h.Engine, method, url, payload, headers...)
	if r.Code != status {
		t.Fatalf("%s %s got %d, want %d: %s", method, url, r.Code, status, r.Body)
	}
	return r
}

var (
	jsonType = ut.Header{Key: "Content-Type", Value: "application/json; charset=utf-8"}
	origin   = ut.Header{Key: "Origin", Value: "http://" + address}
	editor   = ut.Header{Key: "Authorization", Value: "Bearer " + editorToken}
	viewer   = ut.Header{Key: "Authorization", Value: "Bearer " + viewerToken}
)

func TestSessionLimitsDeviceAndJobControls(t *testing.T) {
	for _, tc := range []struct {
		p             principal
		admin, cancel bool
	}{
		{principal{role: "standalone"}, true, true},
		{principal{role: "agent"}, false, true},
		{principal{readOnly: true}, false, false},
	} {
		c := app.NewContext(0)
		api := webAPI{ops: make(map[string]operation)}
		for _, name := range []string{"publish_workflow_capability", "retire_workflow_capability", "resume_job", "cancel_job"} {
			api.ops[name] = operation{tool: catalog.Tool{Name: name, Write: true}}
		}
		api.sessionInfo(c, tc.p)
		var body map[string]any
		if err := json.Unmarshal(c.Response.Body(), &body); err != nil {
			t.Fatal(err)
		}
		if body["can_publish_capability"] != tc.admin || body["can_retire_capability"] != tc.admin || body["can_resume_job"] != tc.admin || body["can_cancel_job"] != tc.cancel {
			t.Fatal("unexpected action visibility", body)
		}
	}
}

func TestWebProxyOnly(t *testing.T) {
	h, e := testWeb(t, false)
	requestWeb(t, h, 404, "GET", "/", "")
	requestWeb(t, h, 405, "POST", "/api/session", loginBody, jsonType, origin)
	requestWeb(t, h, 405, "GET", "/api/catalog", "", editor)
	requestWeb(t, h, 401, "GET", "/api/session", "")
	requestWeb(t, h, 401, "GET", "/api/session", "", editor, viewer)
	session := requestWeb(t, h, 200, "GET", "/api/session", "", viewer)
	if !strings.Contains(session.Body.String(), `"owner":"beta"`) || !strings.Contains(session.Body.String(), `"read_only":true`) || len(session.Header().Peek("Set-Cookie")) != 0 {
		t.Fatal("proxy identity or cookie isolation")
	}
	requestWeb(t, h, 401, "POST", "/api/catalog", editBody, jsonType)
	requestWeb(t, h, 403, "POST", "/api/catalog", editBody, jsonType, viewer)
	requestWeb(t, h, 404, "POST", "/api/catalog", `{"name":"unknown","input":{}}`, jsonType, editor)
	requestWeb(t, h, 413, "POST", "/api/catalog", strings.Repeat("x", 2<<20+1), jsonType, editor)
	requestWeb(t, h, 415, "POST", "/api/catalog", editBody, editor)
	requestWeb(t, h, 400, "POST", "/api/catalog", `{"name":0}`, jsonType, editor)
	for _, body := range []string{`{"name":"edit","input":{"value":3}}`, `{"name":"inspect","input":{"value":3},"owner":"forged"}`} {
		r := requestWeb(t, h, 200, "POST", "/api/catalog", body, jsonType, editor)
		if r.Body.String() != `{"code":"invalid_input"}` {
			t.Fatal(r.Body)
		}
	}
	if e.calls != 0 {
		t.Fatalf("denied request reached executor %d times", e.calls)
	}
	r := requestWeb(t, h, 200, "POST", "/api/catalog", editBody, jsonType, editor)
	if r.Body.String() != `{"data":{"value":9007199254740993}}` || e.owner != "alpha" || e.key != "save-1" {
		t.Fatal(r.Body, e)
	}
	r = requestWeb(t, h, 200, "POST", "/api/catalog", `{"name":"inspect","input":{"value":1}}`, jsonType, viewer)
	if r.Body.String() != `{"code":"conflict","details":{"reason":"changed"}}` || e.owner != "beta" || e.key != "" {
		t.Fatal(r.Body, e)
	}
}

func TestWebBrowserSessions(t *testing.T) {
	h, e := testWeb(t, true)
	requestWeb(t, h, 200, "GET", "/", "")
	requestWeb(t, h, 200, "GET", "/assets/index.js", "")
	requestWeb(t, h, 404, "GET", "/assets/escape.js", "")
	requestWeb(t, h, 403, "POST", "/api/session", loginBody, jsonType)
	requestWeb(t, h, 401, "POST", "/api/session", `{"token":"bad"}`, jsonType, origin)
	requestWeb(t, h, 413, "POST", "/api/session", strings.Repeat("x", 4097), jsonType, origin)
	login := requestWeb(t, h, 200, "POST", "/api/session", loginBody, jsonType, origin)
	if strings.Contains(login.Body.String(), editorToken) {
		t.Fatal("credential exposed")
	}
	raw := string(login.Header().Peek("Set-Cookie"))
	cookie, err := http.ParseSetCookie(raw)
	if err != nil || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.Path != "/api" || cookie.MaxAge != 900 || cookie.Name != webCookiePrefix+"18093" || cookie.Value == "" || strings.Contains(raw, editorToken) {
		t.Fatalf("bad session cookie (%v)", err)
	}
	header := ut.Header{Key: "Cookie", Value: cookie.Name + "=" + cookie.Value}
	r := requestWeb(t, h, 200, "GET", "/api/session", "", header)
	if !strings.Contains(r.Body.String(), `"owner":"alpha"`) {
		t.Fatal(r.Body)
	}
	requestWeb(t, h, 401, "GET", "/api/session", "", header, ut.Header{Key: "Authorization", Value: "Bearer invalid"})
	requestWeb(t, h, 403, "POST", "/api/catalog", editBody, header, jsonType)
	requestWeb(t, h, 403, "DELETE", "/api/session", "", header)
	for _, bad := range []string{"null", "http://evil.invalid", "http://" + address + "/", "http://127.0.0.1:18094"} {
		requestWeb(t, h, 403, "POST", "/api/catalog", editBody, header, jsonType, ut.Header{Key: "Origin", Value: bad})
	}
	requestWeb(t, h, 403, "POST", "/api/catalog", editBody, editor, jsonType, origin, origin)
	if e.calls != 0 {
		t.Fatal("origin check bypassed")
	}
	requestWeb(t, h, 200, "POST", "/api/catalog", editBody, header, jsonType, origin)
	other, _ := testWeb(t, true)
	requestWeb(t, other, 401, "GET", "/api/session", "", header)
	for host, status := range map[string]int{"127.0.0.1:18094": 401, "evil.invalid:18093": 403, "192.168.0.1": 403} {
		res := ut.PerformRequest(h.Engine, "GET", "/api/session", nil, header, ut.Header{Key: "Host", Value: host})
		if res.Code != status {
			t.Fatalf("host %s: got %d", host, res.Code)
		}
	}
	requestWeb(t, h, 204, "DELETE", "/api/session", "", header, origin)
	requestWeb(t, h, 401, "GET", "/api/session", "", header)
}

func TestWebReadOnlyBrowser(t *testing.T) {
	h, e := testWeb(t, true)
	login := requestWeb(t, h, 200, "POST", "/api/session", `{"token":"`+viewerToken+`"}`, jsonType, origin)
	cookie, err := http.ParseSetCookie(string(login.Header().Peek("Set-Cookie")))
	if err != nil {
		t.Fatal(err)
	}
	header := ut.Header{Key: "Cookie", Value: cookie.Name + "=" + cookie.Value}
	requestWeb(t, h, 403, "POST", "/api/catalog", editBody, header, jsonType, origin)
	requestWeb(t, h, 200, "POST", "/api/catalog", `{"name":"inspect","input":{"value":1}}`, header, jsonType, origin)
	if e.calls != 1 || e.owner != "beta" {
		t.Fatal("browser identity or read-only bypass")
	}
}

func TestWebExpiryAndRotation(t *testing.T) {
	s := newWebSessions()
	now := time.Now()
	s.now = func() time.Time { return now }
	old, _ := s.login(nil, principal{owner: "a"})
	id, ok := s.login([]byte(old), principal{owner: "b"})
	if !ok || old == id {
		t.Fatal("failed to rotate")
	}
	if _, ok := s.lookup([]byte(old), false); ok {
		t.Fatal("old session still active")
	}
	now = now.Add(sessionLifetime)
	if _, ok := s.lookup([]byte(id), false); ok {
		t.Fatal("expired session accepted")
	}
}
