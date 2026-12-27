// Package binding projects one typed message into another by field number.
// It has no dependencies on the storage provider, worker or domain vocabulary.
package binding

import (
	"errors"
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"
)

var (
	ErrDescriptor = errors.New("invalid_descriptor")
	ErrField      = errors.New("unknown_field")
	ErrType       = errors.New("unsupported_or_mismatched_type")
	ErrDuplicate  = errors.New("duplicate_target")
	ErrMissing    = errors.New("missing_value")
	ErrMapping    = errors.New("incomplete_mapping")
)

// Field contains a single source-to-target assignment within a fixed schema.
type Field struct {
	From, To protoreflect.FieldNumber
}

// Schema holds a private descriptor pool for one preview. Never use global
// registrations to resolve tenant data or allow an import to trigger I/O.
type Schema struct {
	messages map[string]protoreflect.MessageDescriptor
}

// Parse accepts a bounded, self-contained proto3 file. The first slice only
// supports flat optional scalars. More shapes need explicit mapping semantics.
func Parse(raw []byte) (*Schema, error) {
	var set descriptorpb.FileDescriptorSet
	if len(raw) > 64<<10 || (proto.UnmarshalOptions{RecursionLimit: 16}).Unmarshal(raw, &set) != nil || len(set.File) != 1 {
		return nil, ErrDescriptor
	}
	file := set.File[0]
	// ProtoJSON treats well-known types specially. A sample must not impersonate one.
	if file.GetPackage() == "google.protobuf" || strings.HasPrefix(file.GetPackage(), "google.protobuf.") {
		return nil, ErrDescriptor
	}
	if file.GetSyntax() != "proto3" || len(file.MessageType) < 1 || len(file.MessageType) > 64 ||
		len(file.Dependency)+len(file.Extension)+len(file.Service)+len(file.EnumType) != 0 {
		return nil, ErrDescriptor
	}
	for _, m := range file.MessageType {
		if len(m.NestedType)+len(m.Extension)+len(m.EnumType) != 0 || len(m.Field) == 0 || len(m.Field) > 64 {
			return nil, ErrDescriptor
		}
		for _, f := range m.Field {
			if !f.GetProto3Optional() || f.GetLabel() != descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL || f.GetTypeName() != "" {
				return nil, ErrType
			}
		}
	}
	fd, err := protodesc.NewFile(file, nil)
	if err != nil {
		return nil, ErrDescriptor
	}
	s := &Schema{messages: make(map[string]protoreflect.MessageDescriptor)}
	for i := 0; i < fd.Messages().Len(); i++ {
		m := fd.Messages().Get(i)
		for j := 0; j < m.Fields().Len(); j++ {
			f := m.Fields().Get(j)
			if !f.HasPresence() || f.IsList() || f.IsMap() || f.Message() != nil || f.Enum() != nil ||
				f.ContainingOneof() == nil || !f.ContainingOneof().IsSynthetic() {
				return nil, ErrType
			}
		}
		s.messages[string(m.FullName())] = m
	}
	return s, nil
}

func (s *Schema) Message(name string) (*dynamicpb.Message, error) {
	m, ok := s.messages[name]
	if !ok {
		return nil, ErrDescriptor
	}
	return dynamicpb.NewMessage(m), nil
}

// Project requires exactly one assignment per target. Presence is checked
// separately from the value, so false, zero and the empty string survive.
func (s *Schema) Project(src *dynamicpb.Message, target string, fields []Field) (*dynamicpb.Message, error) {
	if src == nil || s.messages[string(src.Descriptor().FullName())] != src.Descriptor() {
		return nil, ErrDescriptor
	}
	dst, err := s.Message(target)
	if err != nil {
		return nil, err
	}
	for _, pair := range fields {
		from := src.Descriptor().Fields().ByNumber(pair.From)
		to := dst.Descriptor().Fields().ByNumber(pair.To)
		if from == nil || to == nil {
			return nil, ErrField
		}
		if dst.Has(to) {
			return nil, ErrDuplicate
		}
		if from.Kind() != to.Kind() {
			return nil, ErrType
		}
		if !src.Has(from) {
			return nil, ErrMissing
		}
		dst.Set(to, src.Get(from))
	}
	if len(fields) != dst.Descriptor().Fields().Len() {
		return nil, ErrMapping
	}
	return dst, nil
}
