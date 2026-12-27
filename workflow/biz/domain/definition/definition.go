// Package definition describes one owner's current resource types.
package definition

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
)

const MaxDescriptorBytes = 256 << 10

var (
	ErrNotFound = errors.New("definition not found")
	ErrKeyTaken = errors.New("definition key already used for different content")
	ErrRevision = errors.New("definition digest changed")
)

type Definition struct {
	ID, Key, RootMessage, Digest string
	DescriptorSet                []byte
}

// WithDescriptor binds the digest to the root as well as the file set.
// A protobuf full name cannot include a zero byte.
func (d Definition) WithDescriptor(raw []byte) Definition {
	hash := sha256.New()
	hash.Write([]byte(d.RootMessage))
	hash.Write([]byte{0})
	hash.Write(raw)
	d.DescriptorSet = raw
	d.Digest = hex.EncodeToString(hash.Sum(nil))
	return d
}

// Reference is a read-only projection of a workflow's active dependency.
type Reference struct {
	WorkflowID, NodeKey, Port, Kind string
	Usage, VersionID                string
	WorkflowName                    string
	Revision                        int64
	ActiveVersions                  []string
	Path                            []int32
}

type Repository interface {
	ByKey(ctx context.Context, owner, key string) (Definition, error)
	Get(ctx context.Context, owner, id string) (Definition, error)
	List(ctx context.Context, owner, after string, limit int) ([]Definition, error)
	Insert(ctx context.Context, owner string, d Definition) error
	References(ctx context.Context, owner, id string) ([]Reference, error)
	DeleteWorkflow(ctx context.Context, owner, id string, revision int64) error
	Update(ctx context.Context, owner, expectedDigest string, next Definition) error
}

// ScalarField describes a single scalar or list in a flat declaration.
type ScalarField struct {
	Name     string
	Number   int32
	Type     string
	Repeated bool
}

// FieldPath pairs a display label with the stable, numeric selector used by drafts.
type FieldPath struct {
	Name     string
	Path     []int32
	Type     string
	Repeated bool
}
