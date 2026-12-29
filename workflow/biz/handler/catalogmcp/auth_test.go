package catalogmcp

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadCredentials(t *testing.T) {
	path := filepath.Join(t.TempDir(), "credentials")
	token := strings.Repeat("a", 32)
	valid := map[string]any{"owner": "owner-a", "token": token, "read_only": true}
	write := func(contents any) {
		raw, err := json.Marshal(contents)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, bad := range []any{
		[]any{}, []any{valid, valid}, []any{map[string]any{"owner": "a", "token": token}},
		[]any{map[string]any{"owner": "a", "token": "short", "read_only": false}},
		[]any{map[string]any{"owner": "", "token": token, "read_only": true}},
	} {
		write(bad)
		if _, err := LoadCredentials(path); err == nil {
			t.Fatal("accepted invalid credentials")
		}
	}
	write([]any{valid})
	credentials, err := LoadCredentials(path)
	if err != nil {
		t.Fatal(err)
	}
	access := Access{credentials: credentials}
	header := http.Header{"Authorization": {"Bearer " + token}, "X-Workspace-Id": {"forged"}}
	if p, ok := access.caller(t.Context(), header, "POST", "/mcp"); !ok || p.owner != "owner-a" || !p.readOnly {
		t.Fatal("identity was not bound to the token")
	}
	header.Add("Authorization", "Bearer "+token)
	if _, ok := access.caller(t.Context(), header, "POST", "/mcp"); ok {
		t.Fatal("accepted multiple bearer headers")
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadCredentials(path); err == nil {
		t.Fatal("accepted world-readable credentials")
	}
}
