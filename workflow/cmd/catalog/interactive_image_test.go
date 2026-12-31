package main

import (
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	draftrepo "media_agent/workflow/biz/dal/repo/draft"
	repo "media_agent/workflow/biz/dal/repo/runtime"
	"media_agent/workflow/biz/domain/draft"
	d "media_agent/workflow/biz/domain/runtime"
	service "media_agent/workflow/biz/service/draft"
	"media_agent/workflow/biz/shared/catalog"
	engine "media_agent/workflow/biz/workflow/runtime"
)

// Exercise the real registration, snapshot, delivery and lineage records
// inside TestRuntimePostgres's disposable direct-job transaction.
func verifyDirectImage(t *testing.T, db *gorm.DB, def, ref, png, evidence string) {
	t.Helper()
	const owner = "demo"
	ctx := t.Context()
	svc := engine.Service{Repo: repo.New(db)}
	source := draftrepo.New(db)
	lib := service.Library{Repo: source}
	cap, err := lib.AddCapability(ctx, owner, draft.Capability{
		Key: "example." + evidence, Binding: "pull:" + evidence, DefinitionID: def,
		InteractiveImage: evidence == d.UserSelection, AutomaticImage: evidence == d.WorkerGenerated, Ports: []string{"images"},
	})
	require.NoError(t, err)
	page, err := lib.Capabilities(ctx, owner, draft.Filter{Query: cap.Key, Limit: 10})
	require.NoError(t, err)
	require.Equal(t, []draft.Capability{cap}, page.Items)
	require.Equal(t, "image", cap.Output)
	require.True(t, cap.ImageInputs.PromptRequired)
	require.Equal(t, 4, cap.ImageInputs.MaxImages)
	device := catalog.WithQueue(ctx, cap.Binding)
	other := catalog.WithQueue(ctx, "pull:other")
	in := engine.Invocation{Capability: cap.Key}
	in.Inputs.Prompt = "toy cup"
	second, err := svc.Import(ctx, owner, engine.Import{Definition: def, Content: png})
	require.NoError(t, err)
	for _, refs := range [][]string{{}, {second.ID, ref, second.ID, ref}} {
		in.Inputs.Images = refs
		j, err := svc.Invoke(ctx, owner, in, source)
		require.NoError(t, err)
		require.Equal(t, "waiting", j.Status)
		q := engine.Queue{Binding: cap.Binding, Job: j.ID}
		_, err = svc.Claim(other, owner, q)
		require.ErrorIs(t, err, d.Missing)
		c, err := svc.Claim(device, owner, q)
		require.NoError(t, err)
		require.NotNil(t, c)
		require.Equal(t, cap.InteractiveImage, c.Node.InteractiveImage)
		require.Equal(t, cap.AutomaticImage, c.Node.AutomaticImage)
		require.Equal(t, in.Inputs.Prompt, c.Node.Prompt)
		require.NotNil(t, c.Inputs)
		require.Len(t, c.Inputs, len(refs))
		if len(refs) == 0 {
			_, err = svc.Pause(device, owner, engine.Pause{LeaseKey: c.LeaseKey, Reason: "login_required"})
			require.NoError(t, err)
			_, err = svc.Resume(ctx, owner, engine.JobKey{ID: j.ID})
			require.NoError(t, err)
			next, err := svc.Claim(device, owner, q)
			require.NoError(t, err)
			require.NotNil(t, next)
			require.Equal(t, c.Operation, next.Operation)
			require.NotEqual(t, c.Lease, next.Lease)
			c = next
		} else {
			require.Equal(t, second.ID, c.Inputs["image_01"])
			require.Equal(t, ref, c.Inputs["image_02"])
		}
		receipt := engine.Receipt{LeaseKey: c.LeaseKey, Content: png}
		_, err = svc.Complete(device, owner, receipt)
		require.ErrorIs(t, err, d.Invalid)
		receipt.EvidenceKind = d.WorkerGenerated
		if cap.AutomaticImage {
			receipt.EvidenceKind = d.UserSelection
		}
		_, err = svc.Complete(device, owner, receipt)
		require.ErrorIs(t, err, d.Invalid)
		receipt.EvidenceKind = evidence
		_, err = svc.Complete(other, owner, receipt)
		require.ErrorIs(t, err, d.Stale)
		job, err := svc.Complete(device, owner, receipt)
		require.NoError(t, err)
		require.Equal(t, "succeeded", job.Status)
		image, err := svc.Get(ctx, owner, engine.Read{ID: job.Outputs["image"]})
		require.NoError(t, err)
		require.Equal(t, j.ID, image.Job)
		require.Equal(t, evidence, image.EvidenceKind)
		history, err := svc.Trace(ctx, owner, engine.Trace{ID: image.ID, Direction: "upstream"})
		require.NoError(t, err)
		require.Equal(t, image, history.Resources[0])
		require.Len(t, history.Edges, len(refs))
		for i, id := range refs {
			require.Equal(t, id, history.Edges[i].Input)
		}
	}

	job, err := svc.Invoke(ctx, owner, in, source)
	require.NoError(t, err)
	require.NoError(t, lib.RetireCapability(ctx, owner, cap.Key, true))
	_, err = svc.Invoke(ctx, owner, in, source)
	require.ErrorIs(t, err, d.Missing)
	q := engine.Queue{Binding: cap.Binding, Job: job.ID}
	c, err := svc.Claim(device, owner, q)
	require.NoError(t, err)
	require.NotNil(t, c)
	require.Equal(t, cap.InteractiveImage, c.Node.InteractiveImage)
	require.Equal(t, cap.AutomaticImage, c.Node.AutomaticImage)
	require.NoError(t, db.Exec("UPDATE catalog_jobs SET expires_at=now() - interval '1 minute' WHERE job_id=?", job.ID).Error)
	reclaimed, err := svc.Claim(device, owner, q)
	require.NoError(t, err)
	require.NotNil(t, reclaimed)
	require.True(t, reclaimed.Reconcile)
	require.Equal(t, c.Operation, reclaimed.Operation)
	paused, err := svc.Pause(device, owner, engine.Pause{LeaseKey: reclaimed.LeaseKey, Reason: "browser_unavailable"})
	require.NoError(t, err)
	require.Equal(t, "result_unknown", paused.Error)
	_, err = svc.Resume(ctx, owner, engine.JobKey{ID: job.ID})
	require.ErrorIs(t, err, d.Closed)
	_, err = svc.Cancel(ctx, owner, engine.JobKey{ID: job.ID})
	require.NoError(t, err)
	_, err = svc.Complete(device, owner, engine.Receipt{LeaseKey: reclaimed.LeaseKey, Content: png, EvidenceKind: evidence})
	require.ErrorIs(t, err, d.Stale)
}
