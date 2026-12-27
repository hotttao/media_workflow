package definition_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"

	domain "media_agent/workflow/biz/domain/definition"
	policy "media_agent/workflow/biz/policy/definition"
)

func TestDescribeExpandsSharedMessagesWithoutLooping(t *testing.T) {
	schema, err := policy.Parse(encode(t, schemaSet(t)), "demo.Root")
	require.NoError(t, err)
	fields, truncated := schema.Describe()
	require.True(t, truncated)
	byName := make(map[string]domain.FieldPath)
	for _, field := range fields {
		require.NoError(t, schema.ValidatePath(field.Path))
		byName[field.Name] = field
	}
	require.Equal(t, []int32{1, 1}, byName["left.a"].Path)
	require.Equal(t, []int32{2, 1}, byName["right.a"].Path)
	require.Equal(t, []int32{3, 7, 1}, byName["box.detail.a"].Path)
	require.Equal(t, "demo.Root", byName["next"].Type)
	require.NotContains(t, byName, "next.next")
	require.Equal(t, "map<string,demo.Box.Detail>", byName["entries"].Type)
	require.NotContains(t, byName, "entries.value")
	require.Equal(t, []int32{6, 1}, byName["sibling.other"].Path)
}

func TestDescribeBoundsWideAndDeepDescriptors(t *testing.T) {
	for _, tc := range []struct {
		width, depth, expected int
		truncated              bool
	}{
		{512, 1, 512, false},
		{513, 1, 512, true},
		{1, 16, 16, false},
		{1, 17, 16, true},
	} {
		file := &descriptorpb.FileDescriptorProto{Syntax: proto.String("proto3"), Name: proto.String("fields.proto")}
		for i := range tc.depth {
			m := &descriptorpb.DescriptorProto{Name: proto.String(fmt.Sprintf("Level%d", i))}
			for j := range tc.width {
				f := &descriptorpb.FieldDescriptorProto{
					Name: proto.String(fmt.Sprintf("field%d", j)), Number: proto.Int32(int32(j + 1)),
					Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
				}
				if i+1 < tc.depth {
					f.Type = descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum()
					f.TypeName = proto.String(fmt.Sprintf(".Level%d", i+1))
				}
				m.Field = append(m.Field, f)
			}
			file.MessageType = append(file.MessageType, m)
		}
		raw := encode(t, &descriptorpb.FileDescriptorSet{File: []*descriptorpb.FileDescriptorProto{file}})
		s, err := policy.Parse(raw, "Level0")
		require.NoError(t, err)
		fields, truncated := s.Describe()
		require.Len(t, fields, tc.expected)
		require.Equal(t, tc.truncated, truncated)
	}
}

func TestEditorScalarTypes(t *testing.T) {
	var specs []domain.ScalarField
	for i, kind := range []string{"string", "int32", "int64", "double", "bool", "bytes"} {
		specs = append(specs, domain.ScalarField{Name: "v_" + kind, Number: int32(i + 1), Type: kind, Repeated: i%2 == 1})
	}
	raw, err := policy.BuildDescriptor("Note", specs)
	require.NoError(t, err)
	schema, err := policy.Parse(raw, "Note")
	require.NoError(t, err)
	fields, truncated := schema.Describe()
	require.False(t, truncated)
	require.Len(t, fields, len(specs))
	for i, f := range fields {
		require.Equal(t, domain.FieldPath{Name: specs[i].Name, Path: []int32{specs[i].Number}, Type: specs[i].Type, Repeated: specs[i].Repeated}, f)
	}
}
