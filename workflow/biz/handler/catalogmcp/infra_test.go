package catalogmcp

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/golang-jwt/jwt/v5"

	"media_agent/workflow/biz/shared/catalog"
)

const (
	testIssuer = "https://infra.test"
	testWorker = "test-worker-token-isolated-to-pull-binding"
)

type credentialFixture struct {
	t      *testing.T
	key    *ecdsa.PrivateKey
	kid    string
	access Access
	keys   atomic.Value
	reads  atomic.Int32
}

func (f *credentialFixture) rotate(kid string) {
	f.t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		f.t.Fatal(err)
	}
	f.key = key
	enc := base64.RawURLEncoding.EncodeToString
	jwk := map[string]string{"kid": kid, "kty": "EC", "alg": "ES256", "use": "sig", "crv": "P-256",
		"x": enc(key.X.FillBytes(make([]byte, 32))), "y": enc(key.Y.FillBytes(make([]byte, 32)))}
	doc, err := json.Marshal(map[string]any{"keys": []any{jwk}})
	if err != nil {
		f.t.Fatal(err)
	}
	f.keys.Store(doc)
}

func newFixture(t *testing.T) *credentialFixture {
	t.Helper()
	f := &credentialFixture{t: t, kid: "key1"}
	f.rotate("key1")
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.reads.Add(1)
		if r.Method != "GET" || r.URL.Path != "/jwks" || r.Header.Get("Authorization") != "" {
			http.Error(w, "bad request", 400)
			return
		}
		_, _ = w.Write(f.keys.Load().([]byte))
	}))
	t.Cleanup(s.Close)
	access, err := LoadAccess(AccessConfig{InfraIssuer: testIssuer, InfraJWKSURL: s.URL + "/jwks", OAuthOrigin: "https://workflow.test", OAuthCallback: "https://infra.test/callback"})
	if err != nil || access.OAuth != nil || len(access.credentials) != 0 {
		t.Fatalf("internal-only configuration failed: %v", err)
	}
	access.credentials = auth{
		sha256.Sum256([]byte(editorToken)): {owner: "standalone"},
		sha256.Sum256([]byte(testWorker)):  {owner: "worker-owner", role: "worker", queue: "pull:test"},
	}
	f.access = access
	return f
}

func (f *credentialFixture) token(source, path string, ops []string, overrides ...jwt.MapClaims) string {
	f.t.Helper()
	now := time.Now().Unix()
	claims := jwt.MapClaims{"iss": testIssuer, "aud": "service:media-workflow", "purpose": "service", "sub": "user-1",
		"source": source, "actor": "control_plane", "method": "POST", "path": path, "operations": ops,
		"jti": "jti", "iat": now, "exp": now + 60, "policy_revision": "1", "correlation_id": "request-id"}
	if path == "/api/session" {
		claims["method"] = "GET"
	}
	if source == "agent" {
		claims["actor"] = "agent_gateway"
		claims["session_id"] = "session-1"
	}
	if source == "app" {
		claims["client_id"] = "test-app"
	} else {
		claims["workspace_id"] = "workspace-1"
	}
	for _, patch := range overrides {
		for k, v := range patch {
			claims[k] = v
		}
	}
	signed := jwt.NewWithClaims(jwt.SigningMethodES256, claims)
	signed.Header["kid"] = f.kid
	raw, err := signed.SignedString(f.key)
	if err != nil {
		f.t.Fatal(err)
	}
	return raw
}

func TestInfraServiceCredential(t *testing.T) {
	f := newFixture(t)
	verify := func(want bool, changes jwt.MapClaims) {
		t.Helper()
		raw := f.token("agent", "/mcp", []string{"get_resource"}, changes)
		_, err := f.access.infra.Verify(t.Context(), raw, "POST", "/mcp")
		if (err == nil) != want {
			t.Fatalf("verification want %v for %v", want, changes)
		}
	}
	verify(true, nil)
	verify(true, jwt.MapClaims{"session_id": nil})
	now := time.Now().Unix()
	for _, patch := range []jwt.MapClaims{
		{"purpose": "caller"}, {"iss": "https://other.test"}, {"sub": ""}, {"actor": "control_plane"}, {"workspace_id": ""},
		{"aud": "service:other"}, {"aud": []string{"service:media-workflow", "other"}}, {"policy_revision": ""}, {"correlation_id": ""},
		{"source": "panel"}, {"source": "machine"}, {"client_id": "app"}, {"operations": []string{"*"}}, {"operations": []string{}},
		{"method": "GET"}, {"path": "/api/catalog"}, {"jti": ""}, {"iat": nil}, {"exp": nil},
		{"iat": now - 80, "exp": now - 20}, {"exp": now + 120}, {"iat": now + 10, "exp": now + 60},
	} {
		verify(false, patch)
	}
	if f.reads.Load() != 1 {
		t.Fatal("expected cached key")
	}
	f.rotate("key2")
	verify(false, nil) // different key, old kid
	f.kid = "key2"
	verify(true, nil)
	if f.reads.Load() != 2 {
		t.Fatal("unknown key was not refreshed")
	}
}

