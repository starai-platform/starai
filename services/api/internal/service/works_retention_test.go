package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/starai/api/internal/storage"
)

type retentionStore struct {
	attempts []string
	failKey  string
}

func (*retentionStore) ObjectKeyFromURL(raw string) string {
	key, ok := strings.CutPrefix(raw, "https://storage.test/")
	if !ok {
		return ""
	}
	return key
}

func (s *retentionStore) Delete(_ context.Context, key string) error {
	s.attempts = append(s.attempts, key)
	if key == s.failKey {
		return errors.New("storage unavailable")
	}
	return nil
}

func TestWorkRetentionStorageKeys(t *testing.T) {
	w := &WorkDTO{Metadata: map[string]any{
		"final_video_url":      "https://storage.test/works/video/project_1/final.mp4",
		"thumbnail_url":        "https://storage.test/works/video/project_1/thumbnail.jpg",
		"upstream_content_url": "https://storage.test/works/video/project_1/upstream.mp4",
		"images":               []any{"https://storage.test/uploads/first.png", "https://storage.test/works/../uploads/second.png"},
	}}
	output := []byte(`{
		"audios":[{"audio_url":"https://storage.test/works/audio/task_1/first.mp3"},{"url":"https://storage.test/works/audio/task_1/first.mp3"}],
		"speech_audio_url":"https://storage.test/works/audio/task_1/speech.mp3",
		"source_audio_url":"https://storage.test/works/audio/task_10/foreign.mp3",
		"input":{"audio_url":"https://storage.test/works/audio/task_1/input.mp3"},
		"upstream_content_url":"https://storage.test/works/audio/task_1/upstream.mp3"
	}`)
	got := expiredWorkStorageKeys(w, output, &retentionStore{})
	slices.Sort(got)
	want := []string{"works/audio/task_1/first.mp3", "works/audio/task_1/speech.mp3", "works/video/project_1/final.mp4", "works/video/project_1/thumbnail.jpg"}
	if !slices.Equal(got, want) {
		t.Fatalf("cleanup keys = %v, want %v", got, want)
	}
}

func retentionDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("PERFORMANCE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set PERFORMANCE_TEST_DATABASE_URL for isolated work retention tests")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("work_retention_%d", time.Now().UnixNano())
	if _, err = conn.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		conn.Close(ctx)
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := conn.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
		conn.Close(ctx)
	})
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	retentionExec(t, pool, `
 CREATE TABLE system_configs (key text PRIMARY KEY, value jsonb NOT NULL, updated_at timestamptz DEFAULT now());
 CREATE TABLE tasks (
  id bigint PRIMARY KEY,task_no text UNIQUE,status text NOT NULL DEFAULT 'succeeded',
  input jsonb NOT NULL DEFAULT '{}',output jsonb NOT NULL DEFAULT '{}'
 );
 CREATE TABLE assets (id bigint PRIMARY KEY,user_id bigint NOT NULL,object_key text NOT NULL);
 CREATE TABLE works (
  id bigserial PRIMARY KEY,public_id text NOT NULL UNIQUE,user_id bigint NOT NULL DEFAULT 1,
  task_id bigint REFERENCES tasks(id),asset_id bigint REFERENCES assets(id),type text NOT NULL DEFAULT 'image',
  title text,prompt text,thumbnail_url text,metadata jsonb NOT NULL DEFAULT '{}',
  created_at timestamptz NOT NULL DEFAULT now(),expires_at timestamptz
 );
 CREATE TABLE gallery_items(work_id bigint REFERENCES works(id) ON DELETE SET NULL,status text,cover_url text);
 INSERT INTO tasks(id,task_no) SELECT i,'task_'||i FROM generate_series(1,10) i;
 INSERT INTO assets(id,user_id,object_key) VALUES(12,1,'uploads/shared.png');`)
	return pool
}

func retentionExec(t *testing.T, pool *pgxpool.Pool, q string) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), q); err != nil {
		t.Fatal(err)
	}
}

