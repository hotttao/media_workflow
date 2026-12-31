package draft

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
)

var (
	ErrUnavailable    = errors.New("capability unavailable or incompatible")
	ErrRecipeInactive = errors.New("recipe or source version retired")
	ErrKeyTaken       = errors.New("capability key or release already registered")
)

type Recipe struct {
	ID           string    `json:"recipe_id"`
	Name         string    `json:"name"`
	VersionID    string    `json:"version_id"`
	DefinitionID string    `json:"definition_id"`
	Digest       string    `json:"digest"`
	Status       string    `json:"status"`
	CreatedAt    time.Time `json:"created_at"`
}

type Filter struct {
	DefinitionID, Query, After string
	Limit                      int
	IncludeRetired             bool
}

type Library interface {
	Releases
	AddCapability(context.Context, string, Capability) error
	RetireCapability(ctx context.Context, owner, key string) error
	ListCapabilities(context.Context, string, Filter) ([]Capability, error)
	AddRecipe(context.Context, string, Recipe) (Recipe, error)
	Recipe(ctx context.Context, owner, id string) (Recipe, error)
	RetireRecipe(ctx context.Context, owner, id string) error
	ListRecipes(context.Context, string, Filter) ([]Recipe, error)
}

func IsBuiltin(key string) bool {
	return slices.ContainsFunc(Builtins, func(c Capability) bool { return c.Key == key })
}
func ValidCapabilityKey(key string) bool {
	return namePattern.MatchString(key) && !strings.HasPrefix(key, "builtin.")
}

// ImageConstraints describes a direct image request. Callers
// cannot supply their own limits when publishing a capability.
type ImageConstraints struct {
	MinImages      int  `json:"min_images"`
	MaxImages      int  `json:"max_images"`
	PromptRequired bool `json:"prompt_required"`
	MaxPromptChars int  `json:"max_prompt_chars"`
}

const MaxPromptChars = 7500
const MaxImageReferences = 4

func (c Capability) DirectImage() bool { return c.InteractiveImage || c.AutomaticImage }

func (c Capability) Describe() Capability {
	if c.DirectImage() {
		c.ImageInputs = &ImageConstraints{MaxImages: MaxImageReferences, PromptRequired: true, MaxPromptChars: MaxPromptChars}
	}
	return c
}

func (c Capability) Validate() error {
	device, pull := strings.CutPrefix(c.Binding, "pull:")
	if !ValidCapabilityKey(c.Key) || !ValidID(c.DefinitionID) || !pull || !namePattern.MatchString(device) || len(c.Ports) < 1 || len(c.Ports) > 32 {
		return ErrInvalid
	}
	if c.InteractiveImage && c.AutomaticImage {
		return ErrInvalid
	}
	if c.DirectImage() && (c.VideoDefinition != "" || !slices.Equal(c.Ports, []string{"images"})) {
		return ErrInvalid
	}
	if c.VideoDefinition != "" && (!ValidID(c.VideoDefinition) || strings.EqualFold(c.DefinitionID, c.VideoDefinition) || !slices.Equal(c.Ports, []string{"images"})) {
		return ErrInvalid
	}
	seen := map[string]bool{}
	for _, port := range c.Ports {
		if !validKey(port) || seen[port] {
			return ErrInvalid
		}
		seen[port] = true
	}
	return nil
}

func (c Capability) Accepts(n Node) bool {
	if c.DirectImage() || c.VideoDefinition != "" || c.Key != n.Capability || c.Binding != n.Binding || !strings.EqualFold(c.DefinitionID, n.DefinitionID) {
		return false
	}
	if len(n.Links) == 0 {
		return len(c.Ports) == 1 && c.Ports[0] == "image"
	}
	if len(n.Links) != len(c.Ports) {
		return false
	}
	for _, l := range n.Links {
		if !slices.Contains(c.Ports, l.Port) {
			return false
		}
	}
	return true
}
