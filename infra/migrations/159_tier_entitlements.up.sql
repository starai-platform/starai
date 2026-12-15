-- 档位权益：套餐可配置分辨率、水印、商用、并发、优先级和型号白名单。
-- 免费档与充值用户档放在 system_configs。管理员覆盖放在 user_tier_overrides。

ALTER TABLE subscription_plans
  ADD COLUMN IF NOT EXISTS max_resolution VARCHAR(16) NOT NULL DEFAULT '720p',
  ADD COLUMN IF NOT EXISTS watermark_required BOOLEAN NOT NULL DEFAULT false,
  ADD COLUMN IF NOT EXISTS commercial_use BOOLEAN NOT NULL DEFAULT true,
  ADD COLUMN IF NOT EXISTS max_concurrent_jobs INT NOT NULL DEFAULT 1,
  ADD COLUMN IF NOT EXISTS queue_priority VARCHAR(16) NOT NULL DEFAULT 'normal',
  ADD COLUMN IF NOT EXISTS allowed_model_codes JSONB NOT NULL DEFAULT '[]'::jsonb;

ALTER TABLE subscription_plans DROP CONSTRAINT IF EXISTS subscription_plans_max_resolution_check;
ALTER TABLE subscription_plans ADD CONSTRAINT subscription_plans_max_resolution_check
  CHECK (max_resolution IN ('480p', '720p', '1080p'));
ALTER TABLE subscription_plans DROP CONSTRAINT IF EXISTS subscription_plans_queue_priority_check;
ALTER TABLE subscription_plans ADD CONSTRAINT subscription_plans_queue_priority_check
  CHECK (queue_priority IN ('normal', 'high'));
ALTER TABLE subscription_plans DROP CONSTRAINT IF EXISTS subscription_plans_concurrency_check;
ALTER TABLE subscription_plans ADD CONSTRAINT subscription_plans_concurrency_check
  CHECK (max_concurrent_jobs >= 1 AND max_concurrent_jobs <= 100);

UPDATE subscription_plans SET
  max_resolution = '720p', watermark_required = false, commercial_use = true,
  max_concurrent_jobs = 2, queue_priority = 'normal', updated_at = now()
WHERE code = 'basic';
UPDATE subscription_plans SET
  max_resolution = '1080p', watermark_required = false, commercial_use = true,
  max_concurrent_jobs = 3, queue_priority = 'normal', updated_at = now()
WHERE code = 'standard';
UPDATE subscription_plans SET
  max_resolution = '1080p', watermark_required = false, commercial_use = true,
  max_concurrent_jobs = 5, queue_priority = 'high', updated_at = now()
WHERE code = 'pro';

CREATE TABLE IF NOT EXISTS user_tier_overrides (
  user_id BIGINT PRIMARY KEY REFERENCES users(id),
  tier_code VARCHAR(64) NOT NULL,
  expires_at TIMESTAMPTZ NOT NULL,
  reason TEXT NOT NULL DEFAULT '',
  created_by BIGINT REFERENCES admin_users(id),
  updated_by BIGINT REFERENCES admin_users(id),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS user_tier_overrides_expiry_idx ON user_tier_overrides(expires_at);

ALTER TABLE tasks
  ADD COLUMN IF NOT EXISTS tier_code VARCHAR(64),
  ADD COLUMN IF NOT EXISTS tier_snapshot JSONB;
ALTER TABLE workflow_projects
  ADD COLUMN IF NOT EXISTS tier_code VARCHAR(64),
  ADD COLUMN IF NOT EXISTS tier_snapshot JSONB;

INSERT INTO system_configs (key, value) VALUES
  ('tier_entitlements_enabled', 'true'::jsonb),
  ('tier_entitlements_free', '{"max_resolution":"720p","watermark_required":true,"commercial_use":false,"max_concurrent_jobs":1,"queue_priority":"normal","allowed_model_codes":[]}'::jsonb),
  ('tier_entitlements_recharge', '{"max_resolution":"720p","watermark_required":false,"commercial_use":true,"max_concurrent_jobs":1,"queue_priority":"normal","allowed_model_codes":[]}'::jsonb),
  ('tier_queue_weights', '{"image_priority":6,"image":3,"workflow_priority":6,"workflow":3,"default":1}'::jsonb),
  ('tier_watermark_asset', '{"object_key":"","margin_px":24,"opacity":0.55}'::jsonb)
ON CONFLICT (key) DO NOTHING;
