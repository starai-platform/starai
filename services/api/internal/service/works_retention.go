package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// A valid global policy applies to historical generated works as well as new ones.
// An absent or invalid policy falls back to each work's existing expiration.
type WorkCleanupPreview struct {
	RetentionDays *int                `json:"retention_days"`
	Eligible      int64               `json:"eligible_works"`
	Protected     int64               `json:"protected_gallery_works"`
	Sample        []WorkCleanupSample `json:"sample"`
}

type WorkCleanupSample struct {
	PublicID  string   `json:"public_id"`
	CreatedAt string   `json:"created_at"`
	ExpiresAt *string  `json:"effective_expires_at,omitempty"`
	Keys      []string `json:"storage_keys"`
}

type retentionReader interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func workRetentionPolicy(ctx context.Context, reader retentionReader) (*int, error) {
	var raw []byte
	err := reader.QueryRow(ctx, "SELECT value FROM system_configs WHERE key='work_retention_days' FOR SHARE").Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return nil, nil
	}
	days := -1
	switch v := value.(type) {
	case float64:
		if v >= 0 && v <= 36500 && v == math.Trunc(v) {
			days = int(v)
		}
	case string:
		if parsed, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && parsed >= 0 && parsed <= 36500 {
			days = parsed
		}
	}
	if days < 0 {
		return nil, nil
	}
	return &days, nil
}

const generatedWork = "w.asset_id IS NULL AND COALESCE(w.metadata->>'source','') <> 'url_import'"
const effectiveWorkExpiry = "CASE WHEN $1::int IS NULL THEN w.expires_at WHEN $1::int > 0 THEN w.created_at + $1::int * interval '24 hours' ELSE NULL END"
const eligibleWork = generatedWork + " AND (" + effectiveWorkExpiry + ") <= now()"
const noGalleryWork = "NOT EXISTS (SELECT 1 FROM gallery_items g WHERE g.work_id=w.id)"

type expiredWork struct {
	work   WorkDTO
	output []byte
	userID int64
}

func (s *WorksService) expiredWorks(ctx context.Context, days *int, limit int) ([]expiredWork, error) {
	rows, err := s.db.Query(ctx, `
		SELECT w.public_id,w.user_id,w.type,w.title,w.prompt,w.thumbnail_url,w.metadata,
		       COALESCE(t.output,'{}'::jsonb),`+effectiveWorkExpiry+`,w.created_at
		FROM works w LEFT JOIN tasks t ON t.id=w.task_id
		WHERE `+eligibleWork+` AND `+noGalleryWork+`
		ORDER BY `+effectiveWorkExpiry+`,w.id LIMIT $2`, days, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []expiredWork{}
	for rows.Next() {
		var item expiredWork
		var meta []byte
		var created time.Time
		var expires *time.Time
		w := &item.work
		if err := rows.Scan(&w.PublicID, &item.userID, &w.Type, &w.Title, &w.Prompt, &w.ThumbnailURL, &meta, &item.output, &expires, &created); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(meta, &w.Metadata); err != nil {
			return nil, err
		}
		w.CreatedAt = created.Format(time.RFC3339)
		if expires != nil {
			expiry := expires.Format(time.RFC3339)
			w.ExpiresAt = &expiry
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *WorksService) PreviewExpired(ctx context.Context, store ObjectDeleter, limit int) (*WorkCleanupPreview, error) {
	days, err := workRetentionPolicy(ctx, s.db)
	if err != nil {
		return nil, err
	}
	preview := &WorkCleanupPreview{RetentionDays: days, Sample: []WorkCleanupSample{}}
	err = s.db.QueryRow(ctx, "SELECT count(*) FILTER (WHERE "+noGalleryWork+"), count(*) FILTER (WHERE NOT ("+noGalleryWork+")) FROM works w WHERE "+eligibleWork, days).Scan(&preview.Eligible, &preview.Protected)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 500 {
		limit = 20
	}
	items, err := s.expiredWorks(ctx, days, limit)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		preview.Sample = append(preview.Sample, WorkCleanupSample{PublicID: item.work.PublicID, CreatedAt: item.work.CreatedAt, ExpiresAt: item.work.ExpiresAt, Keys: expiredWorkStorageKeys(&item.work, item.output, store)})
	}
	return preview, nil
}

func (s *WorksService) CleanupExpired(ctx context.Context, store ObjectDeleter, limit int) (int, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	days, err := workRetentionPolicy(ctx, s.db)
	if err != nil {
		return 0, err
	}
	items, err := s.expiredWorks(ctx, days, limit)
	if err != nil {
		return 0, err
	}
	count := 0
	var failures []error
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			failures = append(failures, err)
			break
		}
		deleted, err := s.deleteExpired(ctx, item.userID, item.work.PublicID, store)
		if err != nil {
			failures = append(failures, fmt.Errorf("work %s: %w", item.work.PublicID, err))
		} else if deleted {
			count++
		}
	}
	return count, errors.Join(failures...)
}

