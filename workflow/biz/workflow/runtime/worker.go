package runtime

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"time"

	"github.com/google/uuid"

	d "media_agent/workflow/biz/domain/runtime"
	"media_agent/workflow/biz/shared/catalog"
)

type Queue struct {
	Binding string `json:"binding"`
	Job     string `json:"job_id,omitempty"`
}
type LeaseKey struct {
	Job       string `json:"job_id"`
	Operation string `json:"operation_id"`
	Lease     string `json:"lease_id"`
}
type Claim struct {
	LeaseKey
	Expires   time.Time         `json:"expires_at"`
	Reconcile bool              `json:"reconcile"`
	Inputs    map[string]string `json:"inputs"`
	Node      d.Node            `json:"node"`
}
type Receipt struct {
	EvidenceKind string        `json:"evidence_kind,omitempty"`
	Video        *VideoReceipt `json:"video,omitempty"`
	LeaseKey
	Content string `json:"content_base64,omitempty"`
	Failed  bool   `json:"failed,omitempty"`
}

var device = regexp.MustCompile(`^pull:[A-Za-z0-9][A-Za-z0-9_.-]{0,95}$`)

func (s Service) Claim(ctx context.Context, o string, q Queue) (*Claim, error) {
	if scope := catalog.Queue(ctx); scope != "" && scope != q.Binding {
		return nil, d.Missing
	}
	if !device.MatchString(q.Binding) || o == "" || (q.Job != "" && !valid(q.Job)) {
		return nil, d.Invalid
	}
	c, _, err := s.claim(ctx, o, q.Binding, q.Job)
	if errors.Is(err, d.Missing) {
		return nil, nil
	}
	return c, err
}
func (s Service) claim(ctx context.Context, o, binding, jobID string) (*Claim, string, error) {
	e, err := s.Repo.Next(ctx, o, binding, jobID)
	if err != nil {
		return nil, "", err
	}
	n, step := e.Current()
	if n == nil || n.Binding != binding {
		return nil, "", d.Invalid
	}
	c := &Claim{LeaseKey: LeaseKey{Job: e.Job.ID, Operation: step.Operation, Lease: uuid.NewString()}, Reconcile: e.Lease != "", Node: *n, Inputs: step.Inputs}
	e.Job.Updated = time.Now().UTC()
	e.Job.Status = "running"
	step.Status = "running"
	step.Reconcile = c.Reconcile
	if c.Reconcile && n.VideoDefinition != "" {
		if err := s.Repo.ClearParts(ctx, e.Owner, e.Job.ID); err != nil {
			return nil, "", err
		}
	}
	e.Lease = c.Lease
	e.Expires = e.Job.Updated.Add(time.Minute)
	c.Expires = e.Expires
	return c, e.Owner, s.Repo.Save(ctx, e)
}

