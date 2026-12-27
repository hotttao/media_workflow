package draft

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"

	"github.com/google/uuid"

	domain "media_agent/workflow/biz/domain/draft"
)

type Publisher struct{ Repo domain.Releases }

// Local execution has no remote registration step. The plan and its
// executable entry become visible together at transaction commit.
func (p Publisher) Publish(ctx context.Context, owner, id string, revision int64) (domain.Release, error) {
	s := Service{Repo: p.Repo}
	d, err := s.current(ctx, owner, id, revision)
	if err != nil {
		return domain.Release{}, err
	}
	if err := d.Validate(); err != nil {
		return domain.Release{}, err
	}
	nodes, err := d.Order(true)
	if err != nil {
		return domain.Release{}, err
	}
	for i := range nodes {
		nodes[i].DefinitionID = strings.ToLower(nodes[i].DefinitionID)
		// A single Job input feeds every root.
		if len(nodes[i].Links) == 0 && nodes[i].DefinitionID != nodes[0].DefinitionID {
			return domain.Release{}, domain.ErrInvalid
		}
	}
	if err := p.checkCapabilities(ctx, owner, nodes); err != nil {
		return domain.Release{}, err
	}
	plan := &domain.Plan{Compiler: "catalog.image/v1", Nodes: nodes, Definitions: map[string]domain.Descriptor{}}
	if err := s.validateReferences(ctx, owner, nodes, plan.Definitions); err != nil {
		return domain.Release{}, err
	}
	encoded, err := json.Marshal(plan)
	if err != nil {
		return domain.Release{}, err
	}
	digest := sha256.Sum256(encoded)
	version, err := uuid.NewRandom()
	if err != nil {
		return domain.Release{}, err
	}
	return p.Repo.Publish(ctx, owner, domain.Release{
		VersionID: version.String(), WorkflowID: d.WorkflowID, Revision: d.Revision,
		Name: d.Name, Plan: plan, Digest: hex.EncodeToString(digest[:]),
	})
}

func (p Publisher) Retire(ctx context.Context, owner, id string, confirm bool) (domain.Release, error) {
	if !confirm || !domain.ValidID(id) {
		return domain.Release{}, domain.ErrInvalid
	}
	return p.Repo.Retire(ctx, owner, id)
}

func (p Publisher) Get(ctx context.Context, owner, id string) (domain.Release, error) {
	if !domain.ValidID(id) {
		return domain.Release{}, domain.ErrInvalid
	}
	return p.Repo.Release(ctx, owner, id)
}

type History struct {
	Items     []domain.Release `json:"items"`
	NextAfter string           `json:"next_after,omitempty"`
}

func (p Publisher) History(ctx context.Context, owner, id, after string, limit int) (History, error) {
	if (id != "" && !domain.ValidID(id)) || (after != "" && !domain.ValidID(after)) || limit < 1 || limit > 100 {
		return History{}, domain.ErrInvalid
	}
	releases, err := p.Repo.History(ctx, owner, id, after, limit+1)
	if err != nil {
		return History{}, err
	}
	if len(releases) > limit {
		return History{Items: releases[:limit], NextAfter: releases[limit-1].VersionID}, nil
	}
	return History{Items: releases}, nil
}
