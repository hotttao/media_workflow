package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"image"
	"image/png"
	draftrepo "media_agent/workflow/biz/dal/repo/draft"
	"media_agent/workflow/biz/shared/catalog"
	engine "media_agent/workflow/biz/workflow/runtime"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"media_agent/workflow/biz/dal"
	repo "media_agent/workflow/biz/dal/repo/runtime"
	d "media_agent/workflow/biz/domain/runtime"
)

// The fixture uses one connection, a private search_path and a disposable schema.
func TestRuntimePostgres(t *testing.T) {
	dsn := os.Getenv("RUNTIME_TEST_DSN")
	if dsn == "" {
		t.Skip("set RUNTIME_TEST_DSN to run with PostgreSQL")
	}
	db, err := gorm.Open(postgres.Open(dsn))
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	defer pool.Close()
	pool.SetMaxOpenConns(1)
	schema := "runtime_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	require.NoError(t, db.Exec("CREATE SCHEMA "+schema).Error)
	defer func() { require.NoError(t, db.Exec("DROP SCHEMA "+schema+" CASCADE").Error) }()
	require.NoError(t, db.Exec("SET search_path TO "+schema).Error)
	migrate := func(path string) {
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		require.NoError(t, db.Exec(string(data)).Error)
	}
	paths, err := filepath.Glob("../../migrations/catalog/*.up.sql")
	require.NoError(t, err)
	for _, path := range paths {
		migrate(path)
	}
	const o = "demo"
	def, version := uuid.NewString(), uuid.NewString()
	require.NoError(t, db.Exec(`INSERT INTO catalog_definitions(owner,definition_id,key,root_message,descriptor_set,digest)
 VALUES(?,?,'sample','Image',?,repeat('a',64))`, o, def, []byte{1}).Error)
	nodes := []d.Node{
		{Key: "close", Definition: def, Capability: "builtin.crop", Binding: "local"},
		{Key: "roll", Definition: def, Capability: "builtin.rotate", Binding: "local", Links: []d.Link{{Port: "image", Source: "close", Output: "image"}}},
	}
	publish := func(v string, nodes []d.Node) {
		plan, err := json.Marshal(d.Plan{Nodes: nodes})
		require.NoError(t, err)
		require.NoError(t, db.Exec(`INSERT INTO catalog_releases(owner,workflow_id,name,revision,version_id,status,plan,digest)
  VALUES(?,?,'sample',1,?,'published',?::jsonb,repeat('a',64))`, o, uuid.NewString(), v, string(plan)).Error)
	}
	publish(version, nodes)
	ctx := t.Context()
	tx := dal.NewTxRunner(db)
	s := engine.Service{Repo: repo.New(db)}
	var fixture bytes.Buffer
	require.NoError(t, png.Encode(&fixture, image.NewNRGBA(image.Rect(0, 0, 8, 4))))
	img := base64.StdEncoding.EncodeToString(fixture.Bytes())
	submit := func(version, rid string) (d.Job, error) {
		in := engine.Submit{Version: version}
		in.Inputs.Image = rid
		return s.Submit(ctx, o, in)
	}
	root, err := s.Import(ctx, o, engine.Import{Definition: def, Content: img})
	require.NoError(t, err)
	_, err = s.Get(ctx, "other", engine.Read{ID: root.ID})
	require.ErrorIs(t, err, d.Missing)
	_, err = s.Retain(ctx, o, engine.Reference{ID: root.ID, Reference: "stable"})
	require.NoError(t, err)
	for range 2 {
		job, err := submit(version, root.ID)
		require.NoError(t, err)
		require.NoError(t, s.RunOnce(ctx, tx))
		require.NoError(t, s.RunOnce(ctx, tx))
		result, err := s.Job(ctx, o, engine.JobKey{ID: job.ID})
		require.NoError(t, err)
		require.Equal(t, "succeeded", result.Status)
		final, err := s.Get(ctx, o, engine.Read{ID: result.Outputs["image"], Content: true})
		require.NoError(t, err)
		require.NotEmpty(t, final.Content)
		require.Equal(t, 2, final.Width)
		require.Equal(t, 4, final.Height)
		history, err := s.Trace(ctx, o, engine.Trace{ID: final.ID})
		require.NoError(t, err)
		require.Len(t, history.Edges, 2)
		require.Equal(t, root.ID, history.Edges[1].Input)
		_, err = s.Retain(ctx, o, engine.Reference{ID: final.ID, Reference: "stable"})
		require.ErrorIs(t, err, d.Conflict)
	}
	trace, err := s.Trace(ctx, o, engine.Trace{ID: root.ID})
	require.NoError(t, err)
	require.Len(t, trace.Edges, 4)
	items, err := s.Resources(ctx, o, engine.ResourceFilter{Definition: def})
	require.NoError(t, err)
	require.Len(t, items.Items, 5)
	ext := uuid.NewString()
	q := engine.Queue{Binding: "pull:test"}
	publish(ext, []d.Node{{Key: "review", Binding: q.Binding, Definition: def, Capability: "custom"}})
	job, err := submit(ext, trace.Edges[0].Output)
	require.NoError(t, err)
	other, err := s.Claim(ctx, o, engine.Queue{Binding: q.Binding, Job: uuid.NewString()})
	require.NoError(t, err)
	require.Nil(t, other)
	wrong, err := s.Claim(ctx, "other", q)
	require.NoError(t, err)
	require.Nil(t, wrong)
	c, err := s.Claim(ctx, o, engine.Queue{Binding: q.Binding, Job: job.ID})
	require.NoError(t, err)
	require.NotNil(t, c)
	_, err = s.Renew(ctx, o, c.LeaseKey)
	require.NoError(t, err)
	require.NoError(t, db.Exec("UPDATE catalog_jobs SET expires_at=? WHERE job_id=?", time.Now().Add(-time.Hour), job.ID).Error)
	n, err := s.Claim(ctx, o, q)
	require.NoError(t, err)
	require.True(t, n.Reconcile)
	renewed, err := s.Renew(ctx, o, n.LeaseKey)
	require.NoError(t, err)
	require.True(t, renewed.Reconcile)
	require.Equal(t, c.Operation, n.Operation)
	require.NotEqual(t, c.Lease, n.Lease)
	_, err = s.Complete(ctx, o, engine.Receipt{LeaseKey: c.LeaseKey, Content: img})
	require.ErrorIs(t, err, d.Stale)
	_, err = s.Complete(ctx, o, engine.Receipt{LeaseKey: n.LeaseKey, Failed: true})
	require.NoError(t, err)
	next, err := s.Retry(ctx, o, engine.JobKey{ID: job.ID})
	require.NoError(t, err)
	require.Equal(t, job.ID, next.Retry)
	n, err = s.Claim(ctx, o, q)
	require.NoError(t, err)
	require.NotEqual(t, c.Operation, n.Operation)
	_, err = s.Cancel(ctx, o, engine.JobKey{ID: next.ID})
	require.NoError(t, err)
	_, err = s.Complete(ctx, o, engine.Receipt{LeaseKey: n.LeaseKey, Content: img})
	require.ErrorIs(t, err, d.Stale)
	_, err = s.Retry(ctx, o, engine.JobKey{ID: next.ID})
	require.NoError(t, err)
	n, err = s.Claim(ctx, o, q)
	require.NoError(t, err)
	// Simulate a failure after selecting the output but before receipt persistence.
	err = tx.RunInTx(ctx, func(ctx context.Context) error {
		_, err := s.Complete(ctx, o, engine.Receipt{LeaseKey: n.LeaseKey, Content: img})
		require.NoError(t, err)
		return context.Canceled
	})
	require.ErrorIs(t, err, context.Canceled)
	result, err := s.Complete(ctx, o, engine.Receipt{LeaseKey: n.LeaseKey, Content: img})
	require.NoError(t, err)
	trace, err = s.Trace(ctx, o, engine.Trace{ID: result.Outputs["image"]})
	require.NoError(t, err)
	require.Len(t, trace.Edges, 2)
	jobs, err := s.Jobs(ctx, o, engine.JobFilter{})
	require.NoError(t, err)
	require.Len(t, jobs.Items, 5)
	multi := uuid.NewString()
	publish(multi, []d.Node{
		{Key: "a", Definition: def, Binding: "local", Capability: "builtin.copy"},
		{Key: "b", Definition: def, Binding: "local", Capability: "builtin.flip"},
		{Key: "c", Definition: def, Binding: q.Binding, Capability: "join", Links: []d.Link{{Source: "a", Output: "image", Port: "left"}, {Source: "b", Output: "image", Port: "right"}}},
	})
	_, err = submit(multi, root.ID)
	require.NoError(t, err)
	require.NoError(t, s.RunOnce(ctx, tx))
	require.NoError(t, s.RunOnce(ctx, tx))
	n, err = s.Claim(ctx, o, q)
	require.NoError(t, err)
	require.Len(t, n.Inputs, 2)
	require.NotEqual(t, n.Inputs["left"], n.Inputs["right"])
	result, err = s.Complete(ctx, o, engine.Receipt{LeaseKey: n.LeaseKey, Content: img})
	require.NoError(t, err)
	trace, err = s.Trace(ctx, o, engine.Trace{ID: result.Outputs["image"], Direction: "upstream"})
	require.NoError(t, err)
	require.Len(t, trace.Edges, 4)
	require.Len(t, trace.Resources, 4)
	require.NoError(t, db.Exec("UPDATE catalog_releases SET status='retired',retired_at=now() WHERE version_id=?", multi).Error)
	_, err = submit(multi, root.ID)
	require.ErrorIs(t, err, d.Inactive)
	// Roll back only the direct jobs before exercising the guarded downgrade.
	require.ErrorIs(t, db.Transaction(func(testDB *gorm.DB) error {
		verifyDirectVideo(t, testDB, def, root.ID)
		verifyDirectImage(t, testDB, def, root.ID, img, d.UserSelection)
		verifyDirectImage(t, testDB, def, root.ID, img, d.WorkerGenerated)
		return d.Closed
	}), d.Closed)
	for i := len(paths) - 1; i >= 0; i-- {
		migrate(strings.Replace(paths[i], ".up.sql", ".down.sql", 1))
	}
}
func verifyDirectVideo(t *testing.T, db *gorm.DB, def, imageID string) {
	const o = "demo"
	ctx := t.Context()
	repo := repo.New(db)
	svc := engine.Service{Repo: repo}
	lib := draftrepo.New(db)
	video := uuid.NewString()
	require.NoError(t, db.Exec(`INSERT INTO catalog_definitions(owner,definition_id,key,root_message,descriptor_set,digest)
 VALUES(?,?,'film','Film',?,repeat('a',64))`, o, video, []byte{1}).Error)
	require.NoError(t, db.Exec(`INSERT INTO catalog_capabilities(owner,key,binding,ports,definition_id,video_definition_id) VALUES(?,'sample.video','pull:one','{images}',?,?)`, o, def, video).Error)
	image := engine.Invocation{Capability: "builtin.copy"}
	image.Inputs.Images = []string{imageID}
	simple, err := svc.Invoke(ctx, o, image, lib)
	require.NoError(t, err)
	require.True(t, simple.Direct)
	require.Empty(t, simple.Version)
	require.Equal(t, "queued", simple.Status)
	require.Equal(t, imageID, simple.Inputs["image"])
	_, err = svc.Cancel(ctx, o, engine.JobKey{ID: simple.ID})
	require.NoError(t, err)
	task := engine.Invocation{Capability: "sample.video"}
	task.Inputs.Images = []string{imageID, imageID}
	_, err = svc.Invoke(ctx, o, task, lib)
	require.ErrorIs(t, err, d.Invalid)
	task.Inputs.Prompt = "geometric shapes"
	_, err = svc.Invoke(ctx, "different", task, lib)
	require.ErrorIs(t, err, d.Missing)
	job, err := svc.Invoke(ctx, o, task, lib)
	require.NoError(t, err)
	require.Equal(t, "waiting", job.Status)
	device := catalog.WithQueue(ctx, "pull:one")
	other := catalog.WithQueue(ctx, "pull:two")
	q := engine.Queue{Binding: "pull:one", Job: job.ID}
	_, err = svc.Claim(other, o, q)
	require.ErrorIs(t, err, d.Missing)
	c, err := svc.Claim(device, o, q)
	require.NoError(t, err)
	require.Equal(t, task.Inputs.Prompt, c.Node.Prompt)
	require.Equal(t, imageID, c.Inputs["image_02"])
	_, err = svc.Get(other, o, engine.Read{ID: imageID, Lease: &c.LeaseKey})
	require.ErrorIs(t, err, d.Stale)
	_, err = svc.Pause(device, o, engine.Pause{LeaseKey: c.LeaseKey, Reason: "login_required"})
	require.NoError(t, err)
	_, err = svc.Renew(device, o, c.LeaseKey)
	require.ErrorIs(t, err, d.Stale)
	key := engine.JobKey{ID: job.ID}
	_, err = svc.Resume(ctx, o, key)
	require.NoError(t, err)
	c, err = svc.Claim(device, o, q)
	require.NoError(t, err)
	_, err = svc.Pause(device, o, engine.Pause{LeaseKey: c.LeaseKey, Reason: "result_unknown"})
	require.NoError(t, err)
	_, err = svc.Resume(ctx, o, key)
	require.ErrorIs(t, err, d.Closed)
	_, err = svc.Cancel(ctx, o, key)
	require.NoError(t, err)
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		return
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		return
	}
	path := filepath.Join(t.TempDir(), "test.mp4")
	require.NoError(t, exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=size=96x64:duration=0.4", "-c:v", "mpeg4", "-movflags", "+faststart", path).Run())
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	job, err = svc.Invoke(ctx, o, task, lib)
	require.NoError(t, err)
	q.Job = job.ID
	c, err = svc.Claim(device, o, q)
	require.NoError(t, err)
	// A faststart MP4 still has its dimensions and frame count after
	// truncation. A correctly hashed prefix must never become a resource.
	prefix := raw[:len(raw)-120]
	part := engine.Part{LeaseKey: c.LeaseKey, Content: base64.StdEncoding.EncodeToString(prefix)}
	_, err = svc.Stage(device, o, part)
	require.NoError(t, err)
	_, err = svc.Stage(device, o, part)
	require.NoError(t, err)
	part.Content = base64.StdEncoding.EncodeToString(raw)
	_, err = svc.Stage(device, o, part)
	require.ErrorIs(t, err, d.Conflict)
	_, err = svc.Complete(device, o, engine.Receipt{LeaseKey: c.LeaseKey, Video: &engine.VideoReceipt{SHA256: fmt.Sprintf("%x", sha256.Sum256(prefix)), Parts: 1}})
	require.ErrorIs(t, err, d.Invalid)
	_, err = svc.Pause(device, o, engine.Pause{LeaseKey: c.LeaseKey, Reason: "delivery_unknown"})
	require.NoError(t, err)
	job, err = svc.Invoke(ctx, o, task, lib)
	require.NoError(t, err)
	q.Job = job.ID
	c, err = svc.Claim(device, o, q)
	require.NoError(t, err)
	receipt := engine.Receipt{LeaseKey: c.LeaseKey, Video: &engine.VideoReceipt{SHA256: fmt.Sprintf("%x", sha256.Sum256(raw)), Parts: 2}}
	for i, b := range [][]byte{raw[:120], raw[120:]} {
		p := engine.Part{LeaseKey: c.LeaseKey, Index: i, Content: base64.StdEncoding.EncodeToString(b)}
		_, err = svc.Stage(other, o, p)
		require.ErrorIs(t, err, d.Stale)
		_, err = svc.Stage(device, o, p)
		require.NoError(t, err)
		if i == 0 {
			_, err = svc.Complete(device, o, receipt)
			require.ErrorIs(t, err, d.Invalid)
		}
	}
	done, err := svc.Complete(device, o, receipt)
	require.NoError(t, err)
	trace, err := svc.Trace(ctx, o, engine.Trace{ID: done.Outputs["video"], Direction: "upstream"})
	require.NoError(t, err)
	require.Len(t, trace.Edges, 2)
	require.Equal(t, "succeeded", done.Status)
	_, err = svc.Complete(device, o, receipt)
	require.ErrorIs(t, err, d.Stale)
}
