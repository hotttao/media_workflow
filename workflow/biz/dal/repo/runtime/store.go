// Package runtime stores job transitions, immutable artifacts and their lineage.
// All writes participate in the caller's transaction, including MCP receipts.
package runtime

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"media_agent/workflow/biz/dal"
	d "media_agent/workflow/biz/domain/runtime"
)

type repository struct{ db *gorm.DB }

func New(db *gorm.DB) d.Repository { return &repository{db} }
func (r *repository) tx(ctx context.Context) *gorm.DB {
	return dal.FromContext(ctx, r.db).WithContext(ctx)
}
func found(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return d.Missing
	}
	return err
}
func (r *repository) Definition(ctx context.Context, o, id string) error {
	var n int
	return found(r.tx(ctx).Raw("SELECT 1 FROM catalog_definitions WHERE owner=? AND definition_id=?", o, id).Row().Scan(&n))
}
func (r *repository) Resource(ctx context.Context, o, id string, content bool) (d.Resource, error) {
	var res d.Resource
	var raw, data []byte
	err := r.tx(ctx).Raw("SELECT metadata, CASE WHEN ? THEN content END FROM catalog_resources WHERE owner=? AND resource_id=?", content, o, id).Row().Scan(&raw, &data)
	if err != nil {
		return res, found(err)
	}
	if err = json.Unmarshal(raw, &res); err != nil {
		return res, err
	}
	res.Content = data
	return res, nil
}
func (r *repository) Insert(ctx context.Context, o string, res d.Resource, data []byte) error {
	res.Content = nil
	raw, err := json.Marshal(res)
	if err != nil {
		return err
	}
	return r.tx(ctx).Exec(`INSERT INTO catalog_resources(owner,resource_id,definition_id,job_id,node_key,port,metadata,content)
 VALUES(?,?,?,NULLIF(?,'')::uuid,NULLIF(?,''),NULLIF(?,''),?::jsonb,?)`, o, res.ID, res.Definition, res.Job, res.Node, res.Port, string(raw), data).Error
}
func (r *repository) Retain(ctx context.Context, o, id, ref string) error {
	result := r.tx(ctx).Exec(`INSERT INTO catalog_resource_refs(owner,resource_id,reference) VALUES(?,?,?)
 ON CONFLICT(owner,reference) DO UPDATE SET reference=excluded.reference
 WHERE catalog_resource_refs.resource_id=excluded.resource_id`, o, id, ref)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return d.Conflict
	}
	return nil
}
func (r *repository) Unretain(ctx context.Context, o, id, ref string) error {
	return r.tx(ctx).Exec("DELETE FROM catalog_resource_refs WHERE owner=? AND resource_id=? AND reference=?", o, id, ref).Error
}
func page[T any](result *gorm.DB) ([]T, error) {
	rows, err := result.Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		var data []byte
		var val T
		if err = rows.Scan(&data); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(data, &val); err != nil {
			return nil, err
		}
		out = append(out, val)
	}
	return out, rows.Err()
}
func (r *repository) Resources(ctx context.Context, o, def, after string, limit int) ([]d.Resource, error) {
	q := r.tx(ctx).Table("catalog_resources").Select("metadata").Where("owner=?", o)
	if def != "" {
		q = q.Where("definition_id=?", def)
	}
	if after != "" {
		q = q.Where("resource_id < ?", after)
	}
	return page[d.Resource](q.Order("resource_id desc").Limit(limit))
}
func (r *repository) Jobs(ctx context.Context, o, version, after string, limit int) ([]d.Job, error) {
	q := r.tx(ctx).Table("catalog_jobs").Select("state").Where("owner=?", o)
	if version != "" {
		q = q.Where("version_id=?", version)
	}
	if after != "" {
		q = q.Where("job_id < ?", after)
	}
	return page[d.Job](q.Order("job_id desc").Limit(limit))
}
func (r *repository) AddEdge(ctx context.Context, o string, e d.Edge) error {
	return r.tx(ctx).Exec(`INSERT INTO catalog_edges(owner,job_id,node_key,input_port,input_resource_id,output_port,output_resource_id)
 VALUES(?,?,?,?,?,?,?)`, o, e.Job, e.Node, e.InputPort, e.Input, e.OutputPort, e.Output).Error
}
func (r *repository) Edges(ctx context.Context, o string, ids []string, up bool, limit int) ([]d.Edge, error) {
	col := "input_resource_id"
	if up {
		col = "output_resource_id"
	}
	rows, err := r.tx(ctx).Raw(`SELECT job_id,node_key,input_port,input_resource_id,output_port,output_resource_id FROM catalog_edges
 WHERE owner=? AND `+col+` IN ? ORDER BY job_id,node_key,input_port,output_port LIMIT ?`, o, ids, limit).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var edges []d.Edge
	for rows.Next() {
		var e d.Edge
		if err = rows.Scan(&e.Job, &e.Node, &e.InputPort, &e.Input, &e.OutputPort, &e.Output); err != nil {
			return nil, err
		}
		edges = append(edges, e)
	}
	return edges, rows.Err()
}
func (r *repository) Release(ctx context.Context, o, version string) (d.Release, error) {
	var v d.Release
	err := r.tx(ctx).Raw("SELECT workflow_id,name,digest,status,plan FROM catalog_releases WHERE owner=? AND version_id=? FOR SHARE", o, version).Row().Scan(&v.Workflow, &v.Name, &v.Digest, &v.Status, &v.Snapshot)
	if err != nil {
		return v, found(err)
	}
	err = json.Unmarshal(v.Snapshot, &v.Plan)
	return v, err
}
func (r *repository) Enqueue(ctx context.Context, e d.Execution, snapshot []byte) error {
	raw, err := json.Marshal(e.Job)
	if err != nil {
		return err
	}
	return r.tx(ctx).Exec(`INSERT INTO catalog_jobs(owner,job_id,version_id,state,snapshot,binding)
 VALUES(?,?,NULLIF(?,'')::uuid,?::jsonb,?::jsonb,?)`, e.Owner, e.Job.ID, e.Job.Version, string(raw), string(snapshot), e.Binding()).Error
}

