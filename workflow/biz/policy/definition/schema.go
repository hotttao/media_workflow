// Package definition resolves resource schemas in a private, offline descriptor pool.
package definition

import (
	"errors"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"

	domain "media_agent/workflow/biz/domain/definition"
)

const (
	maxFiles  = 16
	maxFields = 4096
	maxDepth  = 16
)

var (
	ErrDescriptor = errors.New("invalid proto3 resource descriptor")
	ErrPath       = errors.New("invalid field number path")
)

type Schema struct {
	set  *descriptorpb.FileDescriptorSet
	root protoreflect.MessageDescriptor
}

// Parse never resolves tenant imports or options against the process registry.
func Parse(raw []byte, root string) (*Schema, error) {
	if len(raw) > domain.MaxDescriptorBytes || len(root) > 1024 || !protoreflect.FullName(root).IsValid() {
		return nil, ErrDescriptor
	}
	var set descriptorpb.FileDescriptorSet
	decoder := proto.UnmarshalOptions{RecursionLimit: 32, Resolver: new(protoregistry.Types)}
	if err := decoder.Unmarshal(raw, &set); err != nil || len(set.File) > maxFiles {
		return nil, ErrDescriptor
	}
	fields := 0
	for _, file := range set.File {
		// Option-only imports are allowed to be unresolved by protodesc.
		if file.GetSyntax() != "proto3" || len(file.OptionDependency) != 0 || len(file.GetPackage()) > 512 {
			return nil, ErrDescriptor
		}
		fields += countFields(file.MessageType, 1) + len(file.Extension)
		if fields > maxFields {
			return nil, ErrDescriptor
		}
	}
	pool, err := protodesc.NewFiles(&set)
	if err != nil {
		return nil, ErrDescriptor
	}
	desc, err := pool.FindDescriptorByName(protoreflect.FullName(root))
	msg, ok := desc.(protoreflect.MessageDescriptor)
	if err != nil || !ok || msg.IsMapEntry() {
		return nil, ErrDescriptor
	}
	return &Schema{set: &set, root: msg}, nil
}

func countFields(messages []*descriptorpb.DescriptorProto, depth int) int {
	total := 0
	for _, msg := range messages {
		if depth > maxDepth || len(msg.GetName()) > 256 {
			return maxFields + 1
		}
		total += len(msg.Field) + len(msg.Extension) + countFields(msg.NestedType, depth+1)
	}
	return total
}

// ValidatePath accepts an empty path as a reference to the complete root message.
func ValidatePath(raw []byte, root string, path []int32) error {
	schema, err := Parse(raw, root)
	if err != nil {
		return err
	}
	return schema.ValidatePath(path)
}

func (s *Schema) ValidatePath(path []int32) error {
	_, err := s.resolve(path)
	return err
}

func (s *Schema) resolve(path []int32) ([]protoreflect.FieldDescriptor, error) {
	if len(path) > maxDepth {
		return nil, ErrPath
	}
	msg := s.root
	fields := make([]protoreflect.FieldDescriptor, 0, len(path))
	for _, n := range path {
		if msg == nil || msg.IsMapEntry() || n <= 0 {
			return nil, ErrPath
		}
		field := msg.Fields().ByNumber(protoreflect.FieldNumber(n))
		if field == nil {
			return nil, ErrPath
		}
		fields = append(fields, field)
		msg = field.Message()
	}
	return fields, nil
}
