package draft

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	domain "media_agent/workflow/biz/domain/draft"
)

type Library struct{ Repo domain.Library }

func (p Publisher) checkCapabilities(ctx context.Context, owner string, nodes []domain.Node) error {
	loaded := map[string]domain.Capability{}
	for _, node := range nodes {
		if domain.IsBuiltin(node.Capability) {
			continue
		}
		c, ok := loaded[node.Capability]
		if !ok {
			var err error
			c, err = p.Repo.Capability(ctx, owner, node.Capability)
			if errors.Is(err, domain.ErrNotFound) {
				return domain.ErrUnavailable
			}
			if err != nil {
				return err
			}
			loaded[c.Key] = c
		}
		if !c.Accepts(node) {
			return domain.ErrUnavailable
		}
	}
	return nil
}

func (l Library) AddCapability(ctx context.Context, owner string, c domain.Capability) (domain.Capability, error) {
	if err := c.Validate(); err != nil {
		return domain.Capability{}, err
	}
	c.DefinitionID = strings.ToLower(c.DefinitionID)
	c.Output = "image"
	if c.VideoDefinition != "" {
		c.VideoDefinition = strings.ToLower(c.VideoDefinition)
		if _, _, err := l.Repo.Definition(ctx, owner, c.VideoDefinition); err != nil {
			return domain.Capability{}, err
		}
		c.Output = "video"
	}
	if _, _, err := l.Repo.Definition(ctx, owner, c.DefinitionID); err != nil {
		return domain.Capability{}, err
	}
	return c.Describe(), l.Repo.AddCapability(ctx, owner, c)
}

func (l Library) RetireCapability(ctx context.Context, owner, key string, confirm bool) error {
	if !confirm || !domain.ValidCapabilityKey(key) {
		return domain.ErrInvalid
	}
	return l.Repo.RetireCapability(ctx, owner, key)
}

func validFilter(f domain.Filter) bool {
	return f.Limit >= 1 && f.Limit <= 100 && (f.DefinitionID == "" || domain.ValidID(f.DefinitionID)) &&
		utf8.RuneCountInString(f.Query) <= 150 && !strings.ContainsRune(f.Query, 0)
}

type Capabilities struct {
	Items     []domain.Capability `json:"items"`
	NextAfter string              `json:"next_after,omitempty"`
	Binding   string              `json:"binding"`
	Input     string              `json:"input"`
	Output    string              `json:"output"`
}

func (l Library) Capabilities(ctx context.Context, owner string, f domain.Filter) (Capabilities, error) {
	if !validFilter(f) || (f.After != "" && !domain.ValidCapabilityKey(f.After) && !domain.IsBuiltin(f.After)) {
		return Capabilities{}, domain.ErrInvalid
	}
	f.Query = strings.ToLower(strings.TrimSpace(f.Query))
	f.Limit++
	extra, err := l.Repo.ListCapabilities(ctx, owner, f)
	if err != nil {
		return Capabilities{}, err
	}
	page := Capabilities{Items: []domain.Capability{}, Binding: "local", Input: "image", Output: "image"}
	for _, c := range domain.Builtins {
		if c.Key > f.After && strings.Contains(c.Key, f.Query) {
			c.Binding, c.Output, c.Ports = "local", "image", []string{"image"}
			page.Items = append(page.Items, c)
		}
	}
	for _, c := range extra {
		page.Items = append(page.Items, c.Describe())
	}
	slices.SortFunc(page.Items, func(a, b domain.Capability) int { return strings.Compare(a.Key, b.Key) })
	if len(page.Items) >= f.Limit {
		page.Items = page.Items[:f.Limit-1]
		page.NextAfter = page.Items[len(page.Items)-1].Key
	}
	return page, nil
}

// A recipe pins an already executable graph, not an editable JSON payload.
// Verify current field paths and device signatures on both registration and
// reuse. Copying materializes the entire graph through the normal draft path.
func (l Library) source(ctx context.Context, owner, id string) (domain.Release, error) {
	p := Publisher{Repo: l.Repo}
	r, err := p.Get(ctx, owner, id)
	if err != nil {
		return domain.Release{}, err
	}
	if r.Status != "published" || r.Plan == nil {
		return domain.Release{}, domain.ErrRecipeInactive
	}
	d := domain.Draft{Name: r.Name, Nodes: r.Plan.Nodes}
	if err := d.Validate(); err != nil {
		return domain.Release{}, err
	}
	if _, err := d.Order(true); err != nil {
		return domain.Release{}, err
	}
	if err := p.checkCapabilities(ctx, owner, d.Nodes); err != nil {
		return domain.Release{}, err
	}
	return r, nil
}

func (l Library) Register(ctx context.Context, owner, id, name string) (domain.Recipe, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 150 || strings.ContainsRune(name, 0) {
		return domain.Recipe{}, domain.ErrInvalid
	}
	r, err := l.source(ctx, owner, id)
	if err != nil {
		return domain.Recipe{}, err
	}
	if err := (Service{Repo: l.Repo}).validateReferences(ctx, owner, r.Plan.Nodes, nil); err != nil {
		return domain.Recipe{}, err
	}
	rid, err := uuid.NewRandom()
	if err != nil {
		return domain.Recipe{}, err
	}
	return l.Repo.AddRecipe(ctx, owner, domain.Recipe{ID: rid.String(), Name: name, VersionID: r.VersionID})
}

func (l Library) Reuse(ctx context.Context, owner, id, name string) (domain.Draft, error) {
	if !domain.ValidID(id) {
		return domain.Draft{}, domain.ErrInvalid
	}
	item, err := l.Repo.Recipe(ctx, owner, id)
	if err != nil {
		return domain.Draft{}, err
	}
	if item.Status != "published" {
		return domain.Draft{}, domain.ErrRecipeInactive
	}
	r, err := l.source(ctx, owner, item.VersionID)
	if err != nil {
		return domain.Draft{}, err
	}
	if name == "" {
		name = item.Name
	}
	return (Service{Repo: l.Repo}).Save(ctx, owner, SaveCommand{Name: name, Nodes: r.Plan.Nodes})
}

func (l Library) Retire(ctx context.Context, owner, id string, confirm bool) error {
	if !confirm || !domain.ValidID(id) {
		return domain.ErrInvalid
	}
	return l.Repo.RetireRecipe(ctx, owner, id)
}

type Recipes struct {
	Items     []domain.Recipe `json:"items"`
	NextAfter string          `json:"next_after,omitempty"`
}

func (l Library) Recipes(ctx context.Context, owner string, f domain.Filter) (Recipes, error) {
	if !validFilter(f) || f.After != "" && !domain.ValidID(f.After) {
		return Recipes{}, domain.ErrInvalid
	}
	f.DefinitionID = strings.ToLower(f.DefinitionID)
	f.Query = strings.ToLower(strings.TrimSpace(f.Query))
	f.Limit++
	items, err := l.Repo.ListRecipes(ctx, owner, f)
	if err != nil {
		return Recipes{}, err
	}
	if len(items) >= f.Limit {
		return Recipes{Items: items[:f.Limit-1], NextAfter: items[f.Limit-2].ID}, nil
	}
	return Recipes{Items: items}, nil
}
