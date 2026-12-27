package definition_test

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/types/descriptorpb"

	policy "media_agent/workflow/biz/policy/definition"
)

func schemaSet(t *testing.T) *descriptorpb.FileDescriptorSet {
	t.Helper()
	var set descriptorpb.FileDescriptorSet
	require.NoError(t, prototext.Unmarshal([]byte(`
        file: {
            syntax:"proto3" name:"root.proto" package:"demo" dependency:"detail.proto"
            message_type:{
                name:"Root"
                field:{name:"left" number:1 type:TYPE_MESSAGE type_name:".demo.Box.Detail"}
                field:{name:"right" number:2 type:TYPE_MESSAGE type_name:".demo.Box.Detail"}
                field:{name:"box" number:3 type:TYPE_MESSAGE type_name:".demo.Box"}
                field:{name:"next" number:4 type:TYPE_MESSAGE type_name:".demo.Root"}
                field:{name:"entries" number:5 label:LABEL_REPEATED type:TYPE_MESSAGE type_name:".demo.Root.EntriesEntry"}
                field:{name:"sibling" number:6 type:TYPE_MESSAGE type_name:".demo.Root.Sibling"}
                nested_type:{
                    name:"EntriesEntry" options:{map_entry:true}
                    field:{name:"key" number:1 type:TYPE_STRING}
                    field:{name:"value" number:2 type:TYPE_MESSAGE type_name:".demo.Box.Detail"}
                }
                nested_type:{name:"Sibling" field:{name:"other" number:1 type:TYPE_STRING}}
            }
        }
        file:{
            syntax:"proto3" name:"detail.proto" package:"demo"
            message_type:{
                name:"Box"
                field:{name:"detail" number:7 type:TYPE_MESSAGE type_name:".demo.Box.Detail"}
                nested_type:{
                    name:"Detail"
                    reserved_range:{start:9 end:12} reserved_name:"retired"
                    oneof_decl:{name:"choice"}
                    oneof_decl:{name:"_a"} oneof_decl:{name:"_b"} oneof_decl:{name:"_c"}
                    field:{name:"first" number:4 type:TYPE_STRING oneof_index:0}
                    field:{name:"second" number:5 type:TYPE_INT32 oneof_index:0}
                    field:{name:"a" number:1 type:TYPE_STRING proto3_optional:true oneof_index:1}
                    field:{name:"b" number:2 type:TYPE_STRING proto3_optional:true oneof_index:2}
                    field:{name:"c" number:3 type:TYPE_STRING proto3_optional:true oneof_index:3}
                }
            }
            source_code_info:{
                location:{path:[4,0,3,0,2,2] span:[1,0,1] leading_comments:"a"}
                location:{path:[4,0,3,0,2,4] span:[3,0,1] leading_comments:"c"}
            }
        }
    `), &set))
	return &set
}

func encode(t *testing.T, set *descriptorpb.FileDescriptorSet) []byte {
	t.Helper()
	raw, err := proto.Marshal(set)
	require.NoError(t, err)
	return raw
}

func TestSharedMessageImpacts(t *testing.T) {
	schema, err := policy.Parse(encode(t, schemaSet(t)), "demo.Root")
	require.NoError(t, err)
	edit, err := schema.PlanRemoval([]int32{1, 1})
	require.NoError(t, err)
	require.Equal(t, "a", edit.FieldName)
	for _, path := range [][]int32{{}, {1}, {1, 1}, {2}, {2, 1}, {3}, {3, 7}, {3, 7, 1}, {4}, {4, 2, 1}, {5}} {
		hit, err := edit.Affects(path)
		require.NoError(t, err)
		require.True(t, hit, "path %v", path)
	}
	for _, path := range [][]int32{{1, 2}, {2, 3}, {3, 7, 2}, {4, 2, 2}, {6}, {6, 1}} {
		hit, err := edit.Affects(path)
		require.NoError(t, err)
		require.False(t, hit, "path %v", path)
		require.NoError(t, policy.ValidatePath(edit.DescriptorSet, "demo.Root", path))
	}
	_, err = edit.Affects([]int32{77})
	require.ErrorIs(t, err, policy.ErrPath)
	require.ErrorIs(t, policy.ValidatePath(edit.DescriptorSet, "demo.Root", []int32{2, 1}), policy.ErrPath)

	parent, err := schema.PlanRemoval([]int32{1})
	require.NoError(t, err)
	hit, err := parent.Affects([]int32{4, 1, 3})
	require.NoError(t, err)
	require.True(t, hit)
	hit, err = parent.Affects([]int32{2, 3})
	require.NoError(t, err)
	require.False(t, hit)
}

