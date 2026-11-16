ALTER TABLE notifications
  ADD COLUMN IF NOT EXISTS work_public_id VARCHAR(64);
