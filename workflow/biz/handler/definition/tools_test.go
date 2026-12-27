package definition_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"

	domain "media_agent/workflow/biz/domain/definition"
	handler "media_agent/workflow/biz/handler/definition"
	"media_agent/workflow/biz/shared/catalog"
)

// One definition is sufficient for testing the tool protocol and service
// together. Every lookup must carry the authenticated owner.
type store struct {
	current domain.Definition
	refs    []domain.Reference
	refErr  error
	writes  int
}

func (s *store) ByKey(_ context.Context, owner, key string) (domain.Definition, error) {
	if owner != "alice" || key != s.current.Key {
		return domain.Definition{}, domain.ErrNotFound
	}
	return s.current, nil
}
func (s *store) Get(_ context.Context, owner, id string) (domain.Definition, error) {
	if owner != "alice" || id != s.current.ID {
		return domain.Definition{}, domain.ErrNotFound
	}
	return s.current, nil
}
func (s *store) List(_ context.Context, owner, after string, limit int) ([]domain.Definition, error) {
	if owner != "alice" || after >= s.current.ID {
		return nil, nil
	}
	return []domain.Definition{s.current}, nil
}
func (s *store) Insert(_ context.Context, owner string, d domain.Definition) error {
	if owner != "alice" {
		return domain.ErrNotFound
	}
	s.writes++
	s.current = d
	return nil
}
func (s *store) References(ctx context.Context, owner, id string) ([]domain.Reference, error) {
	if _, err := s.Get(ctx, owner, id); err != nil {
		return nil, err
	}
	return s.refs, s.refErr
}
func (s *store) Update(ctx context.Context, owner, digest string, d domain.Definition) error {
	if _, err := s.Get(ctx, owner, d.ID); err != nil {
		return err
	}
	if digest != s.current.Digest {
		return domain.ErrRevision
	}
	s.writes++
	s.current = d
	return nil
}

func toolMap(s *store) map[string]catalog.Tool {
	tools := make(map[string]catalog.Tool)
	for _, tool := range handler.Tools(s) {
		tools[tool.Name] = tool
	}
	return tools
}

func registerInput(t *testing.T, root string) []byte {
	t.Helper()
	var set descriptorpb.FileDescriptorSet
	require.NoError(t, prototext.Unmarshal([]byte(`file:{
        syntax:"proto3" name:"note.proto"
        message_type:{name:"Note"
            field:{name:"title" number:1 type:TYPE_STRING}
            field:{name:"text" number:2 type:TYPE_STRING}
        }
        message_type:{name:"Other"}
    }`), &set))
	raw, err := proto.Marshal(&set)
	require.NoError(t, err)
	return fmt.Appendf(nil, `{"key":"note","root_message":%q,"descriptor_set":%q}`, root, base64.StdEncoding.EncodeToString(raw))
}

func checkFailure(t *testing.T, err error, code string) *catalog.Failure {
	t.Helper()
	var failure *catalog.Failure
	require.ErrorAs(t, err, &failure)
	require.Equal(t, code, failure.Code)
	return failure
}

func TestRegisterAndReadPrivateDefinition(t *testing.T) {
	s := new(store)
	tools := toolMap(s)
	register := tools["register_definition"].Invoke
	ctx := t.Context()
	in := registerInput(t, "Note")
	first, err := register(ctx, "alice", in)
	require.NoError(t, err)
	retry, err := register(ctx, "alice", in)
	require.NoError(t, err)
	require.Equal(t, first, retry)
	_, err = register(ctx, "alice", registerInput(t, "Other"))
	checkFailure(t, err, "definition_conflict")
	_, err = register(ctx, "alice", registerInput(t, "Missing"))
	checkFailure(t, err, "invalid_input")
	_, err = register(ctx, "alice", []byte(`{"key":"x","root_message":"Note","descriptor_set":"!"}`))
	checkFailure(t, err, "invalid_input")
	require.Equal(t, 1, s.writes)

	get := tools["get_definition"].Invoke
	id := fmt.Appendf(nil, `{"definition_id":%q}`, s.current.ID)
	_, err = get(ctx, "bob", id)
	checkFailure(t, err, "not_found")
	value, err := get(ctx, "alice", id)
	require.NoError(t, err)
	data, err := json.Marshal(value)
	require.NoError(t, err)
	require.JSONEq(t, fmt.Sprintf(`{"definition_id":%q,"key":"note","root_message":"Note","digest":%q,"descriptor_set":%q}`,
		s.current.ID, s.current.Digest, base64.StdEncoding.EncodeToString(s.current.DescriptorSet)), string(data))

	list := tools["list_definitions"].Invoke
	value, err = list(ctx, "alice", []byte("{}"))
	require.NoError(t, err)
	data, err = json.Marshal(value)
	require.NoError(t, err)
	require.NotContains(t, string(data), "descriptor_set")
	require.Contains(t, string(data), s.current.ID)
	_, err = list(ctx, "alice", []byte(`{"limit":0}`))
	checkFailure(t, err, "invalid_input")
	_, err = list(ctx, "alice", []byte(`{"after":"bad"}`))
	checkFailure(t, err, "invalid_input")
}

