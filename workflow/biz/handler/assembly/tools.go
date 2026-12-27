package assembly

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	d "media_agent/workflow/biz/domain/runtime"
	"media_agent/workflow/biz/service/assembly"
	"media_agent/workflow/biz/shared/catalog"
)

func Tool(repo d.Repository) catalog.Tool {
	return catalog.Define("assemble_clip", "Assemble 1-6 authorized images into a silent vertical MP4. Each shot has a resource_id, caption (up to 40 characters) and 1-5 seconds. The output definition must exist. Returns the immutable video and records an assembly Job with named input edges.", true,
		func(ctx context.Context, owner string, in assembly.Command) (d.Resource, error) {
			out, err := assemble(ctx, repo, owner, in)
			if errors.Is(err, d.Missing) {
				err = catalog.Fail("not_found", nil)
			}
			return out, err
		})
}

func assemble(ctx context.Context, r d.Repository, o string, in assembly.Command) (d.Resource, error) {
	var out d.Resource
	if !in.Valid() {
		return out, catalog.Fail("invalid_input", nil)
	}
	if err := r.Definition(ctx, o, in.Definition); err != nil {
		return out, err
	}
	images := make([][]byte, len(in.Shots))
	ports := map[string]string{}
	for i, s := range in.Shots {
		image, err := r.Resource(ctx, o, s.Resource, true)
		if err != nil {
			return out, err
		}
		switch image.Mime {
		case "image/jpeg", "image/png", "image/gif":
		default:
			return out, catalog.Fail("invalid_input", nil)
		}
		images[i] = image.Content
		ports[fmt.Sprintf("shot_%d", i+1)] = image.ID
	}
	start := time.Now().UTC()
	video, err := assembly.Render(ctx, in.Shots, images)
	if err != nil {
		return out, err
	}
	now := time.Now().UTC()
	jid, err := uuid.NewV7()
	if err != nil {
		return out, err
	}
	rid, err := uuid.NewV7()
	if err != nil {
		return out, err
	}
	data, err := json.Marshal(in)
	if err != nil {
		return out, err
	}
	out = d.Resource{ID: rid.String(), Definition: in.Definition, Name: in.Name, Mime: "video/mp4", Width: 540, Height: 960, Hash: fmt.Sprintf("%x", sha256.Sum256(video)), Size: len(video), Job: jid.String(), Node: "assemble", Port: "video", Created: now}
	step := d.Step{Key: out.Node, Capability: "builtin.assemble", Binding: "local", Operation: out.Job, Status: "succeeded", Inputs: ports, Outputs: map[string]string{out.Port: out.ID}}
	job := d.Job{ID: out.Job, Name: in.Name, Created: start, Updated: now, Digest: fmt.Sprintf("%x", sha256.Sum256(data)), Status: "succeeded", Inputs: ports, Outputs: step.Outputs, Steps: []d.Step{step}}
	if err = r.Enqueue(ctx, d.Execution{Owner: o, Job: job}, data); err != nil {
		return out, err
	}
	if err = r.Insert(ctx, o, out, video); err != nil {
		return out, err
	}
	for port, resource := range ports {
		if err = r.AddEdge(ctx, o, d.Edge{Job: out.Job, Node: out.Node, InputPort: port, Input: resource, OutputPort: out.Port, Output: out.ID}); err != nil {
			return out, err
		}
	}
	return out, nil
}
