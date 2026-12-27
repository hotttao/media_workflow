package draft

import (
	"context"

	domain "media_agent/workflow/biz/domain/draft"
	service "media_agent/workflow/biz/service/draft"
	"media_agent/workflow/biz/shared/catalog"
)

type publishInput struct {
	WorkflowID string `json:"workflow_id"`
	Revision   int64  `json:"expected_revision"`
}
type retireInput struct {
	VersionID string `json:"version_id"`
	Confirm   bool   `json:"confirm"`
}
type releaseInput struct {
	VersionID string `json:"version_id"`
}
type historyInput struct {
	WorkflowID string `json:"workflow_id,omitempty"`
	After      string `json:"after,omitempty"`
	Limit      *int   `json:"limit,omitempty"`
}

func ReleaseTools(repo domain.Library) []catalog.Tool {
	p := service.Publisher{Repo: repo}
	return append(libraryTools(repo),
		catalog.Define("publish_workflow", "Freeze a saved revision for new jobs. Every node needs definition_id, capability and binding. Returns immutable version_id and digest. Older published versions stay active until retired.", true,
			func(ctx context.Context, owner string, in publishInput) (domain.Release, error) {
				out, err := p.Publish(ctx, owner, in.WorkflowID, in.Revision)
				return out, failure(err)
			}),
		catalog.Define("retire_workflow", "With explicit confirm=true, disable new jobs for one version_id. Keeps the plan and execution history.", true,
			func(ctx context.Context, owner string, in retireInput) (domain.Release, error) {
				out, err := p.Retire(ctx, owner, in.VersionID, in.Confirm)
				return out, failure(err)
			}),
		catalog.Define("get_workflow_release", "Read a published or retired version_id including the frozen plan, field descriptors, ordered steps and digest.", false,
			func(ctx context.Context, owner string, in releaseInput) (domain.Release, error) {
				out, err := p.Get(ctx, owner, in.VersionID)
				return out, failure(err)
			}),
		catalog.Define("list_workflow_releases", "Read release summaries including retired history. Filter by workflow_id or omit for all. Pass next_after as after. Limit 1–100, default 20.", false,
			func(ctx context.Context, owner string, in historyInput) (service.History, error) {
				limit := 20
				if in.Limit != nil {
					limit = *in.Limit
				}
				out, err := p.History(ctx, owner, in.WorkflowID, in.After, limit)
				return out, failure(err)
			}),
	)
}
