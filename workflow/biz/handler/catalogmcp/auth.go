package catalogmcp

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
)

type principal struct {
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

func (a auth) caller(h http.Header, servers ...*OAuth) (principal, bool) {
	headers := h.Values("Authorization")
	if len(headers) != 1 {
		return principal{}, false
	}
	scheme, token, ok := strings.Cut(headers[0], " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return principal{}, false
	}
	p, ok := a[sha256.Sum256([]byte(token))]
	if !ok && len(servers) == 1 {
		return servers[0].bearer(token)
	}
	return p, ok
}

var validQueue = regexp.MustCompile(`^pull:[A-Za-z0-9][A-Za-z0-9_.-]{0,95}$`)

// Legacy credentials retain their original administrative access. New
// credentials can be restricted to one role at discovery and invocation.
func (p principal) permits(name string, write bool) bool {
	if write && p.readOnly {
		return false
	}
	switch p.role {
	case "":
		return true
	case "agent":
		switch name {
		case "list_workflow_capabilities", "invoke_workflow_capability", "get_job", "cancel_job", "get_resource", "trace_resource", "import_resource", "list_resources", "list_definitions":
			return true
		}
	case "worker":
		switch name {
		case "claim_job_step", "renew_job_step", "stage_job_video_part", "complete_job_step", "get_resource", "pause_job_step":
			return true
		}
	}
	return false
}
