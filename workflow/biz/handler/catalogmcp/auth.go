package catalogmcp

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"

	"media_agent/workflow/biz/shared/infragrant"
)

type AccessConfig struct {
	CredentialsFile string
	OAuthOrigin     string
	OAuthCallback   string
	InfraIssuer     string
	InfraJWKSURL    string
}

type Access struct {
	credentials auth
	OAuth       *OAuth
	infra       *infragrant.Verifier
}

// LoadAccess selects exactly one bearer trust model at startup. In Infra mode
// the static map is optional and only serves workers and standalone sign-in.
func LoadAccess(c AccessConfig) (Access, error) {
	var a Access
	var err error
	if c.InfraIssuer != "" || c.InfraJWKSURL != "" {
		if a.infra, err = infragrant.New(c.InfraIssuer, c.InfraJWKSURL); err != nil {
			return Access{}, err
		}
	}
	if c.CredentialsFile != "" || a.infra == nil {
		if a.credentials, err = LoadCredentials(c.CredentialsFile); err != nil {
			return Access{}, err
		}
	}
	if a.infra == nil {
		a.OAuth, err = NewOAuth(c.OAuthOrigin, c.OAuthCallback, a.credentials)
	}
	return a, err
}

type principal struct {
	grant       *infragrant.Claims
	owner       string
	readOnly    bool
	role, queue string
}
type auth map[[32]byte]principal

var errAuth = errors.New("invalid catalog credentials")

// LoadCredentials reads an operator-owned credential map once at startup.
// Only token fingerprints are kept by the running service.
func LoadCredentials(path string) (auth, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, errAuth
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 1<<20 {
		return nil, errAuth
	}
	var rows []struct {
		Token    string `json:"token"`
		Owner    string `json:"owner"`
		ReadOnly *bool  `json:"read_only"`
		Role     string `json:"role,omitempty"`
		Queue    string `json:"binding,omitempty"`
	}
	dec := json.NewDecoder(f)
	dec.DisallowUnknownFields()
	if dec.Decode(&rows) != nil || len(rows) == 0 || dec.Decode(new(any)) != io.EOF {
		return nil, errAuth
	}
	result := auth{}
	for _, r := range rows {
		if len(r.Token) < 32 || len(r.Token) > 512 || strings.ContainsAny(r.Token, " \t\r\n") || r.ReadOnly == nil || strings.TrimSpace(r.Owner) != r.Owner || r.Owner == "" || len(r.Owner) > 128 || strings.ContainsAny(r.Owner, "\x00\n\r") {
			return nil, errAuth
		}
		key := sha256.Sum256([]byte(r.Token))
		if _, duplicate := result[key]; duplicate {
			return nil, errAuth
		}
		if r.Role != "agent" && r.Role != "worker" && r.Role != "" || r.Role == "worker" && (!validQueue.MatchString(r.Queue) || *r.ReadOnly) || r.Role != "worker" && r.Queue != "" {
			return nil, errAuth
		}
		result[key] = principal{owner: r.Owner, readOnly: *r.ReadOnly, role: r.Role, queue: r.Queue}
	}
	return result, nil
}

func (a Access) caller(ctx context.Context, h http.Header, method, path string) (principal, bool) {
	headers := h.Values("Authorization")
	if len(headers) != 1 {
		return principal{}, false
	}
	scheme, token, ok := strings.Cut(headers[0], " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return principal{}, false
	}
	if a.infra != nil {
		// Never retry invalid service credentials as OAuth or local users.
		if path == "/mcp" && method == "POST" && strings.Count(token, ".") != 2 {
			p, found := a.credentials[sha256.Sum256([]byte(token))]
			return p, found && p.role == "worker"
		}
		grant, err := a.infra.Verify(ctx, token, method, path)
		if err != nil {
			return principal{}, false
		}
		return principal{owner: grant.Subject, grant: grant}, true
	}
	if p, ok := a.credentials[sha256.Sum256([]byte(token))]; ok {
		return p, true
	}
	return a.OAuth.bearer(token)
}

func (p principal) audit(ctx context.Context, op string) {
	if g := p.grant; g != nil {
		slog.InfoContext(ctx, "workflow service access", "subject", g.Subject, "actor", g.Actor, "source", g.Source,
			"workspace", g.WorkspaceID, "client", g.ClientID, "managed_agent", g.ManagedAgent,
			"operation", op, "correlation_id", g.CorrelationID, "policy_revision", g.PolicyRevision)
	}
}

var validQueue = regexp.MustCompile(`^pull:[A-Za-z0-9][A-Za-z0-9_.-]{0,95}$`)

func deviceCommand(name string) bool {
	switch name {
	case "claim_job_step", "renew_job_step", "stage_job_video_part", "complete_job_step", "pause_job_step":
		return true
	}
	return false
}

// Both discovery and execution intersect the signed operation list with
// local access rules. Only a separate worker credential carries a queue.
func (p principal) permits(name string, write bool) bool {
	if write && p.readOnly {
		return false
	}
	if p.grant != nil && !slices.Contains(p.grant.Operations, name) {
		return false
	}
	// Infra signs the managed role only after checking current ownership,
	// session and application policy. No other Agent writes are permitted.
	if p.grant != nil && p.grant.Source == "agent" && write {
		return name == "create_workflow_draft" && p.grant.SessionID != "" && p.grant.ManagedAgent != ""
	}
	if (p.grant != nil || p.role == "standalone") && deviceCommand(name) {
		return false
	}
	switch p.role {
	case "", "standalone":
		return true
	case "agent":
		switch name {
		case "list_workflow_capabilities", "invoke_workflow_capability", "get_job", "cancel_job", "get_resource", "trace_resource", "import_resource", "list_resources", "list_definitions":
			return true
		}
	case "worker":
		return deviceCommand(name) || name == "get_resource"
	}
	return false
}
