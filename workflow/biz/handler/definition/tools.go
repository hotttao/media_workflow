package definition

import (
	"context"
	"encoding/base64"
	"errors"

	domain "media_agent/workflow/biz/domain/definition"
	service "media_agent/workflow/biz/service/definition"
	"media_agent/workflow/biz/shared/catalog"
)

func Tools(repo domain.Repository) []catalog.Tool {
	h := handler{svc: service.New(repo)}
	return []catalog.Tool{
		catalog.Define("register_definition", "Register 1–16 private proto3 resource types using a full root name and base64 FileDescriptorSet (256 KiB decoded). Returns ID, key, root and digest. An identical key and declaration reuse the ID, different content fails with definition_conflict. Never overwrites fields.", true, h.register),
		catalog.Define("create_definition", "Create a private proto3 type with 1–512 scalar fields. Specify a root message name, optionally qualified by a package. Fields require a unique name (up to 128 characters), number, type (string, int32, int64, double, bool or bytes) and repeated flag. Returns the registered ID and digest. Different content under an existing key fails with definition_conflict.", true, h.create),
		catalog.Define("describe_definition", "Read a definition summary and field selectors for drafts. Each entry includes a dotted label, numeric path, type and list flag. Expansion stops at cycles, 16 levels, 512 paths or 128 KiB of labels. If truncated, get_definition returns the complete descriptor. Does not change the definition.", false, h.describe),
		catalog.Define("get_definition", "Read 1–16 current definitions by UUID, including its base64 FileDescriptorSet and digest. Inaccessible or missing IDs return not_found.", false, h.get),
		catalog.Define("list_definitions", "Read 1–16 pages of definition summaries by ascending UUID. Supply next_after as after for the next page. Limit defaults to 20, valid range 1–100.", false, h.list),
		catalog.Define("inspect_field_removal", "Preview 1–16 deletions, each with a nonempty path of up to 16 field numbers. Returns current digest, field name, can_delete and affected workflow locations, including whole messages. Makes no changes.", false, h.inspect),
		catalog.Define("cascade_remove_definition_field", "Only after explicit approval of the inspected list, atomically retire all its versions, permanently delete those entire workflows and remove the field. Supply confirm=true, confirmation and expected_digest from inspect_field_removal. Changed lists return confirmation_changed. Preserves history.", true, h.cascade),
		catalog.Define("remove_definition_field", "Permanently remove 1–16 fields in order, each using the inspected path and expected_digest. Reserves its number and name. A changed digest returns revision_conflict. Active references return field_in_use with fresh impacts. Never edits workflows.", true, h.remove),
	}
}

type handler struct{ svc *service.Service }

type registerInput struct {
	Key           string `json:"key"`
	RootMessage   string `json:"root_message"`
	DescriptorSet string `json:"descriptor_set"`
}

type getInput struct {
	DefinitionID string `json:"definition_id"`
}

type listInput struct {
	After string `json:"after,omitempty"`
	Limit *int   `json:"limit,omitempty"`
}

type inspectInput struct {
	DefinitionID string  `json:"definition_id"`
	Path         []int32 `json:"path"`
}

type removeInput struct {
	DefinitionID   string  `json:"definition_id"`
	Path           []int32 `json:"path"`
	ExpectedDigest string  `json:"expected_digest"`
}

type definition struct {
	DefinitionID  string `json:"definition_id"`
	Key           string `json:"key"`
	RootMessage   string `json:"root_message"`
	Digest        string `json:"digest"`
	DescriptorSet string `json:"descriptor_set,omitempty"`
}

func summary(d domain.Definition) definition {
	return definition{DefinitionID: d.ID, Key: d.Key, RootMessage: d.RootMessage, Digest: d.Digest}
}

