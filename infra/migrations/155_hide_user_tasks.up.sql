ALTER TABLE tasks ADD COLUMN IF NOT EXISTS hidden_at TIMESTAMPTZ;

CREATE INDEX IF NOT EXISTS idx_tasks_visible_user_time
  ON tasks (user_id, created_at DESC)
  WHERE hidden_at IS NULL;
