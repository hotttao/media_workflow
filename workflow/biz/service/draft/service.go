// Package draft edits one graph inside the catalog's owner-locked transaction.
package draft

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"

	domain "media_agent/workflow/biz/domain/draft"
	"media_agent/workflow/biz/policy/definition"
)

type Service struct{ Repo domain.Repository }

type SaveCommand struct {
	WorkflowID       *string
	ExpectedRevision *int64
	Name             string
	Nodes            []domain.Node
}

func (s Service) Save(ctx context.Context, owner string, cmd SaveCommand) (domain.Draft, error) {
	next := domain.Draft{Name: strings.TrimSpace(cmd.Name), Nodes: cmd.Nodes}
	if err := next.Validate(); err != nil {
		return domain.Draft{}, err
	}
	switch {
	case cmd.WorkflowID == nil && cmd.ExpectedRevision == nil:
		id, err := uuid.NewRandom()
		if err != nil {
			return domain.Draft{}, err
		}
		next.WorkflowID, next.Revision = id.String(), 1
	case cmd.WorkflowID != nil && cmd.ExpectedRevision != nil:
		current, err := s.current(ctx, owner, *cmd.WorkflowID, *cmd.ExpectedRevision)
		if err != nil {
			return domain.Draft{}, err
		}
		next.WorkflowID, next.Revision = current.WorkflowID, current.Revision+1
	default:
		return domain.Draft{}, domain.ErrInvalid
	}

	if err := s.validateReferences(ctx, owner, next.Nodes, nil); err != nil {
		return domain.Draft{}, err
	}
	if err := s.Repo.Save(ctx, owner, next); err != nil {
		return domain.Draft{}, err
	}
	return next, nil
}

// Parse each distinct descriptor only once and discard it before the next one.
func (s Service) validateReferences(ctx context.Context, owner string, nodes []domain.Node, snapshot map[string]domain.Descriptor) error {
	byID := make(map[string][][]int32)
	var ids []string
	for _, node := range nodes {
		refs := node.Inputs
		if node.DefinitionID != "" {
			refs = append(refs[:len(refs):len(refs)], domain.Input{DefinitionID: node.DefinitionID, Path: []int32{}})
		}
		for _, input := range refs {
			id := strings.ToLower(input.DefinitionID)
			if _, ok := byID[id]; !ok {
				ids = append(ids, id)
			}
			byID[id] = append(byID[id], input.Path)
		}
	}
	size := 0
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return err
		}
		root, raw, err := s.Repo.Definition(ctx, owner, id)
		if err != nil {
			return err
		}
		if snapshot != nil {
			size += len(raw)
			if size > 2<<20 {
				return domain.ErrInvalid
			}
			snapshot[id] = domain.Descriptor{Root: root, Bytes: raw}
		}
		schema, err := definition.Parse(raw, root)
		if err != nil {
			return fmt.Errorf("parse stored definition: %w", err)
		}
		for _, path := range byID[id] {
			if err := schema.ValidatePath(path); err != nil {
				return domain.ErrInvalid
			}
		}
	}
	return nil
}

func (s Service) Get(ctx context.Context, owner, id string) (domain.Draft, error) {
	if !domain.ValidID(id) {
		return domain.Draft{}, domain.ErrInvalid
	}
	return s.Repo.Get(ctx, owner, id)
}

func (s Service) current(ctx context.Context, owner, id string, revision int64) (domain.Draft, error) {
	if revision < 1 {
		return domain.Draft{}, domain.ErrInvalid
	}
	current, err := s.Get(ctx, owner, id)
	if err != nil {
		return domain.Draft{}, err
	}
	if current.Revision != revision {
		return domain.Draft{}, domain.ErrConflict
	}
	return current, nil
}

func (s Service) Delete(ctx context.Context, owner, id string, revision int64, confirm bool) error {
	if !confirm {
		return domain.ErrInvalid
	}
	if _, err := s.current(ctx, owner, id, revision); err != nil {
		return err
	}
	active, err := s.Repo.HasPublication(ctx, owner, id)
	if err != nil {
		return err
	}
	if active {
		return domain.ErrInUse
	}
	return s.Repo.Delete(ctx, owner, id, revision)
}

type Page struct {
	Items     []domain.Summary
	NextAfter string
}

func (s Service) List(ctx context.Context, owner, after string, limit int) (Page, error) {
	if (after != "" && !domain.ValidID(after)) || limit < 1 || limit > 100 {
		return Page{}, domain.ErrInvalid
	}
	items, err := s.Repo.List(ctx, owner, after, limit+1)
	if err != nil {
		return Page{}, err
	}
	if len(items) > limit {
		return Page{Items: items[:limit], NextAfter: items[limit-1].WorkflowID}, nil
	}
	return Page{Items: items}, nil
}
