package draft

import (
	"context"
	"time"
)

type Descriptor struct {
	Root  string `json:"root_message"`
	Bytes []byte `json:"descriptor_set"`
}

type Plan struct {
	Compiler    string                `json:"compiler"`
	Nodes       []Node                `json:"nodes"`
	Definitions map[string]Descriptor `json:"definitions"`
}

type Release struct {
	DefinitionID string     `json:"definition_id"`
	VersionID    string     `json:"version_id"`
	WorkflowID   string     `json:"workflow_id"`
	Name         string     `json:"name"`
	Revision     int64      `json:"revision"`
	Status       string     `json:"status"`
	Digest       string     `json:"digest"`
	CreatedAt    time.Time  `json:"created_at"`
	RetiredAt    *time.Time `json:"retired_at,omitempty"`
	Plan         *Plan      `json:"plan,omitempty"`
}

type Releases interface {
	Capability(ctx context.Context, owner, key string) (Capability, error)
	Repository
	Publish(ctx context.Context, owner string, release Release) (Release, error)
	Retire(ctx context.Context, owner, id string) (Release, error)
	Release(ctx context.Context, owner, id string) (Release, error)
	History(ctx context.Context, owner, workflowID, after string, limit int) ([]Release, error)
}
