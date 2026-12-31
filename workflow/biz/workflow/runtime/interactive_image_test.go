package runtime

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/gif"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"media_agent/workflow/biz/domain/draft"
	d "media_agent/workflow/biz/domain/runtime"
)

type imageFixture struct {
	d.Repository
	cap    draft.Capability
	res    d.Resource
	record d.Execution
	plan   []byte
}

func (f *imageFixture) Capability(context.Context, string, string) (draft.Capability, error) {
	return f.cap, nil
}
func (f *imageFixture) Definition(_ context.Context, owner, def string) error {
	if owner != "sam" || def != f.cap.DefinitionID {
		return d.Missing
	}
	return nil
}
func (f *imageFixture) Resource(_ context.Context, owner, id string, _ bool) (d.Resource, error) {
	if owner != "sam" || id != f.res.ID {
		return d.Resource{}, d.Missing
	}
	return f.res, nil
}
func (f *imageFixture) Enqueue(_ context.Context, e d.Execution, snapshot []byte) error {
	f.record = e
	f.plan = snapshot
	return nil
}
func (f *imageFixture) Find(context.Context, string, string, bool) (d.Execution, error) {
	return f.record, nil
}
func newImageFixture() *imageFixture {
	def := id()
	return &imageFixture{
		cap: draft.Capability{Key: "example.image", DefinitionID: def, Ports: []string{"images"}, Binding: "pull:device", InteractiveImage: true},
		res: d.Resource{ID: id(), Definition: def, Mime: "image/jpeg"},
	}
}

func TestDirectImageInputsAndSnapshot(t *testing.T) {
	for _, automatic := range []bool{false, true} {
		verifyImageInputsAndSnapshot(t, automatic)
	}
}

func verifyImageInputsAndSnapshot(t *testing.T, automatic bool) {
	t.Helper()
	ctx := t.Context()
	f := newImageFixture()
	f.cap.InteractiveImage, f.cap.AutomaticImage = !automatic, automatic
	s := Service{Repo: f}
	in := Invocation{Capability: f.cap.Key}
	in.Inputs.Images = []string{}
	for _, prompt := range []string{"", "  ", "a\x00b", strings.Repeat("杯", 7501)} {
		in.Inputs.Prompt = prompt
		_, err := s.Invoke(ctx, "sam", in, f)
		require.ErrorIs(t, err, d.Invalid)
	}
	in.Inputs.Prompt = strings.Repeat("杯", 7500)
	_, err := s.Invoke(ctx, "other", in, f)
	require.ErrorIs(t, err, d.Missing)
	job, err := s.Invoke(ctx, "sam", in, f)
	require.NoError(t, err)
	require.Equal(t, map[string]string{}, job.Inputs)
	var plan d.Plan
	require.NoError(t, json.Unmarshal(f.plan, &plan))
	require.Equal(t, !automatic, plan.Nodes[0].InteractiveImage)
	require.Equal(t, automatic, plan.Nodes[0].AutomaticImage)
	require.Equal(t, in.Inputs.Prompt, plan.Nodes[0].Prompt)
	require.Equal(t, f.cap.DefinitionID, plan.Nodes[0].Definition)
	in.Inputs.Images = nil
	_, err = s.Invoke(ctx, "sam", in, f)
	require.ErrorIs(t, err, d.Invalid)
	in.Inputs.Images = []string{f.res.ID, f.res.ID, f.res.ID, f.res.ID, f.res.ID}
	_, err = s.Invoke(ctx, "sam", in, f)
	require.ErrorIs(t, err, d.Invalid)
	in.Inputs.Images = in.Inputs.Images[:4]
	_, err = s.Invoke(ctx, "sam", in, f)
	require.NoError(t, err)
	f.res.Mime = "image/gif"
	_, err = s.Invoke(ctx, "sam", in, f)
	require.ErrorIs(t, err, d.BadImage)
	f.res.Mime = "image/png"
	f.res.Definition = id()
	_, err = s.Invoke(ctx, "sam", in, f)
	require.ErrorIs(t, err, d.Mismatch)

	// A prompt or missing operands must not become valid for a transform.
	in.Capability = "builtin.copy"
	in.Inputs.Images = in.Inputs.Images[:1]
	_, err = s.Invoke(ctx, "sam", in, f)
	require.ErrorIs(t, err, d.Invalid)
	in.Inputs.Prompt = ""
	in.Inputs.Images = []string{}
	_, err = s.Invoke(ctx, "sam", in, f)
	require.ErrorIs(t, err, d.Invalid)
}

func TestEvidenceBoundToSignature(t *testing.T) {
	ctx := t.Context()
	f := newImageFixture()
	s := Service{Repo: f}
	in := Invocation{Capability: f.cap.Key}
	in.Inputs.Prompt = "blue cup"
	in.Inputs.Images = []string{}
	job, err := s.Invoke(ctx, "sam", in, f)
	require.NoError(t, err)
	f.record.Lease = id()
	f.record.Expires = time.Now().Add(time.Minute)
	f.record.Job.Status = "running"
	r := Receipt{LeaseKey: LeaseKey{Job: job.ID, Operation: job.Steps[0].Operation, Lease: f.record.Lease}, Content: base64.StdEncoding.EncodeToString(source(t))}
	for _, kind := range []string{"", "verified_provider", d.WorkerGenerated} {
		r.EvidenceKind = kind
		_, err = s.Complete(ctx, "sam", r)
		require.ErrorIs(t, err, d.Invalid)
	}
	r.EvidenceKind = d.UserSelection
	f.record.Plan.Nodes[0].InteractiveImage = false
	f.record.Plan.Nodes[0].AutomaticImage = true
	_, err = s.Complete(ctx, "sam", r)
	require.ErrorIs(t, err, d.Invalid)
	f.record.Plan.Nodes[0].AutomaticImage = false
	_, err = s.Complete(ctx, "sam", r)
	require.ErrorIs(t, err, d.Invalid)
	r.Content = ""
	r.Failed = true
	_, err = s.Complete(ctx, "sam", r)
	require.ErrorIs(t, err, d.Invalid)
}

func TestDirectImagesRejectGIF(t *testing.T) {
	var buf bytes.Buffer
	require.NoError(t, gif.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 1, 1)), nil))
	for _, evidence := range []string{d.UserSelection, d.WorkerGenerated} {
		_, err := (Service{}).store(t.Context(), "sam", d.Resource{EvidenceKind: evidence}, buf.Bytes())
		require.ErrorIs(t, err, d.BadImage)
	}
}
