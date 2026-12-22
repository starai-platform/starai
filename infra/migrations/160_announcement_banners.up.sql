ALTER TABLE announcements
  ADD COLUMN kind text NOT NULL DEFAULT 'normal' CHECK (kind IN ('normal','forced','banner')),
  ADD COLUMN target_type text NOT NULL DEFAULT 'none' CHECK (target_type IN ('none','url','form')),
  ADD COLUMN target_url text NOT NULL DEFAULT '',
  ADD COLUMN form_id bigint REFERENCES forms(id) ON DELETE RESTRICT,
  ADD COLUMN open_mode text NOT NULL DEFAULT 'auto' CHECK (open_mode IN ('auto','same','new')),
  ADD COLUMN action_label text NOT NULL DEFAULT '',
  ADD COLUMN placements text[] NOT NULL DEFAULT '{home,workbench}',
  ADD COLUMN priority integer NOT NULL DEFAULT 0,
  ADD COLUMN banner_style jsonb NOT NULL DEFAULT '{}',
  ADD COLUMN delivery_paused boolean NOT NULL DEFAULT false,
  ADD COLUMN delivery_revision bigint NOT NULL DEFAULT 1,
  ADD COLUMN published_at timestamptz,
  ADD COLUMN last_pushed_at timestamptz,
  ADD CONSTRAINT announcement_target_consistent CHECK (
    (target_type='form' AND form_id IS NOT NULL AND target_url='') OR
    (target_type='url' AND form_id IS NULL AND target_url<>'') OR
    (target_type='none' AND form_id IS NULL AND target_url='')
  );
UPDATE announcements SET kind=CASE WHEN is_forced THEN 'forced' ELSE 'normal' END,
  published_at=CASE WHEN is_published THEN created_at END;
CREATE INDEX idx_announcement_delivery ON announcements(priority DESC, published_at DESC, id DESC)
  WHERE kind='banner' AND is_published AND NOT delivery_paused;
CREATE INDEX idx_announcement_form ON announcements(form_id) WHERE form_id IS NOT NULL;
ALTER TABLE notifications
  ADD COLUMN announcement_id bigint REFERENCES announcements(id) ON DELETE SET NULL,
  ADD COLUMN delivery_revision bigint;
CREATE INDEX idx_notifications_announcement ON notifications(announcement_id) WHERE announcement_id IS NOT NULL;
