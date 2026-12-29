package infragrant

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"time"
)

type keySet struct {
	endpoint   string
	mu         sync.Mutex
	keys       map[string]*ecdsa.PublicKey
	expires    time.Time
	retryAfter time.Time
}

// A newly rotated kid can refresh an unexpired set. Throttle misses so
// arbitrary selectors cannot turn every request into a network call.
func (s *keySet) lookup(ctx context.Context, kid string) (*ecdsa.PublicKey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if key := s.keys[kid]; key != nil && now.Before(s.expires) {
		return key, nil
	}
	if now.Before(s.retryAfter) || ctx.Err() != nil {
		return nil, errInvalid
	}
	keys, err := s.fetch(ctx)
	if err != nil || keys[kid] == nil {
		s.retryAfter = time.Now().Add(time.Second)
	}
	if err != nil {
		return nil, errInvalid
	}
	s.keys, s.expires = keys, now.Add(time.Minute)
	if keys[kid] == nil {
		return nil, errInvalid
	}
	return keys[kid], nil
}

var keyClient = &http.Client{
	Timeout:       3 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func (s *keySet) fetch(ctx context.Context) (map[string]*ecdsa.PublicKey, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.endpoint, nil)
	if err != nil {
		return nil, errInvalid
	}
	resp, err := keyClient.Do(req)
	if err != nil {
		return nil, errInvalid
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errInvalid
	}
	var doc struct {
		Keys []struct {
			KeyType   string `json:"kty"`
			Curve     string `json:"crv"`
			KeyID     string `json:"kid"`
			Algorithm string `json:"alg"`
			Use       string `json:"use"`
			X         string `json:"x"`
			Y         string `json:"y"`
		} `json:"keys"`
	}
	const limit = 64 << 10
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(raw) > limit || json.Unmarshal(raw, &doc) != nil || len(doc.Keys) > 64 {
		return nil, errInvalid
	}
	keys := make(map[string]*ecdsa.PublicKey)
	for _, k := range doc.Keys {
		if k.KeyType != "EC" || k.Curve != "P-256" || k.Algorithm != "ES256" || k.Use != "sig" {
			continue
		}
		if !identifier(k.KeyID) || keys[k.KeyID] != nil {
			return nil, errInvalid
		}
		point := []byte{4}
		for _, v := range []string{k.X, k.Y} {
			data, err := base64.RawURLEncoding.Strict().DecodeString(v)
			if err != nil || len(data) != 32 {
				return nil, errInvalid
			}
			point = append(point, data...)
		}
		pub, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), point)
		if err != nil {
			return nil, errInvalid
		}
		keys[k.KeyID] = pub
	}
	return keys, nil
}