func (s *WorksService) deleteExpired(ctx context.Context, userID int64, publicID string, stores ...ObjectDeleter) (bool, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	// Keep the setting stable through this deletion. A concurrent change to the
	// retention policy waits until this single-work transaction completes.
	days, err := workRetentionPolicy(ctx, tx)
	if err != nil {
		return false, err
	}
	var id int64
	var w WorkDTO
	var meta, output []byte
	err = tx.QueryRow(ctx, `
		SELECT w.id,w.thumbnail_url,w.metadata,COALESCE(t.output,'{}'::jsonb)
		FROM works w LEFT JOIN tasks t ON t.id=w.task_id
		WHERE `+eligibleWork+` AND `+noGalleryWork+` AND w.user_id=$2 AND w.public_id=$3
		FOR UPDATE OF w SKIP LOCKED`, days, userID, publicID).Scan(&id, &w.ThumbnailURL, &meta, &output)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	// Use a fresh statement after acquiring the work lock so a gallery entry
	// committed during candidate selection cannot be missed by that snapshot.
	var gallery bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM gallery_items WHERE work_id=$1)", id).Scan(&gallery); err != nil {
		return false, err
	}
	if gallery {
		return false, nil
	}
	if err := json.Unmarshal(meta, &w.Metadata); err != nil {
		return false, err
	}
	var store ObjectDeleter
	if len(stores) > 0 {
		store = stores[0]
	}
	if unresolvedWorkFiles(&w, output, store) {
		return false, fmt.Errorf("managed output does not match current storage, verify the storage provider and public URL")
	}
	keys := expiredWorkStorageKeys(&w, output, store)
	// Inputs may no longer be referenced when a running task finishes. Keep the
	// owning work until then, so its file remains discoverable for a later pass.
	for _, key := range keys {
		var active bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tasks
			WHERE status IN ('pending','queued','running','processing')
			AND strpos(COALESCE(input,'{}'::jsonb)::text,$1)>0)`, key).Scan(&active); err != nil {
			return false, err
		}
		if active {
			return false, nil
		}
	}
	for _, key := range keys {
		shared, err := workObjectReferenced(ctx, tx, id, key)
		if err != nil {
			return false, err
		}
		if !shared {
			if err := store.Delete(ctx, key); err != nil {
				return false, fmt.Errorf("delete object %s: %w", key, err)
			}
		}
	}
	// Preserve the record when a storage deletion fails so a future run can retry.
	if _, err := tx.Exec(ctx, "DELETE FROM works WHERE id=$1", id); err != nil {
		return false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}

func workObjectReferenced(ctx context.Context, tx pgx.Tx, id int64, key string) (bool, error) {
	var shared bool
	err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM works w LEFT JOIN tasks t ON t.id=w.task_id
			WHERE w.id<>$1 AND (strpos(COALESCE(w.thumbnail_url,''),$2)>0
			 OR strpos(w.metadata::text,$2)>0 OR strpos(COALESCE(t.output,'{}'::jsonb)::text,$2)>0)
		) OR EXISTS (SELECT 1 FROM gallery_items WHERE strpos(COALESCE(cover_url,''),$2)>0)
		  OR EXISTS (SELECT 1 FROM assets WHERE object_key=$2)
		  OR EXISTS (SELECT 1 FROM tasks WHERE status IN ('pending','queued','running','processing')
		             AND strpos(COALESCE(input,'{}'::jsonb)::text,$2)>0)`, id, key).Scan(&shared)
	return shared, err
}

func expiredWorkStorageKeys(w *WorkDTO, output []byte, store ObjectDeleter) []string {
	if store == nil || w == nil {
		return nil
	}
	seen := map[string]bool{}
	keys := []string{}
	add := func(raw string) {
		key := store.ObjectKeyFromURL(raw)
		if strings.HasPrefix(key, "works/") && !strings.Contains(key, "..") && !seen[key] {
			seen[key] = true
			keys = append(keys, key)
		}
	}
	if w.ThumbnailURL != nil {
		add(*w.ThumbnailURL)
	}
	// Keep input/reference URLs and arbitrary uploads out of the cleanup scope.
	collectExpiredOutputURLs(w.Metadata, add)
	var task map[string]interface{}
	if json.Unmarshal(output, &task) == nil {
		collectExpiredOutputURLs(task, add)
	}
	// Supporting audio is owned only when it shares a generated output directory.
	for _, source := range []map[string]interface{}{w.Metadata, task} {
		for _, name := range []string{"speech_audio_url", "source_audio_url"} {
			raw, ok := source[name].(string)
			if !ok {
				continue
			}
			key := store.ObjectKeyFromURL(raw)
			for _, owned := range keys {
				directory := owned[:strings.LastIndex(owned, "/")+1]
				if strings.HasPrefix(key, directory) {
					add(raw)
					break
				}
			}
		}
	}
	return keys
}

func unresolvedWorkFiles(w *WorkDTO, output []byte, store ObjectDeleter) bool {
	unresolved := false
	check := func(raw string) {
		ref, err := url.Parse(raw)
		if err != nil || !strings.Contains(ref.Path, "/works/") {
			return
		}
		key := ""
		if store != nil {
			key = store.ObjectKeyFromURL(raw)
		}
		if !strings.HasPrefix(key, "works/") || strings.Contains(key, "..") {
			unresolved = true
		}
	}
	if w.ThumbnailURL != nil {
		check(*w.ThumbnailURL)
	}
	collectExpiredOutputURLs(w.Metadata, check)
	var task map[string]interface{}
	if json.Unmarshal(output, &task) == nil {
		collectExpiredOutputURLs(task, check)
	}
	return unresolved
}

func collectExpiredOutputURLs(value interface{}, add func(string)) {
	switch v := value.(type) {
	case string:
		add(v)
	case []interface{}:
		for _, entry := range v {
			collectExpiredOutputURLs(entry, add)
		}
	case map[string]interface{}:
		for _, name := range []string{"url", "image_url", "video_url", "audio_url", "final_video_url", "result_url", "thumbnail", "thumbnail_url", "images", "videos", "audios", "results", "data"} {
			collectExpiredOutputURLs(v[name], add)
		}
	case map[string]string:
		for _, name := range []string{"url", "image_url", "video_url", "audio_url", "result_url", "thumbnail", "thumbnail_url"} {
			if raw := v[name]; raw != "" {
				add(raw)
			}
		}
	}
}
