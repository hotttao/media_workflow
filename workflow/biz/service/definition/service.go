// Package definition runs one use case in the catalog item's transaction.
// Mutating operations are serialized per owner by the catalog entry point.
package definition

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	domain "media_agent/workflow/biz/domain/definition"
	policy "media_agent/workflow/biz/policy/definition"
)

var (
	ErrChanged     = errors.New("confirmed workflows changed")
	ErrInvalid     = errors.New("invalid definition input")
	ErrUnsupported = errors.New("unsupported field removal")
	ErrInUse       = errors.New("field is referenced by workflows")
)

type Service struct{ repo domain.Repository }

func New(repo domain.Repository) *Service { return &Service{repo: repo} }

type Register struct {
	Key, RootMessage string
	DescriptorSet    []byte
}

func (s *Service) Register(ctx context.Context, owner string, in Register) (domain.Definition, error) {
	key := strings.TrimSpace(in.Key)
	if key == "" || utf8.RuneCountInString(key) > 128 || strings.ContainsRune(key, 0) {
		return domain.Definition{}, ErrInvalid
	}
	if _, err := policy.Parse(in.DescriptorSet, in.RootMessage); err != nil {
		return domain.Definition{}, ErrInvalid
	}
	next := domain.Definition{Key: key, RootMessage: in.RootMessage}.WithDescriptor(in.DescriptorSet)
	current, err := s.repo.ByKey(ctx, owner, key)
	switch {
	case err == nil:
		if current.Digest != next.Digest {
			return domain.Definition{}, domain.ErrKeyTaken
		}
		return current, nil
	case errors.Is(err, domain.ErrNotFound):
		next.ID = uuid.NewString()
		if err := s.repo.Insert(ctx, owner, next); err != nil {
			return domain.Definition{}, err
		}
		return next, nil
	default:
		return domain.Definition{}, err
	}
}

func validID(id string) bool {
	return len(id) == 36 && uuid.Validate(id) == nil
}

func (s *Service) Get(ctx context.Context, owner, id string) (domain.Definition, error) {
	if !validID(id) {
		return domain.Definition{}, ErrInvalid
	}
	return s.repo.Get(ctx, owner, id)
}

type Page struct {
	Items     []domain.Definition
	NextAfter string
}

func (s *Service) List(ctx context.Context, owner, after string, limit int) (Page, error) {
	if after != "" && !validID(after) || limit < 1 || limit > 100 {
		return Page{}, ErrInvalid
	}
	items, err := s.repo.List(ctx, owner, after, limit+1)
	if err != nil {
		return Page{}, err
	}
	if len(items) > limit {
		return Page{Items: items[:limit], NextAfter: items[limit-1].ID}, nil
	}
	return Page{Items: items}, nil
}

type Impact struct {
	WorkflowID, Name string
	Revision         int64
	ActiveVersions   []string
	Locations        []domain.Reference
}

type Inspection struct {
	DefinitionID, Digest, FieldName, Confirmation string
	Impacts                                       []Impact
}

func (s *Service) Inspect(ctx context.Context, owner, id string, path []int32) (Inspection, error) {
	report, _, err := s.plan(ctx, owner, id, path, "")
	return report, err
}

func (s *Service) Remove(ctx context.Context, owner, id string, path []int32, expectedDigest string) (Inspection, error) {
	if expectedDigest == "" {
		return Inspection{}, ErrInvalid
	}
	report, next, err := s.plan(ctx, owner, id, path, expectedDigest)
	if err != nil {
		return Inspection{}, err
	}
	if len(report.Impacts) > 0 {
		return report, ErrInUse
	}
	if err := s.repo.Update(ctx, owner, expectedDigest, next); err != nil {
		return Inspection{}, err
	}
	report.Digest = next.Digest
	return report, nil
}

