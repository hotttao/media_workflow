// Package receipts participates in the same PostgreSQL transaction as the selected tool.
package receipts

import (
	"context"
	"gorm.io/gorm"
	"media_agent/workflow/biz/dal"
)

type Repository struct{ db *gorm.DB }

func New(db *gorm.DB) *Repository { return &Repository{db: db} }
func (r *Repository) Lock(ctx context.Context, owner string, write bool) error {
	q := "SELECT pg_advisory_xact_lock_shared(hashtextextended(?, 0))"
	if write {
		q = "SELECT pg_advisory_xact_lock(hashtextextended(?, 0))"
	}
	return dal.FromContext(ctx, r.db).WithContext(ctx).Exec(q, owner).Error
}
func (r *Repository) Find(ctx context.Context, owner, tool, key string) (string, []byte, error) {
	var row struct{ Digest, Result string }
	err := dal.FromContext(ctx, r.db).WithContext(ctx).Raw(
		"SELECT digest, result::text AS result FROM catalog_receipts WHERE owner=? AND tool=? AND request_key=?", owner, tool, key).Scan(&row).Error
	return row.Digest, []byte(row.Result), err
}
func (r *Repository) Save(ctx context.Context, owner, tool, key, digest string, result []byte) error {
	return dal.FromContext(ctx, r.db).WithContext(ctx).Exec(
		"INSERT INTO catalog_receipts(owner,tool,request_key,digest,result) VALUES (?,?,?,?,?::jsonb)", owner, tool, key, digest, string(result)).Error
}