// Re-delivery changes the lease, never the operation. A caller must reconcile
// an interrupted external operation instead of submitting a second request.
func (s Service) active(ctx context.Context, o string, k LeaseKey, local bool) (d.Execution, error) {
	if !valid(k.Job) || !valid(k.Operation) || !valid(k.Lease) {
		return d.Execution{}, d.Invalid
	}
	e, err := s.Repo.Find(ctx, o, k.Job, true)
	if err != nil {
		return e, err
	}
	if e.Job.Status != "running" || e.Lease != k.Lease || !e.Expires.After(time.Now()) {
		return e, d.Stale
	}
	n, step := e.Current()
	if scope := catalog.Queue(ctx); scope != "" && (n == nil || scope != n.Binding) {
		return e, d.Stale
	}
	if n == nil || (n.Binding == "local") != local || step.Operation != k.Operation {
		return e, d.Stale
	}
	return e, nil
}
func (s Service) Renew(ctx context.Context, o string, k LeaseKey) (*Claim, error) {
	e, err := s.active(ctx, o, k, false)
	if err != nil {
		return nil, err
	}
	e.Job.Updated = time.Now().UTC()
	e.Expires = e.Job.Updated.Add(time.Minute)
	n, step := e.Current()
	return &Claim{LeaseKey: k, Expires: e.Expires, Reconcile: step.Reconcile, Node: *n, Inputs: step.Inputs}, s.Repo.Save(ctx, e)
}
func (s Service) Complete(ctx context.Context, o string, in Receipt) (d.Job, error) {
	if in.Video != nil {
		if in.Failed || in.Content != "" || in.EvidenceKind != "" {
			return d.Job{}, d.Invalid
		}
		return s.deliverVideo(ctx, o, in)
	}
	if in.Failed == (in.Content != "") || in.Failed && in.EvidenceKind != "" {
		return d.Job{}, d.Invalid
	}
	var data []byte
	var err error
	failure := "worker_failed"
	if !in.Failed {
		data, err = decode(in.Content)
		if err != nil {
			return d.Job{}, err
		}
		failure = ""
	}
	return s.complete(ctx, o, in.LeaseKey, data, failure, in.EvidenceKind, false)
}
func (s Service) complete(ctx context.Context, o string, k LeaseKey, data []byte, failure, evidence string, local bool) (d.Job, error) {
	e, err := s.active(ctx, o, k, local)
	if err != nil {
		return d.Job{}, err
	}
	n, step := e.Current()
	e.Job.Updated = time.Now().UTC()
	if n.VideoDefinition != "" {
		if failure == "" {
			return d.Job{}, d.Invalid
		}
		if err = s.Repo.ClearParts(ctx, o, k.Job); err != nil {
			return d.Job{}, err
		}
	}
	if failure != "" {
		if err = e.Stop("failed", failure); err != nil {
			return d.Job{}, err
		}
	} else {
		// Only the frozen signature may establish the kind of evidence.
		result := d.Resource{Definition: n.Definition, Name: n.Key, Job: e.Job.ID, Node: n.Key, Port: "image"}
		switch {
		case n.InteractiveImage && n.AutomaticImage:
			return d.Job{}, d.Invalid
		case n.InteractiveImage:
			result.EvidenceKind = d.UserSelection
		case n.AutomaticImage:
			result.EvidenceKind = d.WorkerGenerated
		}
		if evidence != result.EvidenceKind {
			return d.Job{}, d.Invalid
		}
		r, err := s.store(ctx, o, result, data)
		if err != nil {
			return d.Job{}, err
		}
		for port, src := range step.Inputs {
			edge := d.Edge{Job: e.Job.ID, Node: n.Key, InputPort: port, Input: src, OutputPort: r.Port, Output: r.ID}
			if err = s.Repo.AddEdge(ctx, o, edge); err != nil {
				return d.Job{}, err
			}
		}
		step.Status = "succeeded"
		step.Outputs = map[string]string{"image": r.ID}
		if err = e.Ready(); err != nil {
			return d.Job{}, err
		}
	}
	return e.Job, s.Repo.Save(ctx, e)
}

type Transactions interface {
	RunInTx(context.Context, func(context.Context) error) error
}

// Start runs one bounded local worker. Database leases also support restart and
// multiple processes. Expired local operations can safely recompute an image.
func Start(ctx context.Context, tx Transactions, repo d.Repository) {
	s := Service{Repo: repo}
	go func() {
		for ctx.Err() == nil {
			child, cancel := context.WithTimeout(ctx, 45*time.Second)
			err := s.RunOnce(child, tx)
			cancel()
			if err == nil {
				continue
			}
			delay := 250 * time.Millisecond
			if !errors.Is(err, d.Missing) && !errors.Is(err, d.Stale) && ctx.Err() == nil {
				slog.ErrorContext(ctx, "local workflow worker failed", "cause_type", fmt.Sprintf("%T", err))
				delay = 2 * time.Second
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(delay):
			}
		}
	}()
}

// RunOnce leases and executes one local step, or returns d.Missing on an empty queue.
func (s Service) RunOnce(ctx context.Context, tx Transactions) error {
	var claim *Claim
	var o string
	err := tx.RunInTx(ctx, func(ctx context.Context) error {
		var err error
		claim, o, err = s.claim(ctx, "", "local", "")
		return err
	})
	if err != nil {
		return err
	}
	res, err := s.Repo.Resource(ctx, o, claim.Inputs["image"], true)
	if err != nil {
		return err
	}
	data, err := transform(claim.Node, res.Content)
	failure := ""
	if errors.Is(err, d.TooLarge) {
		failure = "image_too_large"
	} else if err != nil {
		failure = "transform_failed"
	}
	return tx.RunInTx(ctx, func(ctx context.Context) error {
		_, err := s.complete(ctx, o, claim.LeaseKey, data, failure, "", true)
		return err
	})
}
