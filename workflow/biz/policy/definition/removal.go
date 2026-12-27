package definition

import (
	"errors"
	"slices"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
)

var ErrUnsupported = errors.New("cannot safely remove this field")

type Removal struct {
	schema        *Schema
	target        protoreflect.FieldDescriptor
	containers    map[protoreflect.MessageDescriptor]bool
	FieldName     string
	DescriptorSet []byte
}

// PlanRemoval validates the proposed descriptor even during inspection so a
// zero-impact result is actionable. A malformed edit never reaches storage.
func (s *Schema) PlanRemoval(path []int32) (*Removal, error) {
	fields, err := s.resolve(path)
	if err != nil || len(fields) == 0 {
		return nil, ErrPath
	}
	target := fields[len(fields)-1]
	if target.IsMap() && target.Message().Parent() != target.ContainingMessage() {
		return nil, ErrUnsupported
	}
	next := proto.Clone(s.set).(*descriptorpb.FileDescriptorSet)
	removeField(next, target)
	raw, err := (proto.MarshalOptions{Deterministic: true}).Marshal(next)
	if err != nil {
		return nil, ErrUnsupported
	}
	if _, err := Parse(raw, string(s.root.FullName())); err != nil {
		return nil, ErrUnsupported
	}
	return &Removal{
		schema: s, target: target, containers: containersOf(s.root, target.ContainingMessage()),
		FieldName: string(target.Name()), DescriptorSet: raw,
	}, nil
}

// A reference can cross the target field, or end at a message that contains
// it. Only compare descriptors from this schema's private pool. Identical
// field numbers on unrelated messages have no bearing on this edit.
func (r *Removal) Affects(path []int32) (bool, error) {
	fields, err := r.schema.resolve(path)
	if err != nil {
		return false, err
	}
	msg := r.schema.root
	for _, f := range fields {
		if f == r.target {
			return true, nil
		}
		msg = f.Message()
	}
	return r.containers[msg], nil
}

// Traverse the reverse graph once. This also handles recursion and whole
// messages containing the target through alternate paths or map values.
func containersOf(root, target protoreflect.MessageDescriptor) map[protoreflect.MessageDescriptor]bool {
	parents := map[protoreflect.MessageDescriptor][]protoreflect.MessageDescriptor{root: nil}
	queue := []protoreflect.MessageDescriptor{root}
	for len(queue) > 0 {
		msg := queue[0]
		queue = queue[1:]
		for i := 0; i < msg.Fields().Len(); i++ {
			child := msg.Fields().Get(i).Message()
			if child == nil {
				continue
			}
			if _, seen := parents[child]; !seen {
				queue = append(queue, child)
			}
			parents[child] = append(parents[child], msg)
		}
	}
	contains := map[protoreflect.MessageDescriptor]bool{target: true}
	queue = append(queue, target)
	for len(queue) > 0 {
		msg := queue[0]
		queue = queue[1:]
		for _, parent := range parents[msg] {
			if !contains[parent] {
				contains[parent] = true
				queue = append(queue, parent)
			}
		}
	}
	return contains
}

func removeField(set *descriptorpb.FileDescriptorSet, field protoreflect.FieldDescriptor) {
	// Locate the declaration by lexical nesting, independently of the
	// resource path used to reach it. Indexes refer to the unmodified clone.
	file := set.File[slices.IndexFunc(set.File, func(f *descriptorpb.FileDescriptorProto) bool {
		return f.GetName() == field.ParentFile().Path()
	})]
	var indexes []int
	for msg := field.ContainingMessage(); msg != nil; {
		indexes = append(indexes, msg.Index())
		msg, _ = msg.Parent().(protoreflect.MessageDescriptor)
	}
	slices.Reverse(indexes)
	msg := file.MessageType[indexes[0]]
	// FileDescriptorProto.message_type = 4, DescriptorProto.nested_type = 3.
	prefix := []int32{4, int32(indexes[0])}
	for _, i := range indexes[1:] {
		msg = msg.NestedType[i]
		prefix = append(prefix, 3, int32(i))
	}
	msg.Field = slices.Delete(msg.Field, field.Index(), field.Index()+1)
	adjustLocations(file.SourceCodeInfo, prefix, 2, field.Index())
	if field.IsMap() {
		i := field.Message().Index()
		msg.NestedType = slices.Delete(msg.NestedType, i, i+1)
		adjustLocations(file.SourceCodeInfo, prefix, 3, i)
	}
	// A synthetic oneof always has one member. A real oneof remains
	// intact until its final member is removed.
	if oneof := field.ContainingOneof(); oneof != nil && oneof.Fields().Len() == 1 {
		i := oneof.Index()
		msg.OneofDecl = slices.Delete(msg.OneofDecl, i, i+1)
		adjustLocations(file.SourceCodeInfo, prefix, 8, i)
		for _, f := range msg.Field {
			if f.OneofIndex != nil && int(f.GetOneofIndex()) > i {
				*f.OneofIndex--
			}
		}
	}
	n := int32(field.Number())
	msg.ReservedName = append(msg.ReservedName, string(field.Name()))
	msg.ReservedRange = append(msg.ReservedRange, &descriptorpb.DescriptorProto_ReservedRange{
		Start: proto.Int32(n), End: proto.Int32(n + 1),
	})
}

// SourceCodeInfo indexes repeated fields by position. Preserve comments on
// remaining declarations and drop locations belonging to the removed item.
func adjustLocations(info *descriptorpb.SourceCodeInfo, prefix []int32, tag int32, index int) {
	if info == nil {
		return
	}
	n := len(prefix)
	info.Location = slices.DeleteFunc(info.Location, func(loc *descriptorpb.SourceCodeInfo_Location) bool {
		path := loc.Path
		if len(path) < n+2 || !slices.Equal(path[:n], prefix) || path[n] != tag {
			return false
		}
		if path[n+1] == int32(index) {
			return true
		}
		if path[n+1] > int32(index) {
			path[n+1]--
		}
		return false
	})
}
