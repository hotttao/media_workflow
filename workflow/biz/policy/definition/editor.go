package definition

import (
	"slices"
	"strings"

	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"

	domain "media_agent/workflow/biz/domain/definition"
)

const (
	maxEditorFields = 512
	maxLabelBytes   = 128 << 10
)

var scalarTypes = map[string]descriptorpb.FieldDescriptorProto_Type{
	"string": descriptorpb.FieldDescriptorProto_TYPE_STRING,
	"int32":  descriptorpb.FieldDescriptorProto_TYPE_INT32,
	"int64":  descriptorpb.FieldDescriptorProto_TYPE_INT64,
	"double": descriptorpb.FieldDescriptorProto_TYPE_DOUBLE,
	"bool":   descriptorpb.FieldDescriptorProto_TYPE_BOOL,
	"bytes":  descriptorpb.FieldDescriptorProto_TYPE_BYTES,
}

// BuildDescriptor translates the editor's subset into the same format as
// raw registrations. The caller validates the result through Register.
func BuildDescriptor(root string, fields []domain.ScalarField) ([]byte, error) {
	name := protoreflect.FullName(root)
	if len(root) > 1024 || !name.IsValid() || len(fields) == 0 || len(fields) > maxEditorFields {
		return nil, ErrDescriptor
	}
	msg := &descriptorpb.DescriptorProto{Name: proto.String(string(name.Name()))}
	file := &descriptorpb.FileDescriptorProto{
		Syntax:      proto.String("proto3"),
		Name:        proto.String(strings.ReplaceAll(root, ".", "/") + ".proto"),
		MessageType: []*descriptorpb.DescriptorProto{msg},
	}
	if pkg := name.Parent(); pkg != "" {
		file.Package = proto.String(string(pkg))
	}
	// Proto3 field names must remain distinct after JSON name conversion.
	names := make(map[string]bool)
	for _, field := range fields {
		kind, ok := scalarTypes[field.Type]
		n := protowire.Number(field.Number)
		if !ok || len(field.Name) > 128 || !protoreflect.Name(field.Name).IsValid() || !n.IsValid() ||
			(n >= protowire.FirstReservedNumber && n <= protowire.LastReservedNumber) {
			return nil, ErrDescriptor
		}
		normalized := strings.ToLower(strings.ReplaceAll(field.Name, "_", ""))
		if names[normalized] {
			return nil, ErrDescriptor
		}
		names[normalized] = true
		label := descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL
		if field.Repeated {
			label = descriptorpb.FieldDescriptorProto_LABEL_REPEATED
		}
		msg.Field = append(msg.Field, &descriptorpb.FieldDescriptorProto{
			Name: proto.String(field.Name), Number: proto.Int32(field.Number),
			Type: kind.Enum(), Label: label.Enum(),
		})
	}
	return (proto.MarshalOptions{Deterministic: true}).Marshal(&descriptorpb.FileDescriptorSet{
		File: []*descriptorpb.FileDescriptorProto{file},
	})
}

// Describe expands shared messages once per path, stopping at recursive edges.
// Bound both selector count and total label size: even a small descriptor can
// generate an exponential number of paths through shared messages.
func (s *Schema) Describe() ([]domain.FieldPath, bool) {
	var fields []domain.FieldPath
	var truncated bool
	remaining := maxLabelBytes
	ancestors := make(map[protoreflect.MessageDescriptor]bool)
	var visit func(protoreflect.MessageDescriptor, string, []int32) bool
	visit = func(msg protoreflect.MessageDescriptor, prefix string, path []int32) bool {
		ancestors[msg] = true
		defer delete(ancestors, msg)
		for i := 0; i < msg.Fields().Len(); i++ {
			if len(fields) == maxEditorFields {
				return false
			}
			f := msg.Fields().Get(i)
			name := prefix + string(f.Name())
			kind := displayType(f)
			remaining -= len(name) + len(kind)
			if remaining < 0 {
				return false
			}
			selector := append(slices.Clone(path), int32(f.Number()))
			fields = append(fields, domain.FieldPath{Name: name, Path: selector, Type: kind, Repeated: f.IsList()})
			child := f.Message()
			if child == nil || f.IsMap() || child.Fields().Len() == 0 {
				continue
			}
			if len(selector) >= maxDepth || ancestors[child] {
				truncated = true
				continue
			}
			if !visit(child, name+".", selector) {
				return false
			}
		}
		return true
	}
	complete := visit(s.root, "", nil)
	return fields, truncated || !complete
}

func displayType(f protoreflect.FieldDescriptor) string {
	switch {
	case f.IsMap():
		return "map<" + displayType(f.MapKey()) + "," + displayType(f.MapValue()) + ">"
	case f.Message() != nil:
		return string(f.Message().FullName())
	case f.Enum() != nil:
		return string(f.Enum().FullName())
	default:
		return f.Kind().String()
	}
}
