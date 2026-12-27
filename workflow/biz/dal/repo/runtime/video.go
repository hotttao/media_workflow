package runtime

import (
	"context"

	d "media_agent/workflow/biz/domain/runtime"
)

func (r *repository) StorePart(ctx context.Context, o, j, op, l string, i int, b []byte) error {
	out := r.tx(ctx).Exec(`INSERT INTO catalog_video_parts(owner,job_id,operation_id,lease_id,part,content) VALUES(?,?,?,?,?,?)
 ON CONFLICT(owner,job_id,operation_id,lease_id,part) DO UPDATE SET content=EXCLUDED.content WHERE catalog_video_parts.content=EXCLUDED.content`, o, j, op, l, i, b)
	if out.Error != nil {
		return out.Error
	}
	if out.RowsAffected != 1 {
		return d.Conflict
	}
	return nil
}
func (r *repository) Video(ctx context.Context, o, j, op, l string, count int) ([]byte, error) {
	rows, err := r.tx(ctx).Raw(`SELECT part,content FROM catalog_video_parts WHERE owner=? AND job_id=? AND operation_id=? AND lease_id=? ORDER BY part`, o, j, op, l).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	data := make([]byte, 0, count*524288)
	next := 0
	for rows.Next() {
		var i int
		var b []byte
		if err = rows.Scan(&i, &b); err != nil {
			return nil, err
		}
		if i != next || next >= count {
			return nil, d.Invalid
		}
		data = append(data, b...)
		next++
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if next != count {
		return nil, d.Invalid
	}
	return data, nil
}
func (r *repository) ClearParts(ctx context.Context, o, j string) error {
	return r.tx(ctx).Exec("DELETE FROM catalog_video_parts WHERE owner=? AND job_id=?", o, j).Error
}