type operationRecorder struct {
	calls          int
	subject, queue string
}

func (e *operationRecorder) Run(ctx context.Context, _ catalog.Tool, owner, _ string, raw json.RawMessage) (json.RawMessage, error) {
	e.calls++
	e.subject, e.queue = owner, catalog.Queue(ctx)
	return raw, nil
}

func fixtureTools() []catalog.Tool {
	type input struct {
		Value int64 `json:"value"`
	}
	type replacement struct {
		WorkflowID       string `json:"workflow_id,omitempty"`
		ExpectedRevision int64  `json:"expected_revision,omitempty"`
		Name             string `json:"name"`
		Nodes            []int  `json:"nodes"`
	}
	run := func(_ context.Context, _ string, v input) (input, error) { return v, nil }
	return []catalog.Tool{
		catalog.Define("get_resource", "read resource", false, run),
		catalog.Define("list_workflow_drafts", "list drafts", false, run),
		catalog.Define("edit", "save draft", true, run),
		catalog.Define("create_workflow_draft", "create draft", true, run),
		catalog.Define("save_workflow_draft", "replace draft", true, func(_ context.Context, _ string, v replacement) (replacement, error) { return v, nil }),
		catalog.Define("invoke_workflow_capability", "billable action", true, run),
		catalog.Define("claim_job_step", "device", true, run),
	}
}