func TestWorkRetentionDatabase(t *testing.T) {
	pool := retentionDatabase(t)
	svc := NewWorksService(pool)
	store := &retentionStore{}
	cleanup := func(days, want, protected int, remaining ...string) {
		t.Helper()
		attempts := len(store.attempts)
		preview, err := svc.PreviewExpired(t.Context(), store, 1)
		if err != nil {
			t.Fatal(err)
		}
		if preview.RetentionDays == nil || *preview.RetentionDays != days || preview.Eligible != int64(want) || preview.Protected != int64(protected) || len(preview.Sample) != min(1, want) {
			t.Fatalf("%d-day policy preview: %+v, want %d eligible, %d protected", days, preview, want, protected)
		}
		if days == 7 {
			sample := preview.Sample[0]
			if sample.PublicID != "history" || sample.ExpiresAt == nil || !slices.Equal(sample.Keys, []string{"works/image/task_1/old.png"}) {
				t.Fatalf("unexpected preview sample: %+v", sample)
			}
			created, e1 := time.Parse(time.RFC3339, sample.CreatedAt)
			expiry, e2 := time.Parse(time.RFC3339, *sample.ExpiresAt)
			if e1 != nil || e2 != nil || expiry.Sub(created) != 7*24*time.Hour {
				t.Fatalf("unexpected effective expiry: %v to %v", created, expiry)
			}
		}
		if len(store.attempts) != attempts {
			t.Fatal("preview deleted objects")
		}
		n, err := svc.CleanupExpired(t.Context(), store, 100)
		if err != nil || n != want {
			t.Fatalf("cleanup removed %d, want %d, err=%v", n, want, err)
		}
		var ids []string
		if err := pool.QueryRow(t.Context(), `SELECT ARRAY(SELECT public_id FROM works ORDER BY public_id)`).Scan(&ids); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(ids, remaining) {
			t.Fatalf("remaining works %v, want %v", ids, remaining)
		}
	}

	retentionExec(t, pool, `
 INSERT INTO system_configs(key,value) VALUES ('work_retention_days','0');
 INSERT INTO works(public_id,task_id,created_at,expires_at,thumbnail_url) VALUES
 ('history',1,now()-interval '10 days',NULL,'https://storage.test/works/image/task_1/old.png'),
 ('future_expiry',2,now()-interval '8 days',now()+interval '1 month','https://storage.test/works/image/task_2/future.png'),
 ('recent',3,now()-interval '6 days',now()-interval '1 day','https://storage.test/works/image/task_3/recent.png'),
 ('approved',4,now()-interval '12 days',NULL,'https://storage.test/works/image/task_4/approved.png'),
 ('pending',5,now()-interval '9 days',now()-interval '1 day','https://storage.test/works/image/task_5/pending.png');
 INSERT INTO works(public_id,asset_id,metadata,created_at,expires_at) VALUES
 ('asset',12,'{}',now()-interval '1 year',now()-interval '1 month'),
 ('imported',NULL,'{"source":"url_import"}',now()-interval '1 year',now()-interval '1 month');
 INSERT INTO gallery_items(work_id,status) SELECT id,public_id FROM works WHERE public_id IN ('pending','approved');`)
	cleanup(0, 0, 0, "approved", "asset", "future_expiry", "history", "imported", "pending", "recent")
	if len(store.attempts) != 0 {
		t.Fatalf("permanent setting still deleted %v", store.attempts)
	}

	// Use one service instance across all runs to catch a stale policy cache.
	retentionExec(t, pool, `UPDATE system_configs SET value='7' WHERE key='work_retention_days'`)
	// A candidate may have been protected after the initial scan.
	for _, id := range []string{"approved", "pending", "imported", "asset", "recent"} {
		if removed, err := svc.deleteExpired(t.Context(), 1, id, store); err != nil || removed {
			t.Fatalf("final guard for %s removed=%v, err=%v", id, removed, err)
		}
	}
	cleanup(7, 2, 2, "approved", "asset", "imported", "pending", "recent")
	slices.Sort(store.attempts)
	if !slices.Equal(store.attempts, []string{"works/image/task_1/old.png", "works/image/task_2/future.png"}) {
		t.Fatalf("7-day cleanup touched %v", store.attempts)
	}
	retentionExec(t, pool, `UPDATE system_configs SET value='" 5 "' WHERE key='work_retention_days'`)
	cleanup(5, 1, 2, "approved", "asset", "imported", "pending")
	if !slices.Equal(store.attempts, []string{"works/image/task_1/old.png", "works/image/task_2/future.png", "works/image/task_3/recent.png"}) {
		t.Fatalf("updated policy touched %v", store.attempts)
	}
}

