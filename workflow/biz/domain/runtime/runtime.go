// Package runtime defines immutable resources and the execution state of a frozen plan.
package runtime

import (
	"context"
	"errors"
	"time"
)

var (
	Invalid  = errors.New("invalid_input")
	Missing  = errors.New("not_found")
	Conflict = errors.New("reference_conflict")
	Inactive = errors.New("release_retired")
	Mismatch = errors.New("definition_mismatch")
	Stale    = errors.New("lease_expired")
	Closed   = errors.New("job_state_conflict")
	BadImage = errors.New("invalid_image")
	TooLarge = errors.New("image_too_large")
)

const (
	UserSelection   = "user_selection"
	WorkerGenerated = "worker_generated"
)

type Resource struct {
	EvidenceKind string    `json:"evidence_kind,omitempty"`
	ID           string    `json:"resource_id"`
	Definition   string    `json:"definition_id"`
	Name         string    `json:"name"`
	Mime         string    `json:"mime_type"`
	Size         int       `json:"size"`
	Hash         string    `json:"sha256"`
	Width        int       `json:"width"`
	Height       int       `json:"height"`
	Created      time.Time `json:"created_at"`
	Job          string    `json:"job_id,omitempty"`
	Node         string    `json:"node_key,omitempty"`
	Port         string    `json:"port,omitempty"`
	Content      []byte    `json:"content_base64,omitempty"`
}

type Edge struct {
	Job        string `json:"job_id"`
	Node       string `json:"node_key"`
	InputPort  string `json:"input_port"`
	Input      string `json:"input_resource_id"`
	OutputPort string `json:"output_port"`
	Output     string `json:"output_resource_id"`
}

type Link struct {
	Port   string `json:"port"`
	Source string `json:"source"`
	Output string `json:"output"`
}
type Params struct {
	Size  int `json:"size,omitempty"`
	Angle int `json:"angle,omitempty"`
}
type Node struct {
	InteractiveImage bool   `json:"interactive_image,omitempty"`
	AutomaticImage   bool   `json:"automatic_image,omitempty"`
	VideoDefinition  string `json:"video_definition_id,omitempty"`
	Prompt           string `json:"prompt,omitempty"`
	Key              string `json:"key"`
	Capability       string `json:"capability"`
	Binding          string `json:"binding"`
	Params           Params `json:"params"`
	Definition       string `json:"definition_id"`
	Links            []Link `json:"links"`
}
type Plan struct {
	Nodes []Node `json:"nodes"`
}
type Release struct {
	Workflow, Name, Digest, Status string
	Plan                           Plan
	Snapshot                       []byte
}

type Step struct {
	Key        string            `json:"node_key"`
	Capability string            `json:"capability"`
	Binding    string            `json:"binding"`
	Operation  string            `json:"operation_id"`
	Reconcile  bool              `json:"reconcile,omitempty"`
	Status     string            `json:"status"`
	Inputs     map[string]string `json:"inputs"`
	Outputs    map[string]string `json:"outputs"`
}
type Job struct {
	Direct   bool              `json:"direct,omitempty"`
	ID       string            `json:"job_id"`
	Version  string            `json:"version_id"`
	Workflow string            `json:"workflow_id"`
	Digest   string            `json:"digest"`
	Name     string            `json:"name"`
	Retry    string            `json:"retry_of,omitempty"`
	Created  time.Time         `json:"created_at"`
	Updated  time.Time         `json:"updated_at"`
	Status   string            `json:"status"`
	Error    string            `json:"error,omitempty"`
	Inputs   map[string]string `json:"inputs"`
	Outputs  map[string]string `json:"outputs"`
	Steps    []Step            `json:"steps"`
}
type Execution struct {
	Owner   string
	Job     Job
	Plan    Plan
	Lease   string
	Expires time.Time
}

func (e *Execution) Current() (*Node, *Step) {
	for i := range e.Job.Steps {
		step := &e.Job.Steps[i]
		if step.Status != "succeeded" {
			return &e.Plan.Nodes[i], step
		}
	}
	return nil, nil
}

func (e *Execution) Ready() error {
	e.Lease = ""
	e.Expires = time.Time{}
	n, s := e.Current()
	if n == nil {
		e.Job.Status = "succeeded"
		e.Job.Outputs = e.Job.Steps[len(e.Job.Steps)-1].Outputs
		return nil
	}
	s.Inputs = e.Job.Inputs
	if len(n.Links) > 0 {
		s.Inputs = map[string]string{}
		for _, link := range n.Links {
			if link.Port == "" || link.Output != "image" || s.Inputs[link.Port] != "" {
				return Invalid
			}
			for _, prev := range e.Job.Steps {
				if prev.Key == link.Source {
					s.Inputs[link.Port] = prev.Outputs[link.Output]
					break
				}
			}
			if s.Inputs[link.Port] == "" {
				return Invalid
			}
		}
	}
	e.Job.Status = "queued"
	if n.Binding != "local" {
		e.Job.Status = "waiting"
	}
	s.Status = e.Job.Status
	return nil
}

func (e *Execution) Stop(status, reason string) error {
	if e.Job.Status != "running" && e.Job.Status != "queued" && e.Job.Status != "waiting" && !(e.Job.Status == "paused" && status == "cancelled") {
		return Closed
	}
	e.Job.Status = status
	e.Job.Error = reason
	e.Lease = ""
	e.Expires = time.Time{}
	_, step := e.Current()
	for i := range e.Job.Steps {
		s := &e.Job.Steps[i]
		if step == s {
			s.Status = status
		} else if s.Status != "succeeded" {
			s.Status = "skipped"
		}
	}
	return nil
}
func (e *Execution) Binding() string {
	if e.Job.Status == "queued" || e.Job.Status == "waiting" || e.Job.Status == "running" {
		n, _ := e.Current()
		return n.Binding
	}
	return ""
}

type Repository interface {
	StorePart(context.Context, string, string, string, string, int, []byte) error
	Video(context.Context, string, string, string, string, int) ([]byte, error)
	ClearParts(context.Context, string, string) error
	Definition(context.Context, string, string) error
	Resource(context.Context, string, string, bool) (Resource, error)
	Insert(context.Context, string, Resource, []byte) error
	Retain(context.Context, string, string, string) error
	Unretain(context.Context, string, string, string) error
	Resources(context.Context, string, string, string, int) ([]Resource, error)
	Edges(context.Context, string, []string, bool, int) ([]Edge, error)
	AddEdge(context.Context, string, Edge) error
	Release(context.Context, string, string) (Release, error)
	Enqueue(context.Context, Execution, []byte) error
	Jobs(context.Context, string, string, string, int) ([]Job, error)
	Find(context.Context, string, string, bool) (Execution, error)
	Next(context.Context, string, string, string) (Execution, error)
	Save(context.Context, Execution) error
}