// Inspection is advisory. Always recompute the edit and its impacts in the
// write transaction, including references created after the last inspection.
func (s *Service) plan(ctx context.Context, owner, id string, path []int32, expectedDigest string) (Inspection, domain.Definition, error) {
	current, err := s.Get(ctx, owner, id)
	if err != nil {
		return Inspection{}, domain.Definition{}, err
	}
	if expectedDigest != "" && current.Digest != expectedDigest {
		return Inspection{}, domain.Definition{}, domain.ErrRevision
	}
	schema, err := policy.Parse(current.DescriptorSet, current.RootMessage)
	if err != nil {
		return Inspection{}, domain.Definition{}, fmt.Errorf("read stored declaration: %w", err)
	}
	edit, err := schema.PlanRemoval(path)
	if errors.Is(err, policy.ErrUnsupported) {
		return Inspection{}, domain.Definition{}, ErrUnsupported
	}
	if err != nil {
		return Inspection{}, domain.Definition{}, ErrInvalid
	}
	refs, err := s.repo.References(ctx, owner, current.ID)
	if err != nil {
		return Inspection{}, domain.Definition{}, err
	}
	report := Inspection{DefinitionID: current.ID, Digest: current.Digest, FieldName: edit.FieldName}
	byWorkflow := make(map[string]int)
	for _, ref := range refs {
		hit, err := edit.Affects(ref.Path)
		if err != nil {
			return Inspection{}, domain.Definition{}, fmt.Errorf("validate stored field reference: %w", err)
		}
		if !hit {
			continue
		}
		i, seen := byWorkflow[ref.WorkflowID]
		if !seen {
			i = len(report.Impacts)
			byWorkflow[ref.WorkflowID] = i
			report.Impacts = append(report.Impacts, Impact{WorkflowID: ref.WorkflowID, Name: ref.WorkflowName, Revision: ref.Revision, ActiveVersions: ref.ActiveVersions})
		}
		ref.ActiveVersions = nil
		report.Impacts[i].Locations = append(report.Impacts[i].Locations, ref)
	}
	for _, impact := range report.Impacts {
		// A legacy publishing reference has no durable release identity.
		// Its publisher must withdraw it before a cascade is possible.
		for _, ref := range impact.Locations {
			if ref.Kind != "draft" && ref.VersionID == "" {
				return report, current.WithDescriptor(edit.DescriptorSet), nil
			}
		}
	}
	if len(report.Impacts) > 0 {
		// Bind approval to the owner, exact field path, revision, and *all*
		// releases that deleting each workflow will retire.
		raw, err := json.Marshal([]any{owner, path, report})
		if err != nil {
			return Inspection{}, domain.Definition{}, err
		}
		sum := sha256.Sum256(raw)
		report.Confirmation = hex.EncodeToString(sum[:])
	}
	return report, current.WithDescriptor(edit.DescriptorSet), nil
}

type Create struct {
	Key, RootMessage string
	Fields           []domain.ScalarField
}

func (s *Service) Create(ctx context.Context, owner string, cmd Create) (domain.Definition, error) {
	raw, err := policy.BuildDescriptor(cmd.RootMessage, cmd.Fields)
	if err != nil {
		return domain.Definition{}, ErrInvalid
	}
	return s.Register(ctx, owner, Register{Key: cmd.Key, RootMessage: cmd.RootMessage, DescriptorSet: raw})
}

type Description struct {
	Definition domain.Definition
	Fields     []domain.FieldPath
	Truncated  bool
}

func (s *Service) Describe(ctx context.Context, owner, id string) (Description, error) {
	d, err := s.Get(ctx, owner, id)
	if err != nil {
		return Description{}, err
	}
	schema, err := policy.Parse(d.DescriptorSet, d.RootMessage)
	if err != nil {
		return Description{}, fmt.Errorf("describe stored declaration: %w", err)
	}
	fields, truncated := schema.Describe()
	return Description{Definition: d, Fields: fields, Truncated: truncated}, nil
}

// Cascade removes precisely the workflows displayed during inspection.
// All writes and the final authoritative zero-reference check share the
// catalog runner's transaction. No independent per-workflow receipts.
func (s *Service) Cascade(ctx context.Context, owner, id string, path []int32, digest, confirmation string, confirm bool) (Inspection, error) {
	if !confirm || digest == "" || confirmation == "" {
		return Inspection{}, ErrInvalid
	}
	report, _, err := s.plan(ctx, owner, id, path, digest)
	if err != nil {
		return Inspection{}, err
	}
	if report.Confirmation != confirmation {
		return report, ErrChanged
	}
	for _, impact := range report.Impacts {
		if err := s.repo.DeleteWorkflow(ctx, owner, impact.WorkflowID, impact.Revision); err != nil {
			return Inspection{}, err
		}
	}
	removed, err := s.Remove(ctx, owner, id, path, digest)
	if err != nil {
		return removed, err
	}
	removed.Impacts = report.Impacts
	return removed, nil
}