func TestWorkRetentionFallbackDatabase(t *testing.T) {
	pool := retentionDatabase(t)
	for _, tc := range []struct{ name, setting string }{
		{"missing", ""},
		{"invalid string", `"invalid"`},
		{"invalid type", `{"days":7}`},
		{"fraction", "2.5"},
		{"out of range", "36501"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			retentionExec(t, pool, `TRUNCATE system_configs,works,gallery_items;
   INSERT INTO works(public_id,task_id,created_at,expires_at,thumbnail_url) VALUES
   ('previously_permanent',1,now()-interval '1 year',NULL,'https://storage.test/works/image/task_1/permanent.png'),
   ('not_due',2,now()-interval '1 year',now()+interval '1 day','https://storage.test/works/image/task_2/future.png'),
   ('due',3,now()-interval '3 days',now()-interval '1 day','https://storage.test/works/image/task_3/due.png');
   INSERT INTO works(public_id,asset_id,metadata,expires_at) VALUES
   ('asset',12,'{}',now()-interval '1 day'),
   ('imported',NULL,'{"source":"url_import"}',now()-interval '1 day');`)
			if tc.setting != "" {
				if _, err := pool.Exec(t.Context(), `INSERT INTO system_configs(key,value) VALUES('work_retention_days',$1::jsonb)`, tc.setting); err != nil {
					t.Fatal(err)
				}
			}
			store := &retentionStore{}
			svc := NewWorksService(pool)
			p, err := svc.PreviewExpired(t.Context(), store, 100)
			if err != nil || p.RetentionDays != nil || p.Eligible != 1 || len(p.Sample) != 1 || p.Sample[0].PublicID != "due" {
				t.Fatalf("fallback preview: %+v, err=%v", p, err)
			}
			n, err := svc.CleanupExpired(t.Context(), store, 100)
			if err != nil || n != 1 || !slices.Equal(store.attempts, []string{"works/image/task_3/due.png"}) {
				t.Fatalf("fallback removed %d, objects=%v, err=%v", n, store.attempts, err)
			}
		})
	}
}

func TestWorkRetentionStorageRetryDatabase(t *testing.T) {
	pool := retentionDatabase(t)
	retentionExec(t, pool, `
 INSERT INTO system_configs(key,value) VALUES('work_retention_days','7');
 INSERT INTO tasks(id,task_no,output) VALUES(15,'task_15','{"audios":[{"audio_url":"https://storage.test/works/audio/task_15/sound.mp3"}]}');
 INSERT INTO works(public_id,type,task_id,created_at) VALUES('music','audio',15,now()-interval '8 days');`)
	svc := NewWorksService(pool)
	const key = "works/audio/task_15/sound.mp3"
	store := &retentionStore{failKey: key}
	check := func(want int) {
		t.Helper()
		var works int
		if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM works WHERE public_id='music' AND task_id=15`).Scan(&works); err != nil {
			t.Fatal(err)
		}
		if works != want {
			t.Fatalf("works=%d, want %d", works, want)
		}
	}
	if n, err := svc.CleanupExpired(t.Context(), store, 100); err == nil || n != 0 || !slices.Equal(store.attempts, []string{key}) {
		t.Fatalf("failed deletion removed %d, attempts=%v, err=%v", n, store.attempts, err)
	}
	check(1)
	store.failKey = ""
	if n, err := svc.CleanupExpired(t.Context(), store, 100); err != nil || n != 1 || !slices.Equal(store.attempts, []string{key, key}) {
		t.Fatalf("retry removed %d, attempts=%v, err=%v", n, store.attempts, err)
	}
	check(0)
}

func TestWorkRetentionOnlyGeneratedOutputsDatabase(t *testing.T) {
	pool := retentionDatabase(t)
	retentionExec(t, pool, `
 INSERT INTO system_configs(key,value) VALUES ('work_retention_days','7');
 UPDATE tasks SET output='{
   "audios":[
     "https://storage.test/works/audio/task_1/first.mp3",
     {"url":"https://storage.test/works/audio/task_1/second.wav"},
     {"audio_url":"https://storage.test/works/audio/task_1/first.mp3"},
     "https://storage.test/uploads/source.mp3",
     "https://external.test/media/task_1/remote.mp3",
     "data:audio/mpeg;base64,AA=="
   ]
 }' WHERE id=1;
 INSERT INTO works(public_id,type,task_id,created_at,metadata) VALUES
 ('music','audio',1,now()-interval '8 days','{
   "input":{"audio_url":"https://storage.test/works/audio/task_1/input.wav"},
   "upstream_content_url":"https://storage.test/works/audio/task_1/upstream.wav"
 }');`)
	store := &retentionStore{}
	n, err := NewWorksService(pool).CleanupExpired(t.Context(), store, 100)
	slices.Sort(store.attempts)
	if err != nil || n != 1 || !slices.Equal(store.attempts, []string{"works/audio/task_1/first.mp3", "works/audio/task_1/second.wav"}) {
		t.Fatalf("generated audio cleanup removed %d, touched %v, err=%v", n, store.attempts, err)
	}
}

