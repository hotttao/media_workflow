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

func TestDescriptorIsPrivateAndBounded(t *testing.T) {
	raw := encode(t, schemaSet(t))
	for _, root := range []string{"", "demo.Root.left", "demo.Root.EntriesEntry", "Missing", "google.protobuf.FileDescriptorProto"} {
		_, err := policy.Parse(raw, root)
		require.ErrorIs(t, err, policy.ErrDescriptor)
	}
	for _, malformed := range [][]byte{nil, {0xff}, append(raw, make([]byte, domain.MaxDescriptorBytes)...)} {
		_, err := policy.Parse(malformed, "demo.Root")
		require.ErrorIs(t, err, policy.ErrDescriptor)
	}
	cases := map[string]func(*descriptorpb.FileDescriptorSet){
		"missing import": func(set *descriptorpb.FileDescriptorSet) { set.File = set.File[:1] },
		"implicit global dependency": func(set *descriptorpb.FileDescriptorSet) {
			set.File[0].Dependency = append(set.File[0].Dependency, "google/protobuf/descriptor.proto")
		},
		"legacy dependency": func(set *descriptorpb.FileDescriptorSet) { set.File[1].Syntax = proto.String("proto2") },
		"reserved field": func(set *descriptorpb.FileDescriptorSet) {
			set.File[1].MessageType[0].NestedType[0].Field[0].Number = proto.Int32(10)
		},
		"too many files": func(set *descriptorpb.FileDescriptorSet) {
			for i := 0; i < 15; i++ {
				set.File = append(set.File, &descriptorpb.FileDescriptorProto{Name: proto.String(fmt.Sprintf("other%d.proto", i)), Syntax: proto.String("proto3")})
			}
		},
		"too many fields": func(set *descriptorpb.FileDescriptorSet) {
			m := set.File[0].MessageType[0].NestedType[1]
			for i := int32(2); i <= 4097; i++ {
				m.Field = append(m.Field, &descriptorpb.FieldDescriptorProto{Name: proto.String(fmt.Sprintf("v%d", i)), Number: proto.Int32(i), Type: descriptorpb.FieldDescriptorProto_TYPE_INT32.Enum()})
			}
		},
		"too deeply nested": func(set *descriptorpb.FileDescriptorSet) {
			m := set.File[0].MessageType[0].NestedType[1]
			for range 15 {
				child := &descriptorpb.DescriptorProto{Name: proto.String("Child")}
				m.NestedType = []*descriptorpb.DescriptorProto{child}
				m = child
			}
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			set := schemaSet(t)
			mutate(set)
			_, err := policy.Parse(encode(t, set), "demo.Root")
			require.ErrorIs(t, err, policy.ErrDescriptor)
		})
	}
}
