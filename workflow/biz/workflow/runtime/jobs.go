package runtime

import (
	"context"
	"strings"
	"time"

	d "media_agent/workflow/biz/domain/runtime"
)

type Submit struct {
	Version string `json:"version_id"`
	Inputs  struct {
		Image string `json:"image"`
	} `json:"inputs"`
}
type JobKey struct {
	ID string `json:"job_id"`
}
type JobFilter struct {
	Version string `json:"version_id,omitempty"`
	After   string `json:"after,omitempty"`
	Limit   *int   `json:"limit,omitempty"`
}

func (s Service) Submit(ctx context.Context, o string, in Submit) (d.Job, error) {
	return s.submit(ctx, o, in.Version, in.Inputs.Image, "")
}
func (s Service) submit(ctx context.Context, o, version, image, retry string) (d.Job, error) {
	var j d.Job
	if !valid(version) || !valid(image) {
		return j, d.Invalid
	}
	rel, err := s.Repo.Release(ctx, o, version)
	if err != nil {
		return j, err
	}
	if rel.Status != "published" {
		return j, d.Inactive
	}
	if len(rel.Plan.Nodes) == 0 {
		return j, d.Invalid
	}
	res, err := s.Repo.Resource(ctx, o, image, false)
	if err != nil {
		return j, err
	}
	if !strings.HasPrefix(res.Mime, "image/") {
		return j, d.BadImage
	}
	now := time.Now().UTC()
	j = d.Job{ID: id(), Version: version, Workflow: rel.Workflow, Name: rel.Name, Digest: rel.Digest, Created: now, Updated: now, Retry: retry,
		Inputs: map[string]string{"image": image}, Outputs: map[string]string{}}
	for _, n := range rel.Plan.Nodes {
		if len(n.Links) == 0 && !strings.EqualFold(n.Definition, res.Definition) {
			return d.Job{}, d.Mismatch
		}
		j.Steps = append(j.Steps, d.Step{Key: n.Key, Capability: n.Capability, Binding: n.Binding, Status: "pending", Operation: id(), Inputs: map[string]string{}, Outputs: map[string]string{}})
	}
	e := d.Execution{Owner: o, Plan: rel.Plan, Job: j}
	if err = e.Ready(); err != nil {
		return d.Job{}, err
	}
	return e.Job, s.Repo.Enqueue(ctx, e, rel.Snapshot)
}
func (s Service) Job(ctx context.Context, o string, in JobKey) (d.Job, error) {
	if !valid(in.ID) {
		return d.Job{}, d.Invalid
	}
	e, err := s.Repo.Find(ctx, o, in.ID, false)
	return e.Job, err
}
func (s Service) Jobs(ctx context.Context, o string, i JobFilter) (Page[d.Job], error) {
	var out Page[d.Job]
	n := limit(i.Limit, i.Version, i.After)
	if n == 0 {
		return out, d.Invalid
	}
	items, err := s.Repo.Jobs(ctx, o, i.Version, i.After, n+1)
	if len(items) > n {
		out.Next = items[n-1].ID
		items = items[:n]
	}
	out.Items = items
	return out, err
}
func (s Service) Retry(ctx context.Context, o string, in JobKey) (d.Job, error) {
	j, err := s.Job(ctx, o, in)
	if err != nil {
		return d.Job{}, err
	}
	if j.Direct {
		return d.Job{}, d.Closed
	}
	if j.Status != "failed" && j.Status != "cancelled" {
		return d.Job{}, d.Closed
	}
	return s.submit(ctx, o, j.Version, j.Inputs["image"], j.ID)
}
func (s Service) Cancel(ctx context.Context, o string, in JobKey) (d.Job, error) {
	if !valid(in.ID) {
		return d.Job{}, d.Invalid
	}
	e, err := s.Repo.Find(ctx, o, in.ID, true)
	if err != nil {
		return d.Job{}, err
	}
	if e.Job.Status == "cancelled" {
		return e.Job, nil
	}
	if err = e.Stop("cancelled", ""); err != nil {
		return d.Job{}, err
	}
	if err = s.Repo.ClearParts(ctx, o, e.Job.ID); err != nil {
		return d.Job{}, err
	}
	e.Job.Updated = time.Now().UTC()
	return e.Job, s.Repo.Save(ctx, e)
}
