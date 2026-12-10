DELETE FROM system_configs WHERE key IN (
  'tier_entitlements_enabled',
  'tier_entitlements_free',
  'tier_entitlements_recharge',
  'tier_queue_weights',
  'tier_watermark_asset'
);

ALTER TABLE workflow_projects DROP COLUMN IF EXISTS tier_snapshot;
ALTER TABLE workflow_projects DROP COLUMN IF EXISTS tier_code;
ALTER TABLE tasks DROP COLUMN IF EXISTS tier_snapshot;
ALTER TABLE tasks DROP COLUMN IF EXISTS tier_code;

DROP TABLE IF EXISTS user_tier_overrides;

ALTER TABLE subscription_plans DROP CONSTRAINT IF EXISTS subscription_plans_concurrency_check;
ALTER TABLE subscription_plans DROP CONSTRAINT IF EXISTS subscription_plans_queue_priority_check;
ALTER TABLE subscription_plans DROP CONSTRAINT IF EXISTS subscription_plans_max_resolution_check;
ALTER TABLE subscription_plans DROP COLUMN IF EXISTS allowed_model_codes;
ALTER TABLE subscription_plans DROP COLUMN IF EXISTS queue_priority;
ALTER TABLE subscription_plans DROP COLUMN IF EXISTS max_concurrent_jobs;
ALTER TABLE subscription_plans DROP COLUMN IF EXISTS commercial_use;
ALTER TABLE subscription_plans DROP COLUMN IF EXISTS watermark_required;
ALTER TABLE subscription_plans DROP COLUMN IF EXISTS max_resolution;
