package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"media_agent/workflow/biz/domain/draft"
	d "media_agent/workflow/biz/domain/runtime"
)

type CapabilitySource interface {
	Capability(context.Context, string, string) (draft.Capability, error)
}
type Invocation struct {
	Capability string `json:"capability"`
	Inputs     struct {
		Images []string `json:"images"`
		Prompt string   `json:"prompt,omitempty"`
	} `json:"inputs"`
}

// Invoke resolves a private, immutable capability signature at admission. A
// direct job freezes one node without publishing a persistent graph.
func (s Service) Invoke(ctx context.Context, owner string, in Invocation, source CapabilitySource) (d.Job, error) {
	var zero d.Job
	if in.Inputs.Images == nil || len(in.Inputs.Images) > 32 {
		return zero, d.Invalid
	}
	c := draft.Capability{Key: in.Capability, Binding: "local", Ports: []string{"image"}}
	if !draft.IsBuiltin(in.Capability) {
		if !draft.ValidCapabilityKey(in.Capability) {
			return zero, d.Invalid
		}
		item, err := source.Capability(ctx, owner, in.Capability)
		if errors.Is(err, draft.ErrNotFound) {
			return zero, d.Missing
		}
		if err != nil {
			return zero, err
		}
		if item.Validate() != nil || item.Key != in.Capability {
			return zero, d.Invalid
		}
		c = item
	}
	prompt := strings.TrimSpace(in.Inputs.Prompt)
	video := c.VideoDefinition != ""
	ordered := video || c.DirectImage()
	if ordered {
		minRefs, maxRefs, output := 2, 8, c.VideoDefinition
		if c.DirectImage() {
			// With no reference, the frozen declaration is the only output type.
			minRefs, maxRefs, output = 0, draft.MaxImageReferences, c.DefinitionID
		}
		if len(in.Inputs.Images) < minRefs || len(in.Inputs.Images) > maxRefs || prompt == "" || utf8.RuneCountInString(prompt) > draft.MaxPromptChars || strings.ContainsRune(prompt, 0) {
			return zero, d.Invalid
		}
		if err := s.Repo.Definition(ctx, owner, output); err != nil {
			return zero, err
		}
	} else if len(in.Inputs.Images) != len(c.Ports) || in.Inputs.Prompt != "" {
		return zero, d.Invalid
	}
	inputs := map[string]string{}
	for i, id := range in.Inputs.Images {
		if !valid(id) {
			return zero, d.Invalid
		}
		r, err := s.Repo.Resource(ctx, owner, id, false)
		if err != nil {
			return zero, err
		}
		if !strings.HasPrefix(r.Mime, "image/") || ordered && (r.Mime != "image/png" && r.Mime != "image/jpeg") {
			return zero, d.BadImage
		}
		if c.DefinitionID == "" {
			c.DefinitionID = r.Definition
		}
		if c.DefinitionID != r.Definition {
			return zero, d.Mismatch
		}
		if ordered {
			inputs[fmt.Sprintf("image_%02d", i+1)] = id
		} else {
			inputs[c.Ports[i]] = id
		}
	}
	n := d.Node{Key: "invoke", Capability: c.Key, Binding: c.Binding, Definition: c.DefinitionID, VideoDefinition: c.VideoDefinition, Prompt: prompt, InteractiveImage: c.InteractiveImage, AutomaticImage: c.AutomaticImage}
	plan := d.Plan{Nodes: []d.Node{n}}
	snapshot, err := json.Marshal(plan)
	if err != nil {
		return zero, err
	}
	now := time.Now().UTC()
	job := d.Job{ID: id(), Direct: true, Name: c.Key, Digest: fmt.Sprintf("%x", sha256.Sum256(snapshot)), Created: now, Updated: now, Inputs: inputs, Outputs: map[string]string{},
		Steps: []d.Step{{Key: n.Key, Capability: n.Capability, Binding: n.Binding, Operation: id(), Status: "pending", Outputs: map[string]string{}}}}
	e := d.Execution{Owner: owner, Job: job, Plan: plan}
	if err = e.Ready(); err != nil {
		return zero, err
	}
	return e.Job, s.Repo.Enqueue(ctx, e, snapshot)
}
