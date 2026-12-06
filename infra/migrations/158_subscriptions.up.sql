-- 订阅套餐（add-subscription-plans）
-- 扣款和计费周期以 Stripe 为准；平台镜像订阅状态，并在账单已付时通过账本发放算力。

CREATE TABLE IF NOT EXISTS subscription_plans (
  id BIGSERIAL PRIMARY KEY,
  code VARCHAR(64) UNIQUE NOT NULL,
  name VARCHAR(128) NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  -- 数字越大档位越高，用来区分升级和降级
  tier_rank INT NOT NULL DEFAULT 0,
  billing_interval VARCHAR(8) NOT NULL,
  -- 每个发放窗口（月付为每期，年付为每月）发放的算力
  monthly_credits NUMERIC(18,6) NOT NULL,
  is_enabled BOOLEAN NOT NULL DEFAULT true,
  sort_order INT NOT NULL DEFAULT 0,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT subscription_plans_interval_check CHECK (billing_interval IN ('month','year')),
  CONSTRAINT subscription_plans_credits_check CHECK (monthly_credits > 0)
);

CREATE TABLE IF NOT EXISTS subscription_plan_prices (
  id BIGSERIAL PRIMARY KEY,
  plan_id BIGINT NOT NULL REFERENCES subscription_plans(id) ON DELETE CASCADE,
  currency VARCHAR(8) NOT NULL,
  stripe_price_id VARCHAR(128) NOT NULL,
  -- 从 Stripe 读回的金额（主币种单位），仅用于展示
  unit_amount NUMERIC(18,2) NOT NULL DEFAULT 0,
  tax_behavior VARCHAR(16) NOT NULL DEFAULT '',
  -- 调价时旧价格保留为历史（is_current=false），老订阅续费的账单仍能对应到套餐；新购买只用当前价格
  is_current BOOLEAN NOT NULL DEFAULT true,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT subscription_plan_prices_currency_check CHECK (currency IN ('JPY','USD')),
  UNIQUE (stripe_price_id)
);
CREATE UNIQUE INDEX IF NOT EXISTS subscription_plan_prices_current_uidx ON subscription_plan_prices(plan_id, currency) WHERE is_current;

CREATE TABLE IF NOT EXISTS subscriptions (
  id BIGSERIAL PRIMARY KEY,
  public_id VARCHAR(32) UNIQUE NOT NULL,
  user_id BIGINT NOT NULL REFERENCES users(id),
  plan_id BIGINT NOT NULL REFERENCES subscription_plans(id),
  -- 降级或切换计费周期时，下一期生效的套餐
  pending_plan_id BIGINT REFERENCES subscription_plans(id),
  currency VARCHAR(8) NOT NULL,
  status VARCHAR(16) NOT NULL DEFAULT 'incomplete',
  stripe_customer_id VARCHAR(64) NOT NULL DEFAULT '',
  stripe_subscription_id VARCHAR(64),
  -- 订阅在 Stripe 上当前使用的价格（调价后老订阅可能仍是旧价格）
  stripe_price_id VARCHAR(128),
  stripe_schedule_id VARCHAR(64),
  checkout_session_id VARCHAR(128),
  checkout_expires_at TIMESTAMPTZ,
  current_period_start TIMESTAMPTZ,
  current_period_end TIMESTAMPTZ,
  cancel_at_period_end BOOLEAN NOT NULL DEFAULT false,
  dispute_flag BOOLEAN NOT NULL DEFAULT false,
  dispute_note TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  ended_at TIMESTAMPTZ,
  CONSTRAINT subscriptions_status_check CHECK (status IN ('incomplete','active','suspended','canceled','expired'))
);
CREATE UNIQUE INDEX IF NOT EXISTS subscriptions_stripe_id_uidx ON subscriptions(stripe_subscription_id) WHERE stripe_subscription_id IS NOT NULL;
-- 每个用户最多一个未结束的订阅
CREATE UNIQUE INDEX IF NOT EXISTS subscriptions_user_open_uidx ON subscriptions(user_id)
  WHERE status IN ('incomplete','active','suspended','canceled');
CREATE INDEX IF NOT EXISTS subscriptions_status_idx ON subscriptions(status, current_period_end);

CREATE TABLE IF NOT EXISTS subscription_grants (
  id BIGSERIAL PRIMARY KEY,
  subscription_id BIGINT NOT NULL REFERENCES subscriptions(id),
  -- 发放批次键，例如 in_xxx:m1（某张账单的第 1 个月）或 in_xxx:upgrade；同时作为账本入账的幂等键
  grant_key VARCHAR(160) UNIQUE NOT NULL,
  kind VARCHAR(16) NOT NULL,
  plan_id BIGINT NOT NULL REFERENCES subscription_plans(id),
  credits NUMERIC(18,6) NOT NULL,
  window_start TIMESTAMPTZ NOT NULL,
  window_end TIMESTAMPTZ NOT NULL,
  invoice_id VARCHAR(128) NOT NULL DEFAULT '',
  lot_id BIGINT,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT subscription_grants_kind_check CHECK (kind IN ('period','upgrade'))
);
CREATE INDEX IF NOT EXISTS subscription_grants_subscription_idx ON subscription_grants(subscription_id, window_start DESC);

CREATE TABLE IF NOT EXISTS stripe_events (
  id BIGSERIAL PRIMARY KEY,
  event_id VARCHAR(128) UNIQUE NOT NULL,
  type VARCHAR(64) NOT NULL,
  object_id VARCHAR(128) NOT NULL DEFAULT '',
  subscription_id BIGINT REFERENCES subscriptions(id),
  result VARCHAR(16) NOT NULL DEFAULT 'pending',
  error TEXT NOT NULL DEFAULT '',
  received_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  processed_at TIMESTAMPTZ,
  CONSTRAINT stripe_events_result_check CHECK (result IN ('pending','processed','ignored','failed'))
);
CREATE INDEX IF NOT EXISTS stripe_events_subscription_idx ON stripe_events(subscription_id, id DESC);

ALTER TABLE users ADD COLUMN IF NOT EXISTS stripe_customer_id VARCHAR(64);
CREATE UNIQUE INDEX IF NOT EXISTS users_stripe_customer_uidx ON users(stripe_customer_id) WHERE stripe_customer_id IS NOT NULL;