func (h handler) register(ctx context.Context, owner string, in registerInput) (definition, error) {
	encoding := base64.StdEncoding.Strict()
	if len(in.DescriptorSet) > encoding.EncodedLen(domain.MaxDescriptorBytes) {
		return definition{}, catalog.Fail("invalid_input", nil)
	}
	raw, err := encoding.DecodeString(in.DescriptorSet)
	if err != nil {
		return definition{}, catalog.Fail("invalid_input", nil)
	}
	d, err := h.svc.Register(ctx, owner, service.Register{Key: in.Key, RootMessage: in.RootMessage, DescriptorSet: raw})
	return summary(d), failure(err)
}

func (h handler) get(ctx context.Context, owner string, in getInput) (definition, error) {
	d, err := h.svc.Get(ctx, owner, in.DefinitionID)
	if err != nil {
		return definition{}, failure(err)
	}
	out := summary(d)
	out.DescriptorSet = base64.StdEncoding.EncodeToString(d.DescriptorSet)
	return out, nil
}

type page struct {
	Items     []definition `json:"items"`
	NextAfter string       `json:"next_after,omitempty"`
}

func (h handler) list(ctx context.Context, owner string, in listInput) (page, error) {
	limit := 20
	if in.Limit != nil {
		limit = *in.Limit
	}
	result, err := h.svc.List(ctx, owner, in.After, limit)
	if err != nil {
		return page{}, failure(err)
	}
	out := page{Items: make([]definition, len(result.Items)), NextAfter: result.NextAfter}
	for i, d := range result.Items {
		out.Items[i] = summary(d)
	}
	return out, nil
}

type location struct {
	NodeKey   string  `json:"node_key"`
	Port      string  `json:"port"`
	Path      []int32 `json:"path"`
	Kind      string  `json:"kind"`
	Usage     string  `json:"usage,omitempty"`
	VersionID string  `json:"version_id,omitempty"`
}
type impact struct {
	WorkflowID     string     `json:"workflow_id"`
	Name           string     `json:"name,omitempty"`
	Revision       int64      `json:"revision,omitempty"`
	ActiveVersions []string   `json:"active_versions,omitempty"`
	Locations      []location `json:"locations"`
}
type inspection struct {
	DefinitionID string   `json:"definition_id"`
	Digest       string   `json:"digest"`
	FieldName    string   `json:"field_name"`
	Impacts      []impact `json:"impacts"`
	Confirmation string   `json:"confirmation,omitempty"`
	CanDelete    bool     `json:"can_delete"`
}

func report(r service.Inspection) inspection {
	out := inspection{Confirmation: r.Confirmation, DefinitionID: r.DefinitionID, Digest: r.Digest, FieldName: r.FieldName,
		Impacts: make([]impact, len(r.Impacts)), CanDelete: len(r.Impacts) == 0}
	for i, hit := range r.Impacts {
		item := impact{WorkflowID: hit.WorkflowID, Name: hit.Name, Revision: hit.Revision, ActiveVersions: hit.ActiveVersions, Locations: make([]location, len(hit.Locations))}
		for j, ref := range hit.Locations {
			item.Locations[j] = location{NodeKey: ref.NodeKey, Port: ref.Port, Path: ref.Path, Kind: ref.Kind, Usage: ref.Usage, VersionID: ref.VersionID}
		}
		out.Impacts[i] = item
	}
	return out
}

func (h handler) inspect(ctx context.Context, owner string, in inspectInput) (inspection, error) {
	r, err := h.svc.Inspect(ctx, owner, in.DefinitionID, in.Path)
	if err != nil {
		return inspection{}, failure(err)
	}
	return report(r), nil
}

type removed struct {
	DefinitionID string `json:"definition_id"`
	Digest       string `json:"digest"`
	FieldName    string `json:"field_name"`
}

func (h handler) remove(ctx context.Context, owner string, in removeInput) (removed, error) {
	r, err := h.svc.Remove(ctx, owner, in.DefinitionID, in.Path, in.ExpectedDigest)
	if errors.Is(err, service.ErrInUse) {
		return removed{}, catalog.Fail("field_in_use", report(r))
	}
	if err != nil {
		return removed{}, failure(err)
	}
	return removed{DefinitionID: r.DefinitionID, Digest: r.Digest, FieldName: r.FieldName}, nil
}

