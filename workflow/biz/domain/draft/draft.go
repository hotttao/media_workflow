// Package draft models the editable graph, independently of any published plan.
package draft

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

var (
	ErrInvalid  = errors.New("invalid draft input")
	ErrNotFound = errors.New("workflow or definition not found")
	ErrConflict = errors.New("workflow revision changed")
	ErrInUse    = errors.New("workflow has publishing or executable references")
)

type Draft struct {
	WorkflowID string
	Revision   int64
	Name       string
	Nodes      []Node
}

// Summary is the owner-scoped list projection, without the graph.
type Summary struct {
	WorkflowID string
	Name       string
	Revision   int64
}

type Node struct {
	Key          string  `json:"key"`
	Inputs       []Input `json:"inputs"`
	Links        []Link  `json:"links,omitempty"`
	DefinitionID string  `json:"definition_id,omitempty"`
	Capability   string  `json:"capability,omitempty"`
	Binding      string  `json:"binding,omitempty"`
	Params       *Params `json:"params,omitempty"`
}

type Input struct {
	Port         string  `json:"port"`
	DefinitionID string  `json:"definition_id"`
	Path         []int32 `json:"path"`
	Usage        string  `json:"usage,omitempty"`
}

type Link struct {
	Port   string `json:"port"`
	Source string `json:"source"`
	Output string `json:"output"`
}

type Params struct {
	Size  *int `json:"size,omitempty"`
	Angle *int `json:"angle,omitempty"`
}

func ValidID(value string) bool {
	return len(value) == 36 && uuid.Validate(value) == nil
}

// Validate distinguishes an explicit empty graph, input list or whole-message
// path from omitted data. A partial graph must never clear saved references.
func (d Draft) Validate() error {
	if !validText(d.Name, 150) || d.Nodes == nil || len(d.Nodes) > 256 {
		return ErrInvalid
	}
	keys := make(map[string]bool, len(d.Nodes))
	for _, node := range d.Nodes {
		if !validKey(node.Key) || node.Key == "input" || keys[node.Key] || node.Inputs == nil {
			return ErrInvalid
		}
		keys[node.Key] = true
		ports := make(map[string]bool, len(node.Inputs))
		for _, in := range node.Inputs {
			switch in.Usage {
			case "", "input", "condition", "template", "recipe", "output", "constraint":
			default:
				return ErrInvalid
			}
			if !validKey(in.Port) || ports[in.Port] || (in.Port == "image" && (len(node.Links) > 0 || node.DefinitionID != "")) || !ValidID(in.DefinitionID) || in.Path == nil {
				return ErrInvalid
			}
			ports[in.Port] = true
		}
	}
	_, err := d.Order(false)
	return err
}

func validKey(value string) bool {
	return validText(value, 128) && !strings.Contains(value, ".")
}

func validText(value string, limit int) bool {
	return value != "" && value == strings.TrimSpace(value) && !strings.ContainsRune(value, '\x00') &&
		utf8.ValidString(value) && utf8.RuneCountInString(value) <= limit
}

type Repository interface {
	List(ctx context.Context, owner, after string, limit int) ([]Summary, error)
	Get(ctx context.Context, owner, id string) (Draft, error)
	Definition(ctx context.Context, owner, id string) (root string, descriptor []byte, err error)
	Save(ctx context.Context, owner string, next Draft) error
	HasPublication(ctx context.Context, owner, id string) (bool, error)
	Delete(ctx context.Context, owner, id string, revision int64) error
}
