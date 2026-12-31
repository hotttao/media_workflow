package draft

import (
	"context"

	domain "media_agent/workflow/biz/domain/draft"
	service "media_agent/workflow/biz/service/draft"
	"media_agent/workflow/biz/shared/catalog"
)

type filter struct {
	DefinitionID string `json:"definition_id,omitempty"`
	Query        string `json:"query,omitempty"`
	After        string `json:"after,omitempty"`
	Limit        *int   `json:"limit,omitempty"`
}

func (f filter) command() domain.Filter {
	limit := 20
	if f.Limit != nil {
		limit = *f.Limit
	}
	return domain.Filter{DefinitionID: f.DefinitionID, Query: f.Query, After: f.After, Limit: limit}
}

type capabilityInput struct {
	InteractiveImage bool     `json:"interactive_image,omitempty"`
	AutomaticImage   bool     `json:"automatic_image,omitempty"`
	VideoDefinition  string   `json:"video_definition_id,omitempty"`
	Key              string   `json:"key"`
	DefinitionID     string   `json:"definition_id"`
	Binding          string   `json:"binding"`
	Ports            []string `json:"ports"`
}
type withdrawCapability struct {
	Key     string `json:"key"`
	Confirm bool   `json:"confirm"`
}
type registerRecipe struct {
	VersionID string `json:"version_id"`
	Name      string `json:"name"`
}
type recipeCopy struct {
	RecipeID string `json:"recipe_id"`
	Name     string `json:"name,omitempty"`
}
type withdrawRecipe struct {
	RecipeID string `json:"recipe_id"`
	Confirm  bool   `json:"confirm"`
}
type recipeFilter struct {
	DefinitionID   string `json:"definition_id,omitempty"`
	Query          string `json:"query,omitempty"`
	After          string `json:"after,omitempty"`
	Limit          *int   `json:"limit,omitempty"`
	IncludeRetired bool   `json:"include_retired,omitempty"`
}
type retired struct {
	Retired bool `json:"retired"`
}

func libraryTools(repo domain.Library) []catalog.Tool {
	s := service.Library{Repo: repo}
	return []catalog.Tool{
		catalog.Define("list_workflow_capabilities", "Discover capabilities for invoke_workflow_capability. For output video pass inputs.images (2-8 PNG/JPEG IDs in order) and inputs.prompt. For interactive_image=true or automatic_image=true use a required prompt and 0-4 ordered JPEG/PNG IDs in inputs.images. Interactive images require a person to select the result. Automatic images are delivered by the worker. For other image outputs supply inputs.images in declared port order. Lists built-in operations and authorized device signatures by query or definition_id. Local crop size 1–4096, rotate angle 90, 180 or 270. Page by key with after and limit 1–100.", false,
			func(ctx context.Context, owner string, in filter) (service.Capabilities, error) {
				out, err := s.Capabilities(ctx, owner, in.command())
				return out, failure(err)
			}),
		catalog.Define("publish_workflow_capability", "Declare one private device signature with a new key, pull:device binding, registered definition_id and 1–32 unique input ports. A root uses [image]. Output defaults to image of the same type. For direct video generation supply video_definition_id and ports [images]. For a direct image set exactly one of interactive_image=true (human selection) or automatic_image=true (worker delivery), use ports [images] and omit video_definition_id. The same definition_id applies to references and output. Does not start a worker.", true,
			func(ctx context.Context, owner string, in capabilityInput) (domain.Capability, error) {
				out, err := s.AddCapability(ctx, owner, domain.Capability{Key: in.Key, Binding: in.Binding, DefinitionID: in.DefinitionID, Ports: in.Ports, VideoDefinition: in.VideoDefinition, InteractiveImage: in.InteractiveImage, AutomaticImage: in.AutomaticImage})
				return out, failure(err)
			}),
		catalog.Define("retire_workflow_capability", "Retire an external signature after retiring its active release dependencies. Requires confirm=true. Keys cannot be reused.", true,
			func(ctx context.Context, owner string, in withdrawCapability) (retired, error) {
				err := s.RetireCapability(ctx, owner, in.Key, in.Confirm)
				return retired{Retired: err == nil}, failure(err)
			}),
		catalog.Define("register_workflow_recipe", "Name a reusable graph from one active version_id. Validates the full graph, fields and device signatures. One active recipe per release. Does not execute it.", true,
			func(ctx context.Context, owner string, in registerRecipe) (domain.Recipe, error) {
				out, err := s.Register(ctx, owner, in.VersionID, in.Name)
				return out, failure(err)
			}),
		catalog.Define("list_workflow_recipes", "Search reusable graphs by name substring query and image definition_id. Retired recipes or sources are excluded unless include_retired. Read snapshots via get_workflow_release. Page by after and limit 1–100.", false,
			func(ctx context.Context, owner string, in recipeFilter) (service.Recipes, error) {
				f := filter{DefinitionID: in.DefinitionID, Query: in.Query, After: in.After, Limit: in.Limit}.command()
				f.IncludeRetired = in.IncludeRetired
				out, err := s.Recipes(ctx, owner, f)
				return out, failure(err)
			}),
		catalog.Define("create_draft_from_recipe", "Copy an authorized active recipe into a new independent draft. Optional name overrides the recipe name. Checks the source release, type, fields and bound device signatures. Never publishes or starts jobs.", true,
			func(ctx context.Context, owner string, in recipeCopy) (view, error) {
				return present(s.Reuse(ctx, owner, in.RecipeID, in.Name))
			}),
		catalog.Define("retire_workflow_recipe", "Disable new copies of a recipe with confirm=true. Keeps the underlying published version and independent copies intact.", true,
			func(ctx context.Context, owner string, in withdrawRecipe) (retired, error) {
				err := s.Retire(ctx, owner, in.RecipeID, in.Confirm)
				return retired{Retired: err == nil}, failure(err)
			}),
	}
}
