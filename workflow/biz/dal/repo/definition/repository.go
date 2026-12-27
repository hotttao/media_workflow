package definition

import (
	"context"
	"database/sql"
	"errors"

	"github.com/lib/pq"
	"gorm.io/gorm"

	"media_agent/workflow/biz/dal"
	domain "media_agent/workflow/biz/domain/definition"
)

type Repository struct{ db *gorm.DB }

func New(db *gorm.DB) *Repository { return &Repository{db: db} }

func (r *Repository) tx(ctx context.Context) *gorm.DB {
	return dal.FromContext(ctx, r.db).WithContext(ctx)
}

const selectCurrent = `SELECT definition_id, key, root_message, digest, descriptor_set FROM catalog_definitions WHERE owner = ?`

func (r *Repository) ByKey(ctx context.Context, owner, key string) (domain.Definition, error) {
	return readDefinition(r.tx(ctx).Raw(selectCurrent+" AND key = ?", owner, key).Row())
}

func (r *Repository) Get(ctx context.Context, owner, id string) (domain.Definition, error) {
	return readDefinition(r.tx(ctx).Raw(selectCurrent+" AND definition_id = ?", owner, id).Row())
}

func readDefinition(row *sql.Row) (domain.Definition, error) {
	var d domain.Definition
	err := row.Scan(&d.ID, &d.Key, &d.RootMessage, &d.Digest, &d.DescriptorSet)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Definition{}, domain.ErrNotFound
	}
	return d, err
}

func (r *Repository) List(ctx context.Context, owner, after string, limit int) ([]domain.Definition, error) {
	query := `SELECT definition_id, key, root_message, digest FROM catalog_definitions WHERE owner = ?`
	args := []any{owner}
	if after != "" {
		query += " AND definition_id > ?"
		args = append(args, after)
	}
	rows, err := r.tx(ctx).Raw(query+" ORDER BY definition_id LIMIT ?", append(args, limit)...).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]domain.Definition, 0, limit)
	for rows.Next() {
		var d domain.Definition
		if err := rows.Scan(&d.ID, &d.Key, &d.RootMessage, &d.Digest); err != nil {
			return nil, err
		}
		result = append(result, d)
	}
	return result, rows.Err()
}

func (r *Repository) Insert(ctx context.Context, owner string, d domain.Definition) error {
	return r.tx(ctx).Exec(`INSERT INTO catalog_definitions (owner,definition_id,key,root_message,descriptor_set,digest)
        VALUES (?,?,?,?,?,?)`, owner, d.ID, d.Key, d.RootMessage, d.DescriptorSet, d.Digest).Error
}

func (r *Repository) References(ctx context.Context, owner, id string) ([]domain.Reference, error) {
	// Inspect the source documents, not the rebuildable draft index. A
	// whole image port conservatively depends on the complete declaration.
	rows, err := r.tx(ctx).Raw(`
        WITH documents AS (
            SELECT workflow_id, draft AS document, 'draft' AS kind, '' AS version
            FROM catalog_workflows WHERE owner=?
            UNION ALL
            SELECT workflow_id, plan, 'executable', version_id::text
            FROM catalog_releases WHERE owner=? AND status='published'
        ), refs AS (
            SELECT d.workflow_id,n.key AS node_key,i.port,d.kind,i.path,coalesce(i.usage,'input') AS usage,d.version
            FROM documents d
            CROSS JOIN LATERAL jsonb_to_recordset(d.document->'nodes') AS n(key text,inputs jsonb,definition_id uuid)
            CROSS JOIN LATERAL (
                SELECT port, definition_id, path, usage FROM jsonb_to_recordset(n.inputs)
                    AS x(port text,definition_id uuid,path integer[],usage text)
                UNION ALL SELECT 'image',n.definition_id,ARRAY[]::integer[],'output'
            ) AS i
            WHERE i.definition_id=?
            UNION ALL
            SELECT workflow_id,node_key,port,kind,path,'input','' FROM catalog_field_refs
            WHERE owner=? AND definition_id=? AND kind IN ('publishing','executable')
        )
        SELECT w.workflow_id,w.name,w.revision,refs.node_key,refs.port,refs.kind,refs.path::text,refs.usage,refs.version,
            ARRAY(SELECT version_id::text FROM catalog_releases r
                WHERE r.owner=w.owner AND r.workflow_id=w.workflow_id AND status='published' ORDER BY version_id)
        FROM refs JOIN catalog_workflows w ON w.workflow_id=refs.workflow_id AND w.owner=?
        ORDER BY w.workflow_id,refs.node_key,refs.port,refs.kind,refs.path,refs.version`,
		owner, owner, id, owner, id, owner).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []domain.Reference
	for rows.Next() {
		var ref domain.Reference
		if err := rows.Scan(&ref.WorkflowID, &ref.WorkflowName, &ref.Revision, &ref.NodeKey, &ref.Port, &ref.Kind, (*pq.Int32Array)(&ref.Path), &ref.Usage, &ref.VersionID, (*pq.StringArray)(&ref.ActiveVersions)); err != nil {
			return nil, err
		}
		result = append(result, ref)
	}
	return result, rows.Err()
}

func (r *Repository) Update(ctx context.Context, owner, expectedDigest string, next domain.Definition) error {
	result := r.tx(ctx).Exec(`UPDATE catalog_definitions SET descriptor_set = ?, digest = ?
        WHERE owner = ? AND definition_id = ? AND digest = ?`, next.DescriptorSet, next.Digest, owner, next.ID, expectedDigest)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return domain.ErrRevision
	}
	return nil
}

// DeleteWorkflow participates in the owner-locked field edit. Unknown
// external publication records must be withdrawn by their own publisher.
func (r *Repository) DeleteWorkflow(ctx context.Context, owner, id string, revision int64) error {
	db := r.tx(ctx)
	if err := db.Exec("UPDATE catalog_releases SET status='retired', retired_at=now() WHERE owner=? AND workflow_id=? AND status='published'", owner, id).Error; err != nil {
		return err
	}
	if err := db.Exec("DELETE FROM catalog_field_refs WHERE owner=? AND workflow_id=? AND kind='draft'", owner, id).Error; err != nil {
		return err
	}
	deleted := db.Exec(`DELETE FROM catalog_workflows WHERE owner=? AND workflow_id=? AND revision=?
        AND NOT EXISTS (SELECT 1 FROM catalog_field_refs WHERE owner=? AND workflow_id=?)`, owner, id, revision, owner, id)
	if deleted.Error != nil {
		return deleted.Error
	}
	if deleted.RowsAffected != 1 {
		return domain.ErrRevision
	}
	return nil
}