func TestRepeatedRemovalPreservesReservationsPresenceAndComments(t *testing.T) {
	raw := encode(t, schemaSet(t))
	for _, n := range []int32{1, 4, 5, 2} {
		schema, err := policy.Parse(raw, "demo.Root")
		require.NoError(t, err)
		edit, err := schema.PlanRemoval([]int32{3, 7, n})
		require.NoError(t, err)
		require.NoError(t, schema.ValidatePath([]int32{2, n}))
		raw = edit.DescriptorSet
		require.ErrorIs(t, policy.ValidatePath(raw, "demo.Root", []int32{2, n}), policy.ErrPath)
		require.NoError(t, policy.ValidatePath(raw, "demo.Root", []int32{2, 3}))
		if n == 4 {
			require.NoError(t, policy.ValidatePath(raw, "demo.Root", []int32{2, 5}))
		}
	}
	var set descriptorpb.FileDescriptorSet
	require.NoError(t, proto.Unmarshal(raw, &set))
	pool, err := protodesc.NewFiles(&set)
	require.NoError(t, err)
	file, err := pool.FindFileByPath("detail.proto")
	require.NoError(t, err)
	msg := file.Messages().Get(0).Messages().Get(0)
	require.Equal(t, 1, msg.Fields().Len())
	require.True(t, msg.Fields().ByNumber(3).HasPresence())
	require.True(t, msg.Oneofs().Get(0).IsSynthetic())
	require.Equal(t, "_c", string(msg.Oneofs().Get(0).Name()))
	require.Equal(t, "c", file.SourceLocations().ByDescriptor(msg.Fields().ByNumber(3)).LeadingComments)
	d := set.File[1].MessageType[0].NestedType[0]
	require.ElementsMatch(t, []string{"retired", "a", "first", "second", "b"}, d.ReservedName)
	got := make(map[int32]int32)
	for _, r := range d.ReservedRange {
		got[r.GetStart()] = r.GetEnd()
	}
	require.Equal(t, map[int32]int32{9: 12, 1: 2, 4: 5, 5: 6, 2: 3}, got)
}

func TestMapRemovalKeepsSiblingAndReservesKey(t *testing.T) {
	schema, err := policy.Parse(encode(t, schemaSet(t)), "demo.Root")
	require.NoError(t, err)
	edit, err := schema.PlanRemoval([]int32{5})
	require.NoError(t, err)
	require.NoError(t, policy.ValidatePath(edit.DescriptorSet, "demo.Root", []int32{6, 1}))
	var set descriptorpb.FileDescriptorSet
	require.NoError(t, proto.Unmarshal(edit.DescriptorSet, &set))
	root := set.File[0].MessageType[0]
	require.Len(t, root.NestedType, 1)
	require.Equal(t, "Sibling", root.NestedType[0].GetName())
	require.Equal(t, []string{"entries"}, root.ReservedName)
	require.Equal(t, int32(5), root.ReservedRange[0].GetStart())
	require.Equal(t, int32(6), root.ReservedRange[0].GetEnd())
}

func TestPathLimitsAndMapInternals(t *testing.T) {
	raw := encode(t, schemaSet(t))
	require.NoError(t, policy.ValidatePath(raw, "demo.Root", nil))
	require.NoError(t, policy.ValidatePath(raw, "demo.Root", slices.Repeat([]int32{4}, 16)))
	s, err := policy.Parse(raw, "demo.Root")
	require.NoError(t, err)
	for _, path := range [][]int32{{0}, {-1}, {1, 1, 1}, {88}, {5, 2}, slices.Repeat([]int32{4}, 17)} {
		require.ErrorIs(t, s.ValidatePath(path), policy.ErrPath)
	}
	_, err = s.PlanRemoval(nil)
	require.ErrorIs(t, err, policy.ErrPath)
}
