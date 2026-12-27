package draft

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	domain "media_agent/workflow/biz/domain/draft"
	"media_agent/workflow/biz/shared/catalog"
)

func TestSavePreservesExplicitEmptyLists(t *testing.T) {
	const nodes = `[{"key":"source","inputs":[]},{"key":"copy","inputs":[{"port":"whole","definition_id":"16a11183-8659-4162-a418-84d90f3c6c44","path":[]}]}]`
	var in saveInput
	require.NoError(t, json.Unmarshal([]byte(`{"name":"graph","nodes":`+nodes+`}`), &in))
	cmd := in.command()
	d := domain.Draft{Name: cmd.Name, Nodes: cmd.Nodes}
	require.NoError(t, d.Validate())
	saved, err := present(d, nil)
	require.NoError(t, err)
	raw, err := json.Marshal(saved.Nodes)
	require.NoError(t, err)
	require.JSONEq(t, nodes, string(raw))
}

func TestRejectIncompleteReplacement(t *testing.T) {
	save := Tools(nil)[0]
	for _, raw := range []string{
		`{"name":"graph"}`,
		`{"name":"graph","nodes":[{"key":"copy"}]}`,
		`{"name":"graph","nodes":[{"key":"copy","inputs":null}]}`,
		`{"name":"graph","nodes":[{"key":"copy","inputs":[{"port":"whole","definition_id":"16a11183-8659-4162-a418-84d90f3c6c44"}]}]}`,
		`{"name":"graph","nodes":[],"expected_revision":0}`,
		`{"name":"graph","nodes":[],"workflow_id":""}`,
	} {
		_, err := save.Invoke(t.Context(), "author", json.RawMessage(raw))
		var failure *catalog.Failure
		require.ErrorAs(t, err, &failure)
		require.Equal(t, "invalid_input", failure.Code)
	}
}

type listStore struct {
	domain.Repository
	limits []int
}

func (s *listStore) List(_ context.Context, owner, after string, limit int) ([]domain.Summary, error) {
	s.limits = append(s.limits, limit)
	var result []domain.Summary
	if owner == "alice" {
		for i := 1; i <= 3; i++ {
			id := fmt.Sprintf("00000000-0000-4000-8000-%012d", i)
			if id > after {
				result = append(result, domain.Summary{WorkflowID: id, Name: fmt.Sprintf("Draft %d", i), Revision: int64(i)})
			}
		}
	}
	return result[:min(len(result), limit)], nil
}

func TestListToolPaginatesPrivateDraftSummaries(t *testing.T) {
	store := new(listStore)
	tools := Tools(store)
	i := slices.IndexFunc(tools, func(t catalog.Tool) bool { return t.Name == "list_workflow_drafts" })
	require.NotEqual(t, -1, i)
	tool := tools[i]
	require.False(t, tool.Write)
	for _, raw := range []string{`{"limit":0}`, `{"limit":101}`, `{"after":"wrong"}`} {
		_, err := tool.Invoke(t.Context(), "alice", []byte(raw))
		var failure *catalog.Failure
		require.ErrorAs(t, err, &failure)
		require.Equal(t, "invalid_input", failure.Code)
	}
	require.Empty(t, store.limits)
	for _, tc := range []struct{ owner, input, expected string }{
		{"bob", `{}`, `{"items":[]}`},
		{"alice", `{"limit":2}`, `{"items":[
            {"workflow_id":"00000000-0000-4000-8000-000000000001","name":"Draft 1","revision":1},
            {"workflow_id":"00000000-0000-4000-8000-000000000002","name":"Draft 2","revision":2}
        ],"next_after":"00000000-0000-4000-8000-000000000002"}`},
		{"alice", `{"limit":2,"after":"00000000-0000-4000-8000-000000000002"}`, `{"items":[
            {"workflow_id":"00000000-0000-4000-8000-000000000003","name":"Draft 3","revision":3}
        ]}`},
	} {
		result, err := tool.Invoke(t.Context(), tc.owner, []byte(tc.input))
		require.NoError(t, err)
		data, err := json.Marshal(result)
		require.NoError(t, err)
		require.JSONEq(t, tc.expected, string(data))
	}
	require.Equal(t, []int{21, 3, 3}, store.limits)
}
