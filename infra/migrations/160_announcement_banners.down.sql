ALTER TABLE notifications DROP COLUMN announcement_id, DROP COLUMN delivery_revision;
UPDATE announcements SET is_published=false WHERE kind='banner';
ALTER TABLE announcements DROP CONSTRAINT announcement_target_consistent,
  DROP COLUMN kind, DROP COLUMN target_type, DROP COLUMN target_url, DROP COLUMN form_id,
  DROP COLUMN open_mode, DROP COLUMN action_label, DROP COLUMN placements, DROP COLUMN priority,
  DROP COLUMN banner_style, DROP COLUMN delivery_paused, DROP COLUMN delivery_revision,
  DROP COLUMN published_at, DROP COLUMN last_pushed_at;
