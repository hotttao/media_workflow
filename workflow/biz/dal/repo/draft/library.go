package draft

import (
	"context"
	"database/sql"
	"errors"

	"github.com/lib/pq"
	"gorm.io/gorm"

	"media_agent/workflow/biz/dal"
	domain "media_agent/workflow/biz/domain/draft"
)

func (r *Repository) tx(ctx context.Context) *gorm.DB {
	return dal.FromContext(ctx, r.db).WithContext(ctx)
}

func (r *Repository) AddCapability(ctx context.Context, owner string, c domain.Capability) error {
	result := r.tx(ctx).Exec(`INSERT INTO catalog_capabilities(owner,key,definition_id,binding,ports,video_definition_id,interactive_image,automatic_image)
        VALUES (?,?,?,?,?,NULLIF(?,'')::uuid,?,?) ON CONFLICT DO NOTHING`, owner, c.Key, c.DefinitionID, c.Binding, pq.Array(c.Ports), c.VideoDefinition, c.InteractiveImage, c.AutomaticImage)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return domain.ErrKeyTaken
	}
	return nil
}

func (r *Repository) RetireCapability(ctx context.Context, owner, key string) error {
	db := r.tx(ctx)
	var inUse bool
	err := db.Raw(`SELECT EXISTS (SELECT 1 FROM catalog_releases r
        CROSS JOIN LATERAL jsonb_array_elements(r.plan->'nodes') AS n
        WHERE r.owner=? AND r.status='published' AND n->>'capability'=?)`, owner, key).Row().Scan(&inUse)
	if err != nil {
		return err
	}
	if inUse {
		return domain.ErrInUse
	}
	result := db.Exec("UPDATE catalog_capabilities SET retired_at=now() WHERE owner=? AND key=? AND retired_at IS NULL", owner, key)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return domain.ErrNotFound
	}
	return nil
}

type scanner interface{ Scan(...any) error }

const selectCapability = `SELECT key,binding,definition_id,ports,COALESCE(video_definition_id::text,''),interactive_image,automatic_image FROM catalog_capabilities WHERE retired_at IS NULL AND owner=?`

func scanCapability(row scanner) (domain.Capability, error) {
	c := domain.Capability{Output: "image"}
	err := row.Scan(&c.Key, &c.Binding, &c.DefinitionID, (*pq.StringArray)(&c.Ports), &c.VideoDefinition, &c.InteractiveImage, &c.AutomaticImage)
	if c.VideoDefinition != "" {
		c.Output = "video"
	}
	if errors.Is(err, sql.ErrNoRows) {
		err = domain.ErrNotFound
	}
	return c, err
}

func (r *Repository) Capability(ctx context.Context, owner, key string) (domain.Capability, error) {
	return scanCapability(r.tx(ctx).Raw(selectCapability+" AND key=?", owner, key).Row())
}

func (r *Repository) ListCapabilities(ctx context.Context, owner string, f domain.Filter) ([]domain.Capability, error) {
	query := selectCapability + ` AND key COLLATE "C">? AND strpos(lower(key),?)>0`
	args := []any{owner, f.After, f.Query}
	if f.DefinitionID != "" {
		query += " AND definition_id=?"
		args = append(args, f.DefinitionID)
	}
	rows, err := r.tx(ctx).Raw(query+` ORDER BY key COLLATE "C" LIMIT ?`, append(args, f.Limit)...).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Capability
	for rows.Next() {
		c, err := scanCapability(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

const selectRecipe = `SELECT t.recipe_id,t.name,t.version_id,t.created_at,r.digest,r.plan->'nodes'->0->>'definition_id',
    CASE WHEN t.retired_at IS NULL AND r.status='published' THEN 'published' ELSE 'retired' END
    FROM catalog_recipes t JOIN catalog_releases r ON r.owner=t.owner AND r.version_id=t.version_id WHERE t.owner=?`

func scanRecipe(row scanner) (domain.Recipe, error) {
	var item domain.Recipe
	err := row.Scan(&item.ID, &item.Name, &item.VersionID, &item.CreatedAt, &item.Digest, &item.DefinitionID, &item.Status)
	if errors.Is(err, sql.ErrNoRows) {
		err = domain.ErrNotFound
	}
	return item, err
}

func (r *Repository) Recipe(ctx context.Context, owner, id string) (domain.Recipe, error) {
	return scanRecipe(r.tx(ctx).Raw(selectRecipe+" AND t.recipe_id=?", owner, id).Row())
}

func (r *Repository) AddRecipe(ctx context.Context, owner string, item domain.Recipe) (domain.Recipe, error) {
	result := r.tx(ctx).Exec(`INSERT INTO catalog_recipes(owner,recipe_id,name,version_id)
        VALUES(?,?,?,?) ON CONFLICT DO NOTHING`, owner, item.ID, item.Name, item.VersionID)
	if result.Error != nil {
		return domain.Recipe{}, result.Error
	}
	if result.RowsAffected == 0 {
		return domain.Recipe{}, domain.ErrKeyTaken
	}
	return r.Recipe(ctx, owner, item.ID)
}

func (r *Repository) RetireRecipe(ctx context.Context, owner, id string) error {
	result := r.tx(ctx).Exec("UPDATE catalog_recipes SET retired_at=now() WHERE owner=? AND recipe_id=? AND retired_at IS NULL", owner, id)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *Repository) ListRecipes(ctx context.Context, owner string, f domain.Filter) ([]domain.Recipe, error) {
	query := selectRecipe + " AND strpos(lower(t.name),?)>0"
	args := []any{owner, f.Query}
	if !f.IncludeRetired {
		query += " AND t.retired_at IS NULL AND r.status='published'"
	}
	if f.After != "" {
		query += " AND t.recipe_id>?"
		args = append(args, f.After)
	}
	if f.DefinitionID != "" {
		query += " AND r.plan->'nodes'->0->>'definition_id'=?"
		args = append(args, f.DefinitionID)
	}
	rows, err := r.tx(ctx).Raw(query+" ORDER BY t.recipe_id LIMIT ?", append(args, f.Limit)...).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Recipe{}
	for rows.Next() {
		item, err := scanRecipe(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}