func TestInfraWebAccess(t *testing.T) {
	f := newFixture(t)
	h := server.New()
	e := new(operationRecorder)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "index.html"), []byte("standalone"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := RegisterWeb(h, root, f.access, e, fixtureTools()); err != nil {
		t.Fatal(err)
	}
	bearer := func(raw string) ut.Header { return ut.Header{Key: "Authorization", Value: "Bearer " + raw} }
	subjects := map[string]string{"app": "user-1", "panel": "viewer-2"}
	grant := func(source, path string, ops ...string) ut.Header {
		return bearer(f.token(source, path, ops, jwt.MapClaims{"sub": subjects[source]}))
	}
	const session = "/api/session"
	const catalogPath = "/api/catalog"
	for _, tc := range []struct {
		ops              []string
		readOnly, writes string
	}{
		{[]string{"session.read", "save_workflow_draft"}, "false", `["save_workflow_draft"]`},
		{[]string{"session.read", "save_workflow_draft", "edit", "claim_job_step", "missing", "get_resource"}, "false", `["edit","save_workflow_draft"]`},
		{[]string{"session.read", "claim_job_step", "missing", "get_resource"}, "true", "[]"},
	} {
		got := requestWeb(t, h, 200, "GET", session, "", grant("panel", session, tc.ops...))
		if !strings.Contains(got.Body.String(), `"owner":"viewer-2"`) || !strings.Contains(got.Body.String(), `"read_only":`+tc.readOnly) ||
			!strings.Contains(got.Body.String(), `"write_operations":`+tc.writes) || len(got.Header().Peek("Set-Cookie")) != 0 {
			t.Fatal("wrong session", got.Body)
		}
	}
	requestWeb(t, h, 403, "GET", session, "", grant("panel", session, "edit"))
	requestWeb(t, h, 401, "GET", session, "", grant("app", session, "session.read"))
	requestWeb(t, h, 401, "GET", session+"?target=other", "", grant("panel", session, "session.read"))
	requestWeb(t, h, 401, "GET", session, "", bearer(testWorker))
	requestWeb(t, h, 401, "GET", session, "", editor)
	requestWeb(t, h, 401, "GET", session, "", grant("panel", session, "session.read"), viewer)
	requestWeb(t, h, 401, "POST", catalogPath, editBody, jsonType, grant("panel", session, "session.read", "edit"))
	for _, bad := range []jwt.MapClaims{{"client_id": ""}, {"workspace_id": "forged"}, {"session_id": "forged"}, {"actor": "agent_gateway"}} {
		requestWeb(t, h, 401, "POST", catalogPath, editBody, jsonType, bearer(f.token("app", catalogPath, []string{"edit"}, bad)))
	}
	for _, bad := range []jwt.MapClaims{{"client_id": "forged"}, {"workspace_id": ""}, {"session_id": "forged"}, {"actor": "agent_gateway"}} {
		requestWeb(t, h, 401, "POST", catalogPath, editBody, jsonType, bearer(f.token("panel", catalogPath, []string{"edit"}, bad)))
	}
	// A GET hint cannot authorize a catalog POST, even for the same owner.
	requestWeb(t, h, 403, "POST", catalogPath, editBody, jsonType, grant("panel", catalogPath, "get_resource"))
	requestWeb(t, h, 403, "POST", catalogPath, editBody, jsonType, grant("app", catalogPath, "get_resource"))
	requestWeb(t, h, 401, "POST", catalogPath, editBody, jsonType, bearer(f.token("app", catalogPath, []string{"edit"}, jwt.MapClaims{"managed_agent": "producer"})))
	requestWeb(t, h, 403, "POST", catalogPath, strings.Replace(editBody, "edit", "claim_job_step", 1), jsonType, grant("panel", catalogPath, "claim_job_step"))
	if e.calls != 0 {
		t.Fatal("unauthorized command reached execution")
	}
	for _, source := range []string{"app", "panel"} {
		requestWeb(t, h, 200, "POST", catalogPath, editBody, jsonType, grant(source, catalogPath, "edit"), ut.Header{Key: "X-Workspace-ID", Value: "forged"})
		if e.subject != subjects[source] || e.queue != "" {
			t.Fatal("untrusted subject")
		}
	}
	if e.calls != 2 {
		t.Fatal("web operations not executed")
	}
	requestWeb(t, h, 200, "POST", catalogPath, strings.Replace(editBody, "edit", "create_workflow_draft", 1), jsonType, grant("app", catalogPath, "create_workflow_draft"))
	if e.calls != 3 || e.subject != subjects["app"] {
		t.Fatal("app create did not use the signed subject")
	}
	save := func(source, target string, status int) {
		t.Helper()
		body := `{"name":"save_workflow_draft","request_key":"save","input":{"name":"draft","nodes":[]` + target + `}}`
		requestWeb(t, h, status, "POST", catalogPath, body, jsonType, grant(source, catalogPath, "save_workflow_draft"))
	}
	const id = `,"workflow_id":"16a11183-8659-4162-a418-84d90f3c6c44"`
	const revision = `,"expected_revision":1`
	for _, target := range []string{"", id, revision, id + `,"expected_revision":0`, id + `,"expected_revision":-1`, `,"workflow_id":null,"expected_revision":null`} {
		save("app", target, 403)
	}
	save("app", id+revision, 200)
	if e.calls != 4 || e.subject != subjects["app"] {
		t.Fatal("app save must be update only")
	}
	save("panel", "", 200)
	save("panel", id+revision, 200)
	if e.calls != 6 || e.subject != subjects["panel"] {
		t.Fatal("Infra Web retains its original save semantics")
	}
	requestWeb(t, h, 401, "POST", session, `{"token":"`+testWorker+`"}`, jsonType, origin)
	requestWeb(t, h, 403, "POST", session, loginBody, jsonType, origin, editor)
	login := requestWeb(t, h, 200, "POST", session, loginBody, jsonType, origin)
	cookie := ut.Header{Key: "Cookie", Value: strings.SplitN(string(login.Header().Peek("Set-Cookie")), ";", 2)[0]}
	requestWeb(t, h, 401, "GET", session, "", cookie, bearer("invalid.token.value"))
	requestWeb(t, h, 200, "POST", catalogPath, editBody, jsonType, cookie, origin)
	if e.subject != "standalone" {
		t.Fatal("standalone login no longer isolated")
	}
	requestWeb(t, h, 403, "POST", catalogPath, strings.Replace(editBody, "edit", "claim_job_step", 1), jsonType, cookie, origin)
	requestWeb(t, h, 204, "DELETE", session, "", cookie, origin)
}