func TestWorkRetentionUnmappedStorageDatabase(t *testing.T) {
	pool := retentionDatabase(t)
	retentionExec(t, pool, `
 INSERT INTO system_configs(key,value) VALUES ('work_retention_days','7');
 INSERT INTO works(public_id,task_id,created_at,thumbnail_url,metadata) VALUES
 ('unmapped',1,now()-interval '8 days','https://storage.test/works/image/task_1/thumb.png',
  '{"image_url":"https://legacy.test/works/image/task_1/main.png"}');`)
	store := &retentionStore{}
	svc := NewWorksService(pool)
	if n, err := svc.CleanupExpired(t.Context(), store, 100); err == nil || n != 0 || len(store.attempts) != 0 {
		t.Fatalf("unmapped storage removed %d, touched %v, err=%v", n, store.attempts, err)
	}
	// Correcting storage mapping should allow the entire work to be reclaimed next time.
	retentionExec(t, pool, `UPDATE works SET metadata='{"image_url":"https://storage.test/works/image/task_1/main.png"}' WHERE public_id='unmapped'`)
	n, err := svc.CleanupExpired(t.Context(), store, 100)
	slices.Sort(store.attempts)
	if err != nil || n != 1 || !slices.Equal(store.attempts, []string{"works/image/task_1/main.png", "works/image/task_1/thumb.png"}) {
		t.Fatalf("retry after storage correction removed %d, touched %v, err=%v", n, store.attempts, err)
	}
}

func TestWorkRetentionSharedObjectsDatabase(t *testing.T) {
	pool := retentionDatabase(t)
	retentionExec(t, pool, `
 INSERT INTO system_configs(key,value) VALUES ('work_retention_days','7');
 INSERT INTO works(public_id,task_id,created_at,metadata) VALUES
 ('old',1,now()-interval '8 days','{"images":[
    "https://storage.test/works/image/task_1/asset.png",
    "https://storage.test/works/image/task_1/cover.png",
    "https://storage.test/works/image/task_1/recent.png",
    "https://storage.test/works/image/task_1/unshared.png"
 ]}'),
 ('pending_owner',5,now()-interval '8 days','{"image_url":"https://storage.test/works/image/task_5/pending.png"}'),
 ('running_owner',6,now()-interval '8 days','{"image_url":"https://storage.test/works/image/task_6/running.png"}'),
 ('recent',2,now(),'{"image_url":"https://storage.test/works/image/task_1/recent.png"}');
 UPDATE tasks SET status='pending',input='{"reference_images":["https://storage.test/works/image/task_5/pending.png"]}' WHERE id=3;
 UPDATE tasks SET status='running',input='{"image_url":"https://storage.test/works/image/task_6/running.png"}' WHERE id=4;
 INSERT INTO assets(id,user_id,object_key) VALUES (13,1,'works/image/task_1/asset.png');
 INSERT INTO gallery_items(cover_url,status) VALUES ('https://storage.test/works/image/task_1/cover.png','approved');`)
	store := &retentionStore{}
	assertRemaining := func(want ...string) {
		t.Helper()
		var ids []string
		if err := pool.QueryRow(t.Context(), `SELECT ARRAY(SELECT public_id FROM works ORDER BY public_id)`).Scan(&ids); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(ids, want) {
			t.Fatalf("remaining works %v, want %v", ids, want)
		}
	}
	svc := NewWorksService(pool)
	n, err := svc.CleanupExpired(t.Context(), store, 100)
	if err != nil || n != 1 || !slices.Equal(store.attempts, []string{"works/image/task_1/unshared.png"}) {
		t.Fatalf("cleanup removed %d, touched %v, err=%v", n, store.attempts, err)
	}
	assertRemaining("pending_owner", "recent", "running_owner")

	// Once input consumers finish, the owner rows still identify the files to reclaim.
	retentionExec(t, pool, `UPDATE tasks SET status='succeeded' WHERE id IN (3,4)`)
	store.attempts = nil
	n, err = svc.CleanupExpired(t.Context(), store, 100)
	slices.Sort(store.attempts)
	if err != nil || n != 2 || !slices.Equal(store.attempts, []string{"works/image/task_5/pending.png", "works/image/task_6/running.png"}) {
		t.Fatalf("post-task cleanup removed %d, touched %v, err=%v", n, store.attempts, err)
	}
	assertRemaining("recent")
}

