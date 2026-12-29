package catalogmcp

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"

	"media_agent/workflow/biz/shared/catalog"
)

func TestOAuthConfiguration(t *testing.T) {
	o, err := NewOAuth("", "", nil)
	if err != nil || o != nil {
		t.Fatal("OAuth must be opt-in")
	}
	for _, u := range []string{"", "http://external.test", "https://example.test/path", "https://name@issuer.test", "https://issuer.test#part", "https://issuer.test?query", "http://127.0.0.1:65537"} {
		if _, err := NewOAuth(u, "https://app.test/callback", nil); err == nil {
			t.Fatalf("invalid origin accepted %q", u)
		}
	}
	for _, u := range []string{"", "https://app.test", "http://app.test/callback", "https://app.test/callback#fragment"} {
		if _, err := NewOAuth("https://issuer.test", u, nil); err == nil {
			t.Fatalf("invalid callback accepted %q", u)
		}
	}
}

func TestOAuthRoundTrip(t *testing.T) {
	const callback = "https://platform.test/api/mcp-oauth/callback"
	auth := auth{
		sha256.Sum256([]byte(editorToken)): {owner: "alpha"},
		sha256.Sum256([]byte(viewerToken)): {owner: "beta", readOnly: true},
	}
	o, err := NewOAuth("http://"+address, callback, auth)
	if err != nil {
		t.Fatal(err)
	}
	clock := time.Now()
	o.now = func() time.Time { return clock }
	h := server.New()
	o.Register(h)
	e := new(webExecutor)
	type sample struct {
		Value int64 `json:"value"`
	}
	fn := func(_ context.Context, _ string, v sample) (sample, error) { return v, nil }
	tools := []catalog.Tool{catalog.Define("view", "read", false, fn), catalog.Define("edit", "write", true, fn)}
	if err = RegisterWeb(h, "", Access{credentials: auth, OAuth: o}, e, tools); err != nil {
		t.Fatal(err)
	}
	mcp, err := New("local", Access{credentials: auth, OAuth: o}, e, tools)
	if err != nil {
		t.Fatal(err)
	}
	checkMCP := func(token string, expected int, writable bool) {
		t.Helper()
		req := httptest.NewRequest("POST", "http://"+address+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		res := httptest.NewRecorder()
		mcp.ServeHTTP(res, req)
		if res.Code != expected || expected == 200 && (!strings.Contains(res.Body.String(), `"name":"view"`) || strings.Contains(res.Body.String(), `"name":"edit"`) != writable) {
			t.Fatalf("unexpected MCP response %d %s", res.Code, res.Body)
		}
	}
	metadata := requestWeb(t, h, 200, "GET", "/.well-known/oauth-authorization-server", "")
	if !strings.Contains(metadata.Body.String(), o.origin+"/oauth/token") {
		t.Fatal("token metadata missing")
	}
	body := `{"redirect_uris":["` + callback + `"],"grant_types":["authorization_code","refresh_token"],"response_types":["code"],"token_endpoint_auth_method":"none","client_name":"NAP Platform"}`
	requestWeb(t, h, 400, "POST", "/oauth/register", strings.Replace(body, callback, callback+".other", 1), jsonType)
	registered := requestWeb(t, h, 201, "POST", "/oauth/register", body, jsonType)
	if !strings.Contains(registered.Body.String(), o.client) {
		t.Fatal("registration missing client")
	}
	form := ut.Header{Key: "Content-Type", Value: "application/x-www-form-urlencoded"}
	verifier := strings.Repeat("a", 64)
	q := url.Values{"client_id": {o.client}, "redirect_uri": {callback}, "response_type": {"code"}, "state": {"state-1"}, "code_challenge_method": {"S256"}, "code_challenge": {fingerprint(verifier)}}
	requestWeb(t, h, 400, "GET", "/oauth/authorize?"+q.Encode()+"&client_id=alt", "")
	requestWeb(t, h, 400, "GET", "/oauth/authorize?"+strings.Replace(q.Encode(), "S256", "plain", 1), "")
	consent := func(token, access, decision string, expected int) string {
		t.Helper()
		page := requestWeb(t, h, 200, "GET", "/oauth/authorize?"+q.Encode(), "")
		match := regexp.MustCompile(`name="ticket" value="([^"]+)"`).FindStringSubmatch(page.Body.String())
		if len(match) != 2 {
			t.Fatal("missing consent ticket")
		}
		raw, err := http.ParseSetCookie(string(page.Header().Peek("Set-Cookie")))
		if err != nil || !raw.HttpOnly || raw.SameSite != http.SameSiteStrictMode {
			t.Fatal("invalid cookie")
		}
		cookie := ut.Header{Key: "Cookie", Value: raw.Name + "=" + raw.Value}
		input := url.Values{"ticket": {match[1]}, "access": {access}, "token": {token}, "decision": {decision}}.Encode()
		requestWeb(t, h, 403, "POST", "/oauth/authorize", input, form, cookie)
		requestWeb(t, h, 403, "POST", "/oauth/authorize", input, form, origin)
		redirect := requestWeb(t, h, expected, "POST", "/oauth/authorize", input, form, origin, cookie)
		requestWeb(t, h, 403, "POST", "/oauth/authorize", input, form, origin, cookie)
		if expected != 303 {
			return ""
		}
		location := string(redirect.Header().Peek("Location"))
		u, err := url.Parse(location)
		if err != nil || !strings.HasPrefix(location, callback+"?") || u.Query().Get("state") != "state-1" {
			t.Fatal("wrong redirect")
		}
		if decision == "deny" && u.Query().Get("error") != "access_denied" {
			t.Fatal("denial missing")
		}
		return u.Query().Get("code")
	}
	consent("", "read", "deny", 303)
	consent(viewerToken, "write", "allow", 403)
	q.Set("scope", "read")
	consent(editorToken, "write", "allow", 403)
	q.Del("scope")
	type pair struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
	}
	issue := func(values url.Values, status int) pair {
		t.Helper()
		values.Set("client_id", o.client)
		raw := requestWeb(t, h, status, "POST", "/oauth/token", values.Encode(), form)
		var p pair
		if status == 200 && (json.Unmarshal(raw.Body.Bytes(), &p) != nil || p.Access == "" || p.Refresh == "") {
			t.Fatal("invalid token pair")
		}
		return p
	}
	redeem := func(code, key string, status int) pair {
		return issue(url.Values{"grant_type": {"authorization_code"}, "code": {code}, "code_verifier": {key}, "redirect_uri": {callback}}, status)
	}
	renew := func(refresh string, status int) pair {
		return issue(url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}}, status)
	}
	header := func(token string) ut.Header { return ut.Header{Key: "Authorization", Value: "Bearer " + token} }
	redeem(consent(editorToken, "read", "allow", 303), strings.Repeat("z", 64), 400)
	code := consent(editorToken, "read", "allow", 303)
	p := redeem(code, verifier, 200)
	redeem(code, verifier, 400)
	checkMCP(p.Access, 200, false)
	requestWeb(t, h, 403, "POST", "/api/catalog", editBody, jsonType, header(p.Access))
	clock = clock.Add(16 * time.Minute)
	checkMCP(p.Access, 401, false)
	p2 := renew(p.Refresh, 200)
	checkMCP(p2.Access, 200, false)
	renew(p.Refresh, 400)
	checkMCP(p2.Access, 401, false)
	writable := redeem(consent(editorToken, "write", "allow", 303), verifier, 200)
	checkMCP(writable.Access, 200, true)
	requestWeb(t, h, 200, "POST", "/api/catalog", editBody, jsonType, header(writable.Access))
	if e.calls != 1 || e.owner != "alpha" {
		t.Fatal("principal mismatch")
	}
	revoke := url.Values{"client_id": {o.client}, "token": {writable.Access}}.Encode()
	requestWeb(t, h, 200, "POST", "/oauth/revoke", revoke, form)
	checkMCP(writable.Access, 401, false)
	requestWeb(t, h, 401, "GET", "/api/session", "", header(writable.Access))
	renew(writable.Refresh, 400)
	checkMCP(editorToken, 200, true)
}
