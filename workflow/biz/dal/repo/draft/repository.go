package draft

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"gorm.io/gorm"

	"media_agent/workflow/biz/dal"
	domain "media_agent/workflow/biz/domain/draft"
)

type Repository struct{ db *gorm.DB }

func New(db *gorm.DB) *Repository { return &Repository{db: db} }

type graph struct {
	Nodes []domain.Node `json:"nodes"`
}

func (r *Repository) Get(ctx context.Context, owner, id string) (domain.Draft, error) {
	db := dal.FromContext(ctx, r.db).WithContext(ctx)
	var d domain.Draft
	var raw []byte
	err := db.Raw(`SELECT workflow_id, name, revision, draft FROM catalog_workflows
        WHERE owner = ? AND workflow_id = ?`, owner, id).Row().Scan(&d.WorkflowID, &d.Name, &d.Revision, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Draft{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Draft{}, fmt.Errorf("read workflow draft: %w", err)
	}
	var g graph
	if err := json.Unmarshal(raw, &g); err != nil {
		return domain.Draft{}, fmt.Errorf("decode stored draft: %w", err)
	}
	d.Nodes = g.Nodes
	return d, nil
}

func (r *Repository) Definition(ctx context.Context, owner, id string) (string, []byte, error) {
	db := dal.FromContext(ctx, r.db).WithContext(ctx)
	var root string
	var raw []byte
	err := db.Raw(`SELECT root_message, descriptor_set FROM catalog_definitions
        WHERE owner = ? AND definition_id = ?`, owner, id).Row().Scan(&root, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, domain.ErrNotFound
	}
	if err != nil {
		return "", nil, fmt.Errorf("read workflow input definition: %w", err)
	}
	return root, raw, nil
}

// Save uses the caller's transaction. Rebuild references from the exact JSON
// stored in the graph, including empty integer arrays for whole messages.
func (r *Repository) Save(ctx context.Context, owner string, next domain.Draft) error {
	db := dal.FromContext(ctx, r.db).WithContext(ctx)
	raw, err := json.Marshal(graph{Nodes: next.Nodes})
	if err != nil {
		return fmt.Errorf("encode draft: %w", err)
	}
	if next.Revision == 1 {
		if err := db.Exec(`INSERT INTO catalog_workflows (owner, workflow_id, name, revision, draft)
            VALUES (?, ?, ?, 1, ?::jsonb)`, owner, next.WorkflowID, next.Name, string(raw)).Error; err != nil {
			return fmt.Errorf("create workflow draft: %w", err)
		}
	} else {
		update := db.Exec(`UPDATE catalog_workflows SET name = ?, revision = revision + 1, draft = ?::jsonb
            WHERE owner = ? AND workflow_id = ? AND revision = ?`, next.Name, string(raw), owner, next.WorkflowID, next.Revision-1)
		if update.Error != nil {
			return fmt.Errorf("replace workflow draft: %w", update.Error)
		}
		if update.RowsAffected != 1 {
			return domain.ErrConflict
		}
		if err := clearDraftRefs(db, owner, next.WorkflowID); err != nil {
			return err
		}
	}
	err = db.Exec(`INSERT INTO catalog_field_refs (owner, workflow_id, definition_id, node_key, port, path, kind)
        SELECT w.owner, w.workflow_id, i.definition_id, n.key, i.port, i.path, 'draft'
        FROM catalog_workflows w
        CROSS JOIN LATERAL jsonb_to_recordset(w.draft -> 'nodes') AS n(key text, inputs jsonb)
        CROSS JOIN LATERAL jsonb_to_recordset(n.inputs) AS i(port text, definition_id uuid, path integer[])
        WHERE w.owner = ? AND w.workflow_id = ?`, owner, next.WorkflowID).Error
	if err != nil {
		return fmt.Errorf("index workflow inputs: %w", err)
	}
	return nil
}

func clearDraftRefs(db *gorm.DB, owner, id string) error {
	err := db.Exec(`DELETE FROM catalog_field_refs
        WHERE owner = ? AND workflow_id = ? AND kind = 'draft'`, owner, id).Error
	if err != nil {
		return fmt.Errorf("clear draft references: %w", err)
	}
	return nil
}

func (r *Repository) HasPublication(ctx context.Context, owner, id string) (bool, error) {
	db := dal.FromContext(ctx, r.db).WithContext(ctx)
	var active bool
	err := db.Raw(`SELECT EXISTS (SELECT 1 FROM catalog_field_refs
        WHERE owner = ? AND workflow_id = ? AND kind IN ('publishing', 'executable')
        UNION ALL SELECT 1 FROM catalog_releases WHERE owner = ? AND workflow_id = ? AND status = 'published')`, owner, id, owner, id).Row().Scan(&active)
	if err != nil {
		return false, fmt.Errorf("check publication references: %w", err)
	}
	return active, nil
}

func (r *Repository) Delete(ctx context.Context, owner, id string, revision int64) error {
	db := dal.FromContext(ctx, r.db).WithContext(ctx)
	if err := clearDraftRefs(db, owner, id); err != nil {
		return err
	}
	deleted := db.Exec(`DELETE FROM catalog_workflows
        WHERE owner = ? AND workflow_id = ? AND revision = ?`, owner, id, revision)
	if deleted.Error != nil {
		return fmt.Errorf("delete workflow draft: %w", deleted.Error)
	}
	if deleted.RowsAffected != 1 {
		return domain.ErrConflict
	}
	return nil
}

func (r *Repository) List(ctx context.Context, owner, after string, limit int) ([]domain.Summary, error) {
	db := dal.FromContext(ctx, r.db).WithContext(ctx)
	query := `SELECT workflow_id, name, revision FROM catalog_workflows WHERE owner = ?`
	args := []any{owner}
	if after != "" {
		query += " AND workflow_id > ?"
		args = append(args, after)
	}
	rows, err := db.Raw(query+" ORDER BY workflow_id LIMIT ?", append(args, limit)...).Rows()
	if err != nil {
		return nil, fmt.Errorf("list workflow drafts: %w", err)
	}
	defer rows.Close()
	items := make([]domain.Summary, 0, limit)
	for rows.Next() {
		var d domain.Summary
		if err := rows.Scan(&d.WorkflowID, &d.Name, &d.Revision); err != nil {
			return nil, fmt.Errorf("read draft summary: %w", err)
		}
		items = append(items, d)
	}
	return items, rows.Err()
}