func TestWorkRetentionLocalFilesDatabase(t *testing.T) {
	pool := retentionDatabase(t)
	ctx := t.Context()
	root := t.TempDir()
	store, err := storage.NewLocal(root, "https://storage.test")
	if err != nil {
		t.Fatal(err)
	}
	retentionExec(t, pool, `INSERT INTO system_configs(key,value) VALUES ('work_retention_days','7')`)
	upload := func(name string, taskID, ageDays int) string {
		t.Helper()
		key := fmt.Sprintf("works/image/task_%d/%s.png", taskID, name)
		url, err := store.Upload(ctx, key, "image/png", strings.NewReader(name), int64(len(name)))
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(root, filepath.FromSlash(key))
		if data, err := os.ReadFile(path); err != nil || string(data) != name {
			t.Fatalf("upload %s missing on disk: %q err=%v", key, data, err)
		}
		if _, err = pool.Exec(ctx, `INSERT INTO works(public_id,task_id,created_at,expires_at,thumbnail_url)
			VALUES ($1,$2,now()-$3::int*interval '24 hours',NULL,$4)`, name, taskID, ageDays, url); err != nil {
			t.Fatal(err)
		}
		return path
	}
	old := upload("old", 1, 8)
	recent := upload("recent", 2, 6)
	if n, err := NewWorksService(pool).CleanupExpired(ctx, store, 100); err != nil || n != 1 {
		t.Fatalf("local cleanup removed %d, err=%v", n, err)
	}
	if _, err := os.Stat(old); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected old object to be removed from disk, stat err=%v", err)
	}
	if data, err := os.ReadFile(recent); err != nil || string(data) != "recent" {
		t.Fatalf("recent file changed: %q err=%v", data, err)
	}
	var remaining string
	if err := pool.QueryRow(ctx, `SELECT string_agg(public_id,',') FROM works`).Scan(&remaining); err != nil || remaining != "recent" {
		t.Fatalf("unexpected remaining works: %q err=%v", remaining, err)
	}
}

func TestWorkRetentionFinalGuardDatabase(t *testing.T) {
	pool := retentionDatabase(t)
	retentionExec(t, pool, `
 INSERT INTO system_configs(key,value) VALUES ('work_retention_days','7');
 INSERT INTO works(public_id,task_id,created_at,thumbnail_url)
 VALUES ('candidate',1,now()-interval '9 days','https://storage.test/works/image/task_1/output.png');`)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	svc := NewWorksService(pool)
	store := &retentionStore{}
	p, err := svc.PreviewExpired(ctx, store, 1)
	if err != nil || p.Eligible != 1 {
		t.Fatalf("candidate missing in preview: %+v %v", p, err)
	}
	assertProtected := func() {
		t.Helper()
		if deleted, err := svc.deleteExpired(ctx, 1, "candidate", store); err != nil || deleted || len(store.attempts) != 0 {
			t.Fatalf("protected candidate removed=%v, attempts=%v, err=%v", deleted, store.attempts, err)
		}
	}
	// Another cleaner owns the work. This worker must not delete its objects.
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SELECT id FROM works WHERE public_id='candidate' FOR UPDATE`); err != nil {
		t.Fatal(err)
	}
	assertProtected()
	if err = tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	// The initial eligibility decision is stale after a settings update or gallery submission.
	retentionExec(t, pool, `UPDATE system_configs SET value='0'`)
	assertProtected()
	retentionExec(t, pool, `UPDATE system_configs SET value='7';
 INSERT INTO gallery_items(work_id,status) SELECT id,'pending' FROM works WHERE public_id='candidate';`)
	assertProtected()
}
