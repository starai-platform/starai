DROP INDEX IF EXISTS idx_tasks_visible_user_time;
ALTER TABLE tasks DROP COLUMN IF EXISTS hidden_at;
