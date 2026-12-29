// Package infragrant authenticates a short-lived service credential issued
// directly to media-workflow. Workflow keeps authorization for each tool.
package infragrant

import (
	"context"
	"errors"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const audience = "service:media-workflow"

var (
	errInvalid    = errors.New("invalid Infra service credential")
	operationName = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,127}$`)
)

type Claims struct {
	jwt.RegisteredClaims
	Purpose        string   `json:"purpose"`
	Source         string   `json:"source"`
	Actor          string   `json:"actor"`
	WorkspaceID    string   `json:"workspace_id"`
	SessionID      string   `json:"session_id"`
	ManagedAgent   string   `json:"managed_agent"`
	ClientID       string   `json:"client_id"`
	Method         string   `json:"method"`
	Path           string   `json:"path"`
	Operations     []string `json:"operations"`
	PolicyRevision string   `json:"policy_revision"`
	CorrelationID  string   `json:"correlation_id"`
}

type Verifier struct {
	issuer string
	keys   keySet
}

func New(issuer, jwksURL string) (*Verifier, error) {
	if !trustedURL(issuer) || !trustedURL(jwksURL) {
		return nil, errors.New("set both CATALOG_INFRA_ISSUER and CATALOG_INFRA_JWKS_URL to trusted HTTPS URLs or loopback HTTP test URLs")
	}
	return &Verifier{issuer: issuer, keys: keySet{endpoint: jwksURL}}, nil
}

func trustedURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Opaque != "" || u.RawPath != "" || strings.ContainsAny(raw, "?#\\ \r\n\t") || strings.HasSuffix(u.Host, ":") || raw != u.String() {
		return false
	}
	if u.Port() != "" {
		n, err := strconv.ParseUint(u.Port(), 10, 16)
		if err != nil || n == 0 {
			return false
		}
	}
	return u.Scheme == "https" || u.Scheme == "http" && (u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback())
}

func identifier(v string) bool {
	return len(v) > 0 && len(v) <= 128 && strings.IndexFunc(v, func(r rune) bool { return r < 33 || r > 126 }) == -1
}

func (c *Claims) matches(method, path string) bool {
	if c.ManagedAgent != "" && (c.Source != "agent" || !identifier(c.ManagedAgent)) {
		return false
	}
	if c.Method != method || c.Path != path || c.Purpose != "service" || len(c.Audience) != 1 || c.Audience[0] != audience ||
		!identifier(c.Subject) || !identifier(c.ID) || !identifier(c.CorrelationID) || !identifier(c.PolicyRevision) ||
		c.IssuedAt == nil || c.ExpiresAt == nil || !c.ExpiresAt.After(c.IssuedAt.Time) || c.ExpiresAt.Sub(c.IssuedAt.Time) > time.Minute ||
		len(c.Operations) == 0 || len(c.Operations) > 256 {
		return false
	}
	for _, name := range c.Operations {
		if !operationName.MatchString(name) {
			return false
		}
	}
	switch c.Source {
	case "agent":
		return c.Actor == "agent_gateway" && method == "POST" && path == "/mcp" && identifier(c.WorkspaceID) &&
			(c.SessionID == "" || identifier(c.SessionID)) && c.ClientID == ""
	case "panel":
		return c.Actor == "control_plane" && identifier(c.WorkspaceID) && c.SessionID == "" && c.ClientID == "" &&
			(method == "GET" && path == "/api/session" || method == "POST" && path == "/api/catalog")
	case "app":
		return c.Actor == "control_plane" && method == "POST" && path == "/api/catalog" && c.SessionID == "" &&
			c.WorkspaceID == "" && identifier(c.ClientID)
	}
	return false
}

func (v *Verifier) Verify(ctx context.Context, raw, method, path string) (*Claims, error) {
	if len(raw) > 16<<10 || strings.ContainsAny(raw, " \r\n\t") {
		return nil, errInvalid
	}
	claims := new(Claims)
	token, err := jwt.ParseWithClaims(raw, claims, func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		// Rejection only: never let an unverified header choose a JWKS URL.
		if !identifier(kid) || t.Header["crit"] != nil || claims.Issuer != v.issuer || !claims.matches(method, path) {
			return nil, errInvalid
		}
		return v.keys.lookup(ctx, kid)
	}, jwt.WithValidMethods([]string{"ES256"}), jwt.WithStrictDecoding(), jwt.WithIssuer(v.issuer),
		jwt.WithAudience(audience), jwt.WithExpirationRequired(), jwt.WithIssuedAt())
	if err != nil || !token.Valid {
		return nil, errInvalid
	}
	return claims, nil
}