func TestRemoveRechecksReferencesAndDigest(t *testing.T) {
	s := new(store)
	tools := toolMap(s)
	ctx := t.Context()
	in := registerInput(t, "Note")
	_, err := tools["register_definition"].Invoke(ctx, "alice", in)
	require.NoError(t, err)
	current := s.current
	inspect := tools["inspect_field_removal"].Invoke
	query := fmt.Appendf(nil, `{"definition_id":%q,"path":[1]}`, current.ID)
	preview, err := inspect(ctx, "alice", query)
	require.NoError(t, err)
	data, err := json.Marshal(preview)
	require.NoError(t, err)
	require.JSONEq(t, fmt.Sprintf(`{"definition_id":%q,"digest":%q,"can_delete":true,"field_name":"title","impacts":[]}`, current.ID, current.Digest), string(data))

	remove := tools["remove_definition_field"].Invoke
	req := fmt.Appendf(nil, `{"definition_id":%q,"path":[1],"expected_digest":%q}`, current.ID, current.Digest)
	s.refs = []domain.Reference{
		{WorkflowID: "w1", NodeKey: "n", Port: "a", Kind: "draft", Path: []int32{1}},
		{WorkflowID: "w2", NodeKey: "x", Port: "b", Kind: "publishing", Path: []int32{}},
		{WorkflowID: "w1", NodeKey: "m", Port: "c", Kind: "executable", Path: []int32{1}},
		{WorkflowID: "w3", NodeKey: "other", Port: "d", Kind: "draft", Path: []int32{2}},
	}
	_, err = remove(ctx, "alice", req)
	failure := checkFailure(t, err, "field_in_use")
	data, err = json.Marshal(failure.Details)
	require.NoError(t, err)
	require.JSONEq(t, fmt.Sprintf(`{"definition_id":%q,"digest":%q,"can_delete":false,"field_name":"title","impacts":[
        {"workflow_id":"w1","locations":[{"node_key":"n","port":"a","kind":"draft","path":[1]},{"node_key":"m","port":"c","kind":"executable","path":[1]}]},
        {"workflow_id":"w2","locations":[{"node_key":"x","port":"b","kind":"publishing","path":[]}]}
    ]}`, current.ID, current.Digest), string(data))

	s.refs = s.refs[3:]
	s.refErr = context.Canceled
	_, err = remove(ctx, "alice", req)
	require.ErrorIs(t, err, context.Canceled)
	require.Equal(t, 1, s.writes)
	s.refErr = nil
	_, err = remove(ctx, "alice", req)
	require.NoError(t, err)
	require.NotEqual(t, current.Digest, s.current.Digest)
	_, err = remove(ctx, "alice", req)
	checkFailure(t, err, "revision_conflict")
	_, err = inspect(ctx, "alice", query)
	checkFailure(t, err, "invalid_input")
	_, err = tools["register_definition"].Invoke(ctx, "alice", in)
	checkFailure(t, err, "definition_conflict")
	require.Equal(t, 2, s.writes)
}

func TestEditorSharesRawRegistrationAndDeletionRules(t *testing.T) {
	s := new(store)
	tools := toolMap(s)
	create, describe := tools["create_definition"], tools["describe_definition"]
	require.True(t, create.Write)
	require.False(t, describe.Write)
	ctx := t.Context()
	in := []byte(`{"key":"note","root_message":"writing.Note","fields":[
        {"name":"title","number":1,"type":"string","repeated":false},
        {"name":"counts","number":8,"type":"int64","repeated":true}
    ]}`)
	first, err := create.Invoke(ctx, "alice", in)
	require.NoError(t, err)
	retry, err := create.Invoke(ctx, "alice", in)
	require.NoError(t, err)
	require.Equal(t, first, retry)
	rawInput := fmt.Appendf(nil, `{"key":"note","root_message":"writing.Note","descriptor_set":%q}`, base64.StdEncoding.EncodeToString(s.current.DescriptorSet))
	raw, err := tools["register_definition"].Invoke(ctx, "alice", rawInput)
	require.NoError(t, err)
	require.Equal(t, first, raw)
	require.Equal(t, 1, s.writes)
	d := s.current
	query := fmt.Appendf(nil, `{"definition_id":%q}`, d.ID)
	_, err = describe.Invoke(ctx, "bob", query)
	checkFailure(t, err, "not_found")
	result, err := describe.Invoke(ctx, "alice", query)
	require.NoError(t, err)
	data, err := json.Marshal(result)
	require.NoError(t, err)
	require.JSONEq(t, fmt.Sprintf(`{
        "key":"note","root_message":"writing.Note","definition_id":%q,"digest":%q,"truncated":false,
        "fields":[{"name":"title","path":[1],"type":"string","repeated":false},
                  {"name":"counts","path":[8],"type":"int64","repeated":true}]
    }`, d.ID, d.Digest), string(data))

	remove := fmt.Appendf(nil, `{"definition_id":%q,"path":[1],"expected_digest":%q}`, d.ID, d.Digest)
	_, err = tools["remove_definition_field"].Invoke(ctx, "alice", remove)
	require.NoError(t, err)
	_, err = create.Invoke(ctx, "alice", in)
	checkFailure(t, err, "definition_conflict")
	_, err = tools["register_definition"].Invoke(ctx, "alice", rawInput)
	checkFailure(t, err, "definition_conflict")
	require.Equal(t, 2, s.writes)
	result, err = describe.Invoke(ctx, "alice", query)
	require.NoError(t, err)
	data, err = json.Marshal(result)
	require.NoError(t, err)
	require.JSONEq(t, fmt.Sprintf(`{
        "key":"note","root_message":"writing.Note","definition_id":%q,"digest":%q,"truncated":false,
        "fields":[{"name":"counts","path":[8],"type":"int64","repeated":true}]
    }`, d.ID, s.current.Digest), string(data))
}

