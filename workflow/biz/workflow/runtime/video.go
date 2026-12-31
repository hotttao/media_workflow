package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"time"

	d "media_agent/workflow/biz/domain/runtime"
	"media_agent/workflow/biz/service/video"
)

type Part struct {
	LeaseKey
	Index   int    `json:"index"`
	Content string `json:"content_base64"`
}
type VideoReceipt struct {
	Parts  int    `json:"parts"`
	SHA256 string `json:"sha256"`
}
type Pause struct {
	LeaseKey
	Reason string `json:"reason"`
}

func (s Service) Stage(ctx context.Context, o string, p Part) (int, error) {
	if p.Index < 0 || p.Index >= 64 || len(p.Content) > base64.StdEncoding.EncodedLen(524288) {
		return 0, d.Invalid
	}
	data, err := base64.StdEncoding.Strict().DecodeString(p.Content)
	if err != nil || len(data) == 0 || len(data) > 524288 {
		return 0, d.Invalid
	}
	e, err := s.active(ctx, o, p.LeaseKey, false)
	if err != nil {
		return 0, err
	}
	node, _ := e.Current()
	if node.VideoDefinition == "" {
		return 0, d.Invalid
	}
	return p.Index, s.Repo.StorePart(ctx, o, p.Job, p.Operation, p.Lease, p.Index, data)
}

func (s Service) Pause(ctx context.Context, o string, p Pause) (d.Job, error) {
	switch p.Reason {
	case "login_required", "payment_required", "confirmation_required", "result_unknown", "browser_unavailable", "upload_unknown", "delivery_unknown":
	default:
		return d.Job{}, d.Invalid
	}
	e, err := s.active(ctx, o, p.LeaseKey, false)
	if err != nil {
		return d.Job{}, err
	}
	n, step := e.Current()
	image := n.InteractiveImage || n.AutomaticImage
	if !e.Job.Direct || (n.VideoDefinition == "" && !image) {
		return d.Job{}, d.Invalid
	}
	// A reissued lease cannot prove that the previous holder never
	// submitted the request. Keep this pause non-resumable.
	if image && step.Reconcile && (p.Reason == "login_required" || p.Reason == "browser_unavailable") {
		p.Reason = "result_unknown"
	}
	e.Job.Error = p.Reason
	e.Job.Status = "paused"
	step.Status = "paused"
	e.Job.Updated = time.Now().UTC()
	e.Lease = ""
	e.Expires = time.Time{}
	if n.VideoDefinition != "" {
		if err = s.Repo.ClearParts(ctx, o, p.Job); err != nil {
			return d.Job{}, err
		}
	}
	return e.Job, s.Repo.Save(ctx, e)
}

func (s Service) Resume(ctx context.Context, o string, p JobKey) (d.Job, error) {
	if !valid(p.ID) {
		return d.Job{}, d.Invalid
	}
	e, err := s.Repo.Find(ctx, o, p.ID, true)
	if err != nil {
		return d.Job{}, err
	}
	// Only allow operator recovery for a known pre-upload pause.
	if !e.Job.Direct || e.Job.Status != "paused" || (e.Job.Error != "login_required" && e.Job.Error != "browser_unavailable") {
		return d.Job{}, d.Closed
	}
	e.Job.Updated = time.Now().UTC()
	e.Job.Error = ""
	if err = e.Ready(); err != nil {
		return d.Job{}, err
	}
	return e.Job, s.Repo.Save(ctx, e)
}

func (s Service) deliverVideo(ctx context.Context, o string, p Receipt) (d.Job, error) {
	v := p.Video
	if v.Parts < 1 || v.Parts > 64 || len(v.SHA256) != 64 {
		return d.Job{}, d.Invalid
	}
	e, err := s.active(ctx, o, p.LeaseKey, false)
	if err != nil {
		return d.Job{}, err
	}
	n, step := e.Current()
	if n.VideoDefinition == "" {
		return d.Job{}, d.Invalid
	}
	data, err := s.Repo.Video(ctx, o, p.Job, p.Operation, p.Lease, v.Parts)
	if err != nil {
		return d.Job{}, err
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != v.SHA256 {
		return d.Job{}, d.Conflict
	}
	width, height, err := video.Probe(ctx, data)
	if err != nil {
		return d.Job{}, err
	}
	now := time.Now().UTC()
	if !now.Before(e.Expires) {
		return d.Job{}, d.Stale
	}
	res := d.Resource{ID: id(), Definition: n.VideoDefinition, Name: n.Key, Job: p.Job, Node: n.Key, Port: "video", Created: now, Mime: "video/mp4", Size: len(data), Hash: v.SHA256, Width: width, Height: height}
	if err = s.Repo.Insert(ctx, o, res, data); err != nil {
		return d.Job{}, err
	}
	for port, input := range step.Inputs {
		if err = s.Repo.AddEdge(ctx, o, d.Edge{Job: p.Job, Node: n.Key, InputPort: port, Input: input, OutputPort: "video", Output: res.ID}); err != nil {
			return d.Job{}, err
		}
	}
	if err = s.Repo.ClearParts(ctx, o, p.Job); err != nil {
		return d.Job{}, err
	}
	step.Status = "succeeded"
	step.Outputs = map[string]string{"video": res.ID}
	e.Job.Updated = now
	if err = e.Ready(); err != nil {
		return d.Job{}, err
	}
	return e.Job, s.Repo.Save(ctx, e)
}