func failure(err error) error {
	switch {
	case errors.Is(err, service.ErrInvalid):
		return catalog.Fail("invalid_input", nil)
	case errors.Is(err, service.ErrUnsupported):
		return catalog.Fail("unsupported_field_removal", nil)
	case errors.Is(err, domain.ErrNotFound):
		return catalog.Fail("not_found", nil)
	case errors.Is(err, domain.ErrKeyTaken):
		return catalog.Fail("definition_conflict", nil)
	case errors.Is(err, domain.ErrRevision):
		return catalog.Fail("revision_conflict", nil)
	default:
		return err
	}
}

type scalarInput struct {
	Name     string `json:"name"`
	Number   int32  `json:"number"`
	Type     string `json:"type"`
	Repeated *bool  `json:"repeated"`
}

type createInput struct {
	Key         string        `json:"key"`
	RootMessage string        `json:"root_message"`
	Fields      []scalarInput `json:"fields"`
}

func (h handler) create(ctx context.Context, owner string, in createInput) (definition, error) {
	cmd := service.Create{Key: in.Key, RootMessage: in.RootMessage, Fields: make([]domain.ScalarField, len(in.Fields))}
	for i, f := range in.Fields {
		if f.Repeated == nil {
			return definition{}, catalog.Fail("invalid_input", nil)
		}
		cmd.Fields[i] = domain.ScalarField{Name: f.Name, Number: f.Number, Type: f.Type, Repeated: *f.Repeated}
	}
	d, err := h.svc.Create(ctx, owner, cmd)
	return summary(d), failure(err)
}

type field struct {
	Name     string  `json:"name"`
	Path     []int32 `json:"path"`
	Type     string  `json:"type"`
	Repeated bool    `json:"repeated"`
}

type description struct {
	definition
	Fields    []field `json:"fields"`
	Truncated bool    `json:"truncated"`
}

func (h handler) describe(ctx context.Context, owner string, in getInput) (description, error) {
	result, err := h.svc.Describe(ctx, owner, in.DefinitionID)
	if err != nil {
		return description{}, failure(err)
	}
	out := description{definition: summary(result.Definition), Fields: make([]field, len(result.Fields)), Truncated: result.Truncated}
	for i, f := range result.Fields {
		out.Fields[i] = field(f)
	}
	return out, nil
}

type cascadeInput struct {
	DefinitionID   string  `json:"definition_id"`
	Path           []int32 `json:"path"`
	ExpectedDigest string  `json:"expected_digest"`
	Confirmation   string  `json:"confirmation"`
	Confirm        bool    `json:"confirm"`
}
type cascadeResult struct {
	removed
	Deleted []string `json:"deleted_workflow_ids"`
	Retired []string `json:"retired_version_ids"`
}

func (h handler) cascade(ctx context.Context, owner string, in cascadeInput) (cascadeResult, error) {
	r, err := h.svc.Cascade(ctx, owner, in.DefinitionID, in.Path, in.ExpectedDigest, in.Confirmation, in.Confirm)
	if errors.Is(err, service.ErrChanged) {
		return cascadeResult{}, catalog.Fail("confirmation_changed", report(r))
	}
	if errors.Is(err, service.ErrInUse) {
		return cascadeResult{}, catalog.Fail("field_in_use", report(r))
	}
	if err != nil {
		return cascadeResult{}, failure(err)
	}
	out := cascadeResult{removed: removed{DefinitionID: r.DefinitionID, Digest: r.Digest, FieldName: r.FieldName}, Retired: []string{}}
	for _, hit := range r.Impacts {
		out.Deleted = append(out.Deleted, hit.WorkflowID)
		out.Retired = append(out.Retired, hit.ActiveVersions...)
	}
	return out, nil
}