func TestEditorRejectsInvalidDeclarations(t *testing.T) {
	s := new(store)
	create := toolMap(s)["create_definition"]
	for _, fields := range []string{
		`[]`,
		`[{"name":"a","number":1,"type":"string"}]`,
		`[{"name":"x.y","number":1,"type":"string","repeated":false}]`,
		`[{"name":"a","number":1,"type":"message","repeated":false}]`,
		`[{"name":"a","number":0,"type":"double","repeated":false}]`,
		`[{"name":"a","number":19000,"type":"int64","repeated":false}]`,
		`[{"name":"a","number":536870912,"type":"int64","repeated":false}]`,
		`[{"name":"a","number":1,"type":"bool","repeated":false},{"name":"b","number":1,"type":"bytes","repeated":true}]`,
		`[{"name":"a_b","number":1,"type":"bool","repeated":false},{"name":"aB","number":2,"type":"bytes","repeated":true}]`,
	} {
		_, err := create.Invoke(t.Context(), "alice", fmt.Appendf(nil, `{"key":"note","root_message":"Note","fields":%s}`, fields))
		checkFailure(t, err, "invalid_input")
	}
	require.Zero(t, s.writes)
}

func (s *store) DeleteWorkflow(_ context.Context, owner, id string, revision int64) error {
	if owner != "alice" {
		return domain.ErrNotFound
	}
	kept := s.refs[:0]
	for _, ref := range s.refs {
		if ref.WorkflowID != id {
			kept = append(kept, ref)
		} else if ref.Revision != revision {
			return domain.ErrRevision
		}
	}
	s.refs = kept
	return nil
}

func TestConfirmationBindsAllRevisionsAndActiveVersions(t *testing.T) {
	s := new(store)
	ctx := t.Context()
	tools := toolMap(s)
	_, err := tools["register_definition"].Invoke(ctx, "alice", registerInput(t, "Note"))
	require.NoError(t, err)
	s.refs = []domain.Reference{
		{WorkflowID: "w1", Revision: 1, Kind: "draft", Usage: "recipe", Path: []int32{1}},
		{WorkflowID: "w2", Revision: 1, Kind: "executable", VersionID: "active", ActiveVersions: []string{"active"}, Usage: "template", Path: []int32{1}},
		{WorkflowID: "w3", Revision: 1, Kind: "draft", Path: []int32{2}},
	}
	preview := func() string {
		out, err := tools["inspect_field_removal"].Invoke(ctx, "alice", fmt.Appendf(nil, `{"definition_id":%q,"path":[1]}`, s.current.ID))
		require.NoError(t, err)
		raw, err := json.Marshal(out)
		require.NoError(t, err)
		var report struct{ Confirmation string }
		require.NoError(t, json.Unmarshal(raw, &report))
		require.NotEmpty(t, report.Confirmation)
		return report.Confirmation
	}
	run := func(token string, confirm bool) error {
		raw := fmt.Appendf(nil, `{"definition_id":%q,"expected_digest":%q,"path":[1],"confirmation":%q,"confirm":%t}`, s.current.ID, s.current.Digest, token, confirm)
		_, err := tools["cascade_remove_definition_field"].Invoke(ctx, "alice", raw)
		return err
	}
	first := preview()
	checkFailure(t, run(first, false), "invalid_input")
	s.refs[0].Revision++
	checkFailure(t, run(first, true), "confirmation_changed")
	second := preview()
	s.refs[1].ActiveVersions = append(s.refs[1].ActiveVersions, "another")
	checkFailure(t, run(second, true), "confirmation_changed")
	require.Len(t, s.refs, 3)
	require.NoError(t, run(preview(), true))
	require.Len(t, s.refs, 1)
	require.Equal(t, "w3", s.refs[0].WorkflowID)
}
