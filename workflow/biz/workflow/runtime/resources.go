// Package runtime coordinates resource admission, leased execution and provenance.
package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"github.com/google/uuid"
	d "media_agent/workflow/biz/domain/runtime"
	"media_agent/workflow/biz/shared/catalog"
	"strings"
	"time"
)

type Service struct{ Repo d.Repository }

func valid(id string) bool { v, err := uuid.Parse(id); return err == nil && v.String() == id }
func id() string           { return uuid.Must(uuid.NewV7()).String() }
func label(s string) bool {
	return len(s) <= 256 && strings.TrimSpace(s) != "" && !strings.ContainsAny(s, "\x00\r\n")
}

type Import struct {
	Definition string `json:"definition_id"`
	Content    string `json:"content_base64"`
	Name       string `json:"name,omitempty"`
}

func decode(s string) ([]byte, error) {
	if len(s) > base64.StdEncoding.EncodedLen(maxImage) {
		return nil, d.TooLarge
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(s)
	if err != nil {
		return nil, d.BadImage
	}
	return raw, nil
}
func (s Service) Import(ctx context.Context, o string, i Import) (d.Resource, error) {
	if !valid(i.Definition) || i.Name != "" && !label(i.Name) {
		return d.Resource{}, d.Invalid
	}
	if err := s.Repo.Definition(ctx, o, i.Definition); err != nil {
		return d.Resource{}, err
	}
	raw, err := decode(i.Content)
	if err != nil {
		return d.Resource{}, err
	}
	if i.Name == "" {
		i.Name = "image"
	}
	return s.store(ctx, o, d.Resource{Name: i.Name, Definition: i.Definition}, raw)
}
func (s Service) store(ctx context.Context, o string, r d.Resource, data []byte) (d.Resource, error) {
	img, format, err := readImage(data)
	if err != nil {
		return d.Resource{}, err
	}
	if r.EvidenceKind == d.UserSelection && format != "jpeg" && format != "png" {
		return d.Resource{}, d.BadImage
	}
	r.ID = id()
	r.Width = img.Bounds().Dx()
	r.Height = img.Bounds().Dy()
	r.Size = len(data)
	r.Created = time.Now().UTC()
	r.Mime = "image/" + format
	r.Hash = fmt.Sprintf("%x", sha256.Sum256(data))
	return r, s.Repo.Insert(ctx, o, r, data)
}

type Read struct {
	Lease   *LeaseKey `json:"lease,omitempty"`
	ID      string    `json:"resource_id"`
	Content bool      `json:"include_content,omitempty"`
}

func (s Service) Get(ctx context.Context, o string, i Read) (d.Resource, error) {
	if !valid(i.ID) {
		return d.Resource{}, d.Invalid
	}
	if catalog.Queue(ctx) != "" {
		if i.Lease == nil {
			return d.Resource{}, d.Missing
		}
		e, err := s.active(ctx, o, *i.Lease, false)
		if err != nil {
			return d.Resource{}, err
		}
		_, step := e.Current()
		for _, id := range step.Inputs {
			if id == i.ID {
				return s.Repo.Resource(ctx, o, i.ID, i.Content)
			}
		}
		return d.Resource{}, d.Missing
	}
	return s.Repo.Resource(ctx, o, i.ID, i.Content)
}

type Reference struct {
	ID        string `json:"resource_id"`
	Reference string `json:"reference"`
}

func (s Service) Retain(ctx context.Context, o string, i Reference) (d.Resource, error) {
	if !valid(i.ID) || !label(i.Reference) {
		return d.Resource{}, d.Invalid
	}
	r, err := s.Repo.Resource(ctx, o, i.ID, false)
	if err != nil {
		return r, err
	}
	return r, s.Repo.Retain(ctx, o, i.ID, i.Reference)
}
func (s Service) Release(ctx context.Context, o string, i Reference) (map[string]bool, error) {
	if !valid(i.ID) || !label(i.Reference) {
		return nil, d.Invalid
	}
	return map[string]bool{"released": true}, s.Repo.Unretain(ctx, o, i.ID, i.Reference)
}

type ResourceFilter struct {
	Definition string `json:"definition_id,omitempty"`
	Limit      *int   `json:"limit,omitempty"`
	After      string `json:"after,omitempty"`
}
type Page[T any] struct {
	Items []T    `json:"items"`
	Next  string `json:"next_after,omitempty"`
}

func limit(count *int, filter, after string) int {
	n := 20
	if count != nil {
		n = *count
	}
	if n < 1 || n > 100 || filter != "" && !valid(filter) || after != "" && !valid(after) {
		return 0
	}
	return n
}
func (s Service) Resources(ctx context.Context, o string, i ResourceFilter) (Page[d.Resource], error) {
	var out Page[d.Resource]
	n := limit(i.Limit, i.Definition, i.After)
	if n == 0 {
		return out, d.Invalid
	}
	items, err := s.Repo.Resources(ctx, o, i.Definition, i.After, n+1)
	if len(items) > n {
		out.Next = items[n-1].ID
		items = items[:n]
	}
	out.Items = items
	return out, err
}

type Trace struct {
	ID        string `json:"resource_id"`
	Direction string `json:"direction,omitempty"`
	Depth     *int   `json:"depth,omitempty"`
}
type Lineage struct {
	Resources []d.Resource `json:"resources"`
	Edges     []d.Edge     `json:"edges"`
	Truncated bool         `json:"truncated"`
}

func (s Service) Trace(ctx context.Context, o string, i Trace) (Lineage, error) {
	out := Lineage{Edges: []d.Edge{}}
	depth := 8
	if i.Depth != nil {
		depth = *i.Depth
	}
	if depth < 1 || depth > 32 || !valid(i.ID) {
		return out, d.Invalid
	}
	directions := []bool{true, false}
	switch i.Direction {
	case "both", "":
	case "upstream":
		directions = []bool{true}
	case "downstream":
		directions = []bool{false}
	default:
		return out, d.Invalid
	}
	root, err := s.Repo.Resource(ctx, o, i.ID, false)
	if err != nil {
		return out, err
	}
	out.Resources = []d.Resource{root}
	// Separate traversals avoid leaking sibling branches through a shared ancestor.
	for _, up := range directions {
		seen := map[string]bool{i.ID: true}
		ids := []string{i.ID}
		for level := 0; level <= depth && len(ids) > 0; level++ {
			room := 128 - len(out.Edges)
			if level == depth {
				room = 0
			}
			edges, err := s.Repo.Edges(ctx, o, ids, up, room+1)
			if err != nil {
				return out, err
			}
			if len(edges) > room {
				out.Truncated = true
				edges = edges[:room]
			}
			out.Edges = append(out.Edges, edges...)
			ids = nil
			for _, e := range edges {
				next := e.Output
				if up {
					next = e.Input
				}
				if seen[next] {
					continue
				}
				seen[next] = true
				ids = append(ids, next)
				res, err := s.Repo.Resource(ctx, o, next, false)
				if err != nil {
					return out, err
				}
				out.Resources = append(out.Resources, res)
			}
		}
	}
	return out, nil
}