const jobQuery = "SELECT owner,state,snapshot,COALESCE(lease_id::text,''),expires_at FROM catalog_jobs WHERE "

func load(row *sql.Row) (d.Execution, error) {
	var e d.Execution
	var state, plan []byte
	var expires sql.NullTime
	if err := row.Scan(&e.Owner, &state, &plan, &e.Lease, &expires); err != nil {
		return e, found(err)
	}
	e.Expires = expires.Time
	if err := json.Unmarshal(state, &e.Job); err != nil {
		return e, err
	}
	if err := json.Unmarshal(plan, &e.Plan); err != nil {
		return e, err
	}
	if len(e.Plan.Nodes) != len(e.Job.Steps) && e.Job.Version != "" {
		return e, d.Invalid
	}
	return e, nil
}
func (r *repository) Find(ctx context.Context, o, id string, lock bool) (d.Execution, error) {
	q := jobQuery + "owner=? AND job_id=?"
	if lock {
		q += " FOR UPDATE"
	}
	return load(r.tx(ctx).Raw(q, o, id).Row())
}
func (r *repository) Next(ctx context.Context, o, binding, jobID string) (d.Execution, error) {
	q := jobQuery + "binding=? AND (expires_at IS NULL OR expires_at<=clock_timestamp())"
	args := []any{binding}
	if jobID != "" {
		q += " AND job_id=?"
		args = append(args, jobID)
	}
	if o != "" {
		q += " AND owner=?"
		args = append(args, o)
	}
	q += " ORDER BY changed_at,job_id LIMIT 1 FOR UPDATE SKIP LOCKED"
	return load(r.tx(ctx).Raw(q, args...).Row())
}
func (r *repository) Save(ctx context.Context, e d.Execution) error {
	raw, err := json.Marshal(e.Job)
	if err != nil {
		return err
	}
	var expires any
	if e.Lease != "" {
		expires = e.Expires
	}
	return r.tx(ctx).Exec(`UPDATE catalog_jobs SET state=?::jsonb,binding=?,lease_id=NULLIF(?,'')::uuid,expires_at=?,changed_at=clock_timestamp() WHERE owner=? AND job_id=?`, string(raw), e.Binding(), e.Lease, expires, e.Owner, e.Job.ID).Error
}
