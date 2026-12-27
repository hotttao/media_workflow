package draft

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	domain "media_agent/workflow/biz/domain/draft"
)

const definitionID = "8399d885-aefe-41b8-9df4-07a3a1b5c3e7"

type memoryStore struct {
	owner          string
	current        domain.Draft
	descriptor     []byte
	published      bool
	publicationErr error
}

func (r *memoryStore) Get(_ context.Context, owner, id string) (domain.Draft, error) {
	if r.owner != owner || id != r.current.WorkflowID {
		return domain.Draft{}, domain.ErrNotFound
	}
	return r.current, nil
}
func (r *memoryStore) Definition(_ context.Context, owner, id string) (string, []byte, error) {
	if owner != "author" || id != definitionID {
		return "", nil, domain.ErrNotFound
	}
	return "google.protobuf.Timestamp", r.descriptor, nil
}
func (r *memoryStore) Save(_ context.Context, owner string, d domain.Draft) error {
	r.owner, r.current = owner, d
	return nil
}
func (r *memoryStore) HasPublication(context.Context, string, string) (bool, error) {
	return r.published, r.publicationErr
}
func (r *memoryStore) Delete(_ context.Context, owner, id string, revision int64) error {
	if owner != r.owner || id != r.current.WorkflowID || revision != r.current.Revision {
		return domain.ErrConflict
	}
	r.current = domain.Draft{}
	return nil
}

func TestDraftReplacementAndIsolation(t *testing.T) {
	ctx := t.Context()
	raw, err := proto.Marshal(&descriptorpb.FileDescriptorSet{File: []*descriptorpb.FileDescriptorProto{
		protodesc.ToFileDescriptorProto(timestamppb.File_google_protobuf_timestamp_proto),
	}})
	require.NoError(t, err)
	repo := &memoryStore{descriptor: raw}
	s := Service{Repo: repo}
	cmd := SaveCommand{Name: " Time ", Nodes: []domain.Node{{Key: "clock", Inputs: []domain.Input{
		{Port: "whole", DefinitionID: definitionID, Path: []int32{}},
		{Port: "seconds", DefinitionID: definitionID, Path: []int32{1}},
	}}}}
	_, err = s.Save(ctx, "stranger", cmd)
	require.ErrorIs(t, err, domain.ErrNotFound)
	require.Empty(t, repo.current.WorkflowID)
	saved, err := s.Save(ctx, "author", cmd)
	require.NoError(t, err)
	require.True(t, domain.ValidID(saved.WorkflowID))
	require.Equal(t, "Time", saved.Name)
	require.Equal(t, int64(1), saved.Revision)
	_, err = s.Get(ctx, "stranger", saved.WorkflowID)
	require.ErrorIs(t, err, domain.ErrNotFound)
	update := SaveCommand{WorkflowID: &saved.WorkflowID, Name: "Updated", Nodes: []domain.Node{{Key: "clock", Inputs: []domain.Input{}}}}
	_, err = s.Save(ctx, "author", update)
	require.ErrorIs(t, err, domain.ErrInvalid)
	update.ExpectedRevision = &saved.Revision
	_, err = s.Save(ctx, "stranger", update)
	require.ErrorIs(t, err, domain.ErrNotFound)
	for _, path := range [][]int32{{0}, {-1}, {9}, {1, 1}} {
		invalid := update
		invalid.Nodes = []domain.Node{{Key: "clock", Inputs: []domain.Input{
			cmd.Nodes[0].Inputs[0], {Port: "bad", DefinitionID: definitionID, Path: path},
		}}}
		_, err = s.Save(ctx, "author", invalid)
		require.ErrorIs(t, err, domain.ErrInvalid)
	}
	require.Equal(t, saved, repo.current)
	next, err := s.Save(ctx, "author", update)
	require.NoError(t, err)
	require.Equal(t, saved.WorkflowID, next.WorkflowID)
	require.Equal(t, int64(2), next.Revision)
	require.Equal(t, []domain.Input{}, next.Nodes[0].Inputs)
	_, err = s.Save(ctx, "author", update)
	require.ErrorIs(t, err, domain.ErrConflict)
	require.Equal(t, next, repo.current)
}

func TestDeleteGuards(t *testing.T) {
	ctx := t.Context()
	repo := &memoryStore{}
	s := Service{Repo: repo}
	saved, err := s.Save(ctx, "author", SaveCommand{Name: "empty", Nodes: []domain.Node{}})
	require.NoError(t, err)
	id := saved.WorkflowID
	require.ErrorIs(t, s.Delete(ctx, "author", id, 1, false), domain.ErrInvalid)
	require.ErrorIs(t, s.Delete(ctx, "author", id, 2, true), domain.ErrConflict)
	require.ErrorIs(t, s.Delete(ctx, "stranger", id, 1, true), domain.ErrNotFound)
	repo.publicationErr = errors.New("lookup failed")
	require.ErrorIs(t, s.Delete(ctx, "author", id, 1, true), repo.publicationErr)
	repo.publicationErr = nil
	repo.published = true
	require.ErrorIs(t, s.Delete(ctx, "author", id, 1, true), domain.ErrInUse)
	require.Equal(t, saved, repo.current)
	repo.published = false
	require.NoError(t, s.Delete(ctx, "author", id, 1, true))
	_, err = s.Get(ctx, "author", id)
	require.ErrorIs(t, err, domain.ErrNotFound)
}

func (r *memoryStore) List(_ context.Context, owner, after string, limit int) ([]domain.Summary, error) {
	d := r.current
	if r.owner != owner || d.WorkflowID <= after {
		return nil, nil
	}
	return []domain.Summary{{WorkflowID: d.WorkflowID, Name: d.Name, Revision: d.Revision}}, nil
}
