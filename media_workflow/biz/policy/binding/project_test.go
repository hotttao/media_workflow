package binding

import (
	"errors"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
)

func schema(t *testing.T, name string, typ descriptorpb.FieldDescriptorProto_Type) *Schema {
	t.Helper()
	message := func(n, field string, id int32, k descriptorpb.FieldDescriptorProto_Type) *descriptorpb.DescriptorProto {
		return &descriptorpb.DescriptorProto{
			Name:      proto.String(n),
			OneofDecl: []*descriptorpb.OneofDescriptorProto{{Name: proto.String("_" + field)}},
			Field: []*descriptorpb.FieldDescriptorProto{{
				Name: proto.String(field), Number: proto.Int32(id), Type: k.Enum(),
				Label:      descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
				OneofIndex: proto.Int32(0), Proto3Optional: proto.Bool(true),
			}},
		}
	}
	file := &descriptorpb.FileDescriptorProto{
		Name: proto.String("test.proto"), Syntax: proto.String("proto3"),
		MessageType: []*descriptorpb.DescriptorProto{
			message("Input", name, 1, descriptorpb.FieldDescriptorProto_TYPE_STRING),
			message("Request", "prompt", 10, typ),
		},
	}
	data, err := proto.Marshal(&descriptorpb.FileDescriptorSet{File: []*descriptorpb.FileDescriptorProto{file}})
	if err != nil {
		t.Fatal(err)
	}
	s, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestFieldNumberIsScopedToDescriptor(t *testing.T) {
	for _, name := range []string{"topic", "subject"} {
		s := schema(t, name, descriptorpb.FieldDescriptorProto_TYPE_STRING)
		src, err := s.Message("Input")
		if err != nil {
			t.Fatal(err)
		}
		fields := []Field{{1, 10}}
		if _, err := s.Project(src, "Request", fields); !errors.Is(err, ErrMissing) {
			t.Fatal(err)
		}
		for _, v := range []string{"", "hello"} {
			src.Set(src.Descriptor().Fields().ByName(protoreflect.Name(name)), protoreflect.ValueOfString(v))
			dst, err := s.Project(src, "Request", fields)
			if err != nil {
				t.Fatal(err)
			}
			prompt := dst.Descriptor().Fields().ByNumber(10)
			if !dst.Has(prompt) || dst.Get(prompt).String() != v {
				t.Fatal("lost explicit value")
			}
		}
		for _, tc := range []struct {
			pairs []Field
			want  error
		}{
			{nil, ErrMapping}, {[]Field{{2, 10}}, ErrField}, {[]Field{{1, 11}}, ErrField}, {[]Field{{1, 10}, {1, 10}}, ErrDuplicate},
		} {
			if _, err := s.Project(src, "Request", tc.pairs); !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		}
		other := schema(t, name, descriptorpb.FieldDescriptorProto_TYPE_INT32)
		if _, err := other.Project(src, "Request", fields); !errors.Is(err, ErrDescriptor) {
			t.Fatal("mixed schema pools")
		}
		mismatch, err := other.Message("Input")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := other.Project(mismatch, "Request", fields); !errors.Is(err, ErrType) {
			t.Fatal(err)
		}
	}
}

func TestRejectInvalidDescriptor(t *testing.T) {
	for _, bad := range [][]byte{nil, {0x80}, make([]byte, 65537)} {
		if _, err := Parse(bad); !errors.Is(err, ErrDescriptor) {
			t.Fatal(err)
		}
	}
}