func TestInfraMCPAccess(t *testing.T) {
	f := newFixture(t)
	e := new(operationRecorder)
	mcp, err := New("media-workflow", f.access, e, fixtureTools())
	if err != nil {
		t.Fatal(err)
	}
	send := func(token, path, name string, status int) string {
		t.Helper()
		body := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
		if name != "" {
			key := ""
			if name != "get_resource" {
				key = `"request_key":"key",`
			}
			body = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + name + `","arguments":{"items":[{` + key + `"input":{"value":1}}]}}}`
		}
		req := httptest.NewRequest("POST", "http://"+address+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("X-Workspace-ID", "forged")
		res := httptest.NewRecorder()
		mcp.ServeHTTP(res, req)
		if res.Code != status {
			t.Fatalf("MCP got %d want %d: %s", res.Code, status, res.Body)
		}
		return res.Body.String()
	}
	agent := f.token("agent", "/mcp", []string{"get_resource", "edit", "claim_job_step", "invoke_workflow_capability"})
	list := send(agent, "/mcp", "", 200)
	if !strings.Contains(list, `"name":"get_resource"`) {
		t.Fatal(list)
	}
	for _, name := range []string{"list_workflow_drafts", "edit", "claim_job_step", "invoke_workflow_capability"} {
		if strings.Contains(list, name) || !strings.Contains(send(agent, "/mcp", name, 200), `"error"`) {
			t.Fatal("operation escaped discovery or invocation filter", name)
		}
	}
	send(editorToken, "/mcp", "", 401)
	send(agent, "/mcp?target=other", "", 403)
	send(f.token("app", "/mcp", []string{"get_resource"}), "/mcp", "", 401)
	send(f.token("panel", "/mcp", []string{"get_resource"}), "/mcp", "", 401)
	if e.calls != 0 {
		t.Fatal("unauthorized MCP execution")
	}
	send(agent, "/mcp", "get_resource", 200)
	if e.calls != 1 || e.subject != "user-1" || e.queue != "" {
		t.Fatal("agent identity mismatch")
	}
	send(testWorker, "/mcp", "claim_job_step", 200)
	if e.calls != 2 || e.subject != "worker-owner" || e.queue != "pull:test" {
		t.Fatal("worker binding mismatch")
	}
	const create = "create_workflow_draft"
	ops := []string{create, "get_resource", "save_workflow_draft", "edit", "claim_job_step"}
	for _, restricted := range []string{
		f.token("agent", "/mcp", ops),
		f.token("agent", "/mcp", ops, jwt.MapClaims{"managed_agent": "producer", "session_id": nil}),
		f.token("agent", "/mcp", ops[1:], jwt.MapClaims{"managed_agent": "producer"}),
	} {
		if strings.Contains(send(restricted, "/mcp", "", 200), create) || !strings.Contains(send(restricted, "/mcp", create, 200), `"error"`) {
			t.Fatal("requires signed operation, managed role and session")
		}
	}
	managed := f.token("agent", "/mcp", ops, jwt.MapClaims{"managed_agent": "producer"})
	allowed := send(managed, "/mcp", "", 200)
	if !strings.Contains(allowed, create) || !strings.Contains(allowed, "get_resource") {
		t.Fatal(allowed)
	}
	for _, name := range ops[2:] {
		if strings.Contains(allowed, name) || !strings.Contains(send(managed, "/mcp", name, 200), `"error"`) {
			t.Fatal("create-only leaked write operation", name)
		}
	}
	if e.calls != 2 || !strings.Contains(send(managed, "/mcp", create, 200), `"structuredContent"`) || e.calls != 3 || e.subject != "user-1" {
		t.Fatal("managed create did not use signed owner")
	}
}

func TestCreateBatchPreflight(t *testing.T) {
	var create operation
	for _, tool := range fixtureTools() {
		if tool.Name == "create_workflow_draft" {
			var err error
			create, err = build(tool)
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	e := new(operationRecorder)
	c := caller{executor: e}
	rows := []json.RawMessage{
		[]byte(`{"request_key":"a","input":{"value":1}}`),
		[]byte(`{"input":{"value":2}}`),
		[]byte(`{"request_key":"a","input":{"value":3}}`),
	}
	if _, err := c.process(t.Context(), create, rows); err == nil || e.calls != 0 {
		t.Fatal("duplicate request key must fail before any commit")
	}
	rows[2] = []byte(`{"request_key":"b","input":{"value":3}}`)
	data, err := c.process(t.Context(), create, rows)
	if err != nil || e.calls != 2 || !strings.Contains(string(data), `"structuredContent":{"results":[{"data":{"value":1}},{"code":"invalid_input"},{"data":{"value":3}}]}`) {
		t.Fatalf("unexpected partial result: %s, %v", data, err)
	}
}
