package draft

import (
	"context"
	"errors"

	domain "media_agent/workflow/biz/domain/draft"
	service "media_agent/workflow/biz/service/draft"
	"media_agent/workflow/biz/shared/catalog"
)

type saveInput struct {
	WorkflowID       *string       `json:"workflow_id,omitempty"`
	ExpectedRevision *int64        `json:"expected_revision,omitempty"`
	Name             string        `json:"name"`
	Nodes            []domain.Node `json:"nodes"`
}

// This shape intentionally has no target ID, revision or owner. Supplying
// any of them, including JSON null, is invalid on the create-only path.
type createInput struct {
	Name  string        `json:"name"`
	Nodes []domain.Node `json:"nodes"`
}

type draftRef struct {
	Kind     string `json:"kind"`
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
}

type created struct {
	WorkflowID string   `json:"workflow_id"`
	Name       string   `json:"name"`
	Revision   int64    `json:"revision"`
	Ref        draftRef `json:"ref"`
}

type listInput struct {
	After string `json:"after,omitempty"`
	Limit *int   `json:"limit,omitempty"`
}

type summary struct {
	WorkflowID string `json:"workflow_id"`
	Name       string `json:"name"`
	Revision   int64  `json:"revision"`
}

type page struct {
	Items     []summary `json:"items"`
	NextAfter string    `json:"next_after,omitempty"`
}

type getInput struct {
	WorkflowID string `json:"workflow_id"`
}

type deleteInput struct {
	WorkflowID       string `json:"workflow_id"`
	ExpectedRevision int64  `json:"expected_revision"`
	Confirm          bool   `json:"confirm"`
}

type view struct {
	WorkflowID string        `json:"workflow_id"`
	Name       string        `json:"name"`
	Revision   int64         `json:"revision"`
	Nodes      []domain.Node `json:"nodes"`
}

type deleted struct {
	WorkflowID string `json:"workflow_id"`
	Deleted    bool   `json:"deleted"`
}

func Tools(repo domain.Repository) []catalog.Tool {
	s := service.Service{Repo: repo}
	return []catalog.Tool{
		catalog.Define("save_workflow_draft",
			"Create or fully replace a draft. Omit workflow_id and expected_revision to create. Supply both to update. inputs declares field dependencies (usage input, condition, template, recipe, output or constraint); [] path means whole message. Set definition_id for the image, capability and binding to publish. Optional links=[{port:image,source:nodeKey,output:image}] reads an upstream image. Omit links for job input. See list_workflow_capabilities. Returns each saved graph with its revision, or a per-item error. Never publishes or runs jobs.",
			true, func(ctx context.Context, owner string, in saveInput) (view, error) {
				return present(s.Save(ctx, owner, in.command()))
			}),
		catalog.Define("create_workflow_draft",
			"Create a new editable workflow draft only when requested. Supply name and nodes (each node requires a key and inputs, which can be []). Never include an ID or revision. Use a unique request_key per intent, reuse it for identical retries. Duplicate keys reject the entire batch. Returns workflow_id, name, revision and ref for reopening the draft. Does not update, publish or run a workflow.",
			true, func(ctx context.Context, owner string, in createInput) (created, error) {
				d, err := s.Save(ctx, owner, service.SaveCommand{Name: in.Name, Nodes: in.Nodes})
				if err != nil {
					return created{}, failure(err)
				}
				return created{
					WorkflowID: d.WorkflowID, Name: d.Name, Revision: d.Revision,
					Ref: draftRef{Kind: "workflow.draft", ID: d.WorkflowID, Revision: d.Revision},
				}, nil
			}),
		catalog.Define("list_workflow_drafts",
			"Read draft IDs, names and revisions in ascending UUID order. Pass next_after as after for another page. Limit defaults to 20 and accepts 1–100. Does not load or modify the graph.",
			false, func(ctx context.Context, owner string, in listInput) (page, error) {
				limit := 20
				if in.Limit != nil {
					limit = *in.Limit
				}
				result, err := s.List(ctx, owner, in.After, limit)
				if err != nil {
					return page{}, failure(err)
				}
				out := page{Items: make([]summary, len(result.Items)), NextAfter: result.NextAfter}
				for i, d := range result.Items {
					out.Items[i] = summary(d)
				}
				return out, nil
			}),
		catalog.Define("get_workflow_draft",
			"Read a current draft without changes. Returns each graph and revision for editing, or not_found if inaccessible.",
			false, func(ctx context.Context, owner string, in getInput) (view, error) {
				return present(s.Get(ctx, owner, in.WorkflowID))
			}),
		catalog.Define("delete_workflow_draft",
			"Permanently delete a draft and its draft references. Requires explicit confirm=true and the current revision. Returns deleted or an error per item. Publishing or executable references block deletion.",
			true, func(ctx context.Context, owner string, in deleteInput) (deleted, error) {
				if err := s.Delete(ctx, owner, in.WorkflowID, in.ExpectedRevision, in.Confirm); err != nil {
					return deleted{}, failure(err)
				}
				return deleted{WorkflowID: in.WorkflowID, Deleted: true}, nil
			}),
	}
}

func (in saveInput) command() service.SaveCommand {
	return service.SaveCommand{WorkflowID: in.WorkflowID, ExpectedRevision: in.ExpectedRevision, Name: in.Name, Nodes: in.Nodes}
}

func present(d domain.Draft, err error) (view, error) {
	if err != nil {
		return view{}, failure(err)
	}
	return view{WorkflowID: d.WorkflowID, Name: d.Name, Revision: d.Revision, Nodes: d.Nodes}, nil
}

func failure(err error) error {
	switch {
	case errors.Is(err, domain.ErrKeyTaken):
		return catalog.Fail("already_registered", nil)
	case errors.Is(err, domain.ErrRecipeInactive):
		return catalog.Fail("recipe_retired", nil)
	case errors.Is(err, domain.ErrUnavailable):
		return catalog.Fail("capability_unavailable", nil)
	case errors.Is(err, domain.ErrUnbound):
		return catalog.Fail("unbound_node", nil)
	case errors.Is(err, domain.ErrInvalid):
		return catalog.Fail("invalid_input", nil)
	case errors.Is(err, domain.ErrConflict):
		return catalog.Fail("revision_conflict", nil)
	case errors.Is(err, domain.ErrNotFound):
		return catalog.Fail("not_found", nil)
	case errors.Is(err, domain.ErrInUse):
		return catalog.Fail("workflow_in_use", nil)
	default:
		return err
	}
}
