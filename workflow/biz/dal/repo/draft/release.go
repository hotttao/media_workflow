package draft

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"media_agent/workflow/biz/dal"
	domain "media_agent/workflow/biz/domain/draft"
)

const fields = "version_id,workflow_id,name,revision,status,digest,created_at,retired_at,COALESCE(plan->'nodes'->0->>'definition_id','')"

func scanRelease(row interface{ Scan(...any) error }, withPlan bool) (domain.Release, error) {
	var r domain.Release
	var raw []byte
	dest := []any{&r.VersionID, &r.WorkflowID, &r.Name, &r.Revision, &r.Status, &r.Digest, &r.CreatedAt, &r.RetiredAt, &r.DefinitionID}
	if withPlan {
		dest = append(dest, &raw)
	}
	if err := row.Scan(dest...); errors.Is(err, sql.ErrNoRows) {
		return r, domain.ErrNotFound
	} else if err != nil {
		return r, err
	}
	if withPlan {
		if err := json.Unmarshal(raw, &r.Plan); err != nil {
			return r, err
		}
	}
	return r, nil
}

func (r *Repository) Publish(ctx context.Context, owner string, v domain.Release) (domain.Release, error) {
	db := dal.FromContext(ctx, r.db).WithContext(ctx)
	plan, err := json.Marshal(v.Plan)
	if err != nil {
		return domain.Release{}, err
	}
	// An alternate request key cannot create two executable entries for
	// the same revision. Retired snapshots remain immutable.
	row := db.Raw(`INSERT INTO catalog_releases(owner,version_id,workflow_id,name,revision,status,digest,plan)
        VALUES (?,?,?,?,?,'published',?,?::jsonb)
        ON CONFLICT (owner,workflow_id,revision) WHERE status='published' DO NOTHING RETURNING `+fields,
		owner, v.VersionID, v.WorkflowID, v.Name, v.Revision, v.Digest, string(plan)).Row()
	result, err := scanRelease(row, false)
	if !errors.Is(err, domain.ErrNotFound) {
		return result, err
	}
	return scanRelease(db.Raw("SELECT "+fields+" FROM catalog_releases WHERE owner=? AND workflow_id=? AND revision=? AND status='published'", owner, v.WorkflowID, v.Revision).Row(), false)
}

func (r *Repository) Retire(ctx context.Context, owner, id string) (domain.Release, error) {
	db := dal.FromContext(ctx, r.db).WithContext(ctx)
	return scanRelease(db.Raw(`UPDATE catalog_releases SET status='retired',retired_at=now()
      WHERE owner=? AND version_id=? AND status='published' RETURNING `+fields, owner, id).Row(), false)
}

func (r *Repository) Release(ctx context.Context, owner, id string) (domain.Release, error) {
	db := dal.FromContext(ctx, r.db).WithContext(ctx)
	return scanRelease(db.Raw("SELECT "+fields+",plan FROM catalog_releases WHERE owner=? AND version_id=?", owner, id).Row(), true)
}

func (r *Repository) History(ctx context.Context, owner, id, after string, limit int) ([]domain.Release, error) {
	db := dal.FromContext(ctx, r.db).WithContext(ctx)
	query := "SELECT " + fields + " FROM catalog_releases WHERE owner=?"
	args := []any{owner}
	if id != "" {
		query += " AND workflow_id=?"
		args = append(args, id)
	}
	if after != "" {
		query += " AND version_id>?"
		args = append(args, after)
	}
	rows, err := db.Raw(query+" ORDER BY version_id LIMIT ?", append(args, limit)...).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]domain.Release, 0, limit)
	for rows.Next() {
		item, err := scanRelease(rows, false)
		if err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}
