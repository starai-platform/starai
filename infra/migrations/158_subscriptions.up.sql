-- 包月套餐（add-subscription-plans）
-- 用户通过现有的一次性支付购买月付或年付套餐，不自动续费；算力按月发放到账本。

CREATE TABLE IF NOT EXISTS subscription_plans (
  id BIGSERIAL PRIMARY KEY,
  code VARCHAR(64) UNIQUE NOT NULL,
  name VARCHAR(128) NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  -- 数字越大档位越高，用来判断能否升级
  tier_rank INT NOT NULL DEFAULT 0,
  monthly_credits NUMERIC(18,6) NOT NULL,
  -- 价格使用平台支付币种（payment_currency）
  monthly_price NUMERIC(18,2) NOT NULL,
  -- 为空表示不提供年付
  annual_price NUMERIC(18,2),
  is_enabled BOOLEAN NOT NULL DEFAULT true,
  sort_order INT NOT NULL DEFAULT 0,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT subscription_plans_credits_check CHECK (monthly_credits > 0),
  CONSTRAINT subscription_plans_monthly_price_check CHECK (monthly_price > 0),
  CONSTRAINT subscription_plans_annual_price_check CHECK (annual_price IS NULL OR annual_price > 0)
);

-- 每次付款成功的购买一条；状态按时间计算：未开始为排队中，已过 ends_at 为已结束
CREATE TABLE IF NOT EXISTS subscription_purchases (
  id BIGSERIAL PRIMARY KEY,
  public_id VARCHAR(32) UNIQUE NOT NULL,
  user_id BIGINT NOT NULL REFERENCES users(id),
  -- 这笔购买当前的套餐（升级后会变化）
  plan_id BIGINT NOT NULL REFERENCES subscription_plans(id),
  term VARCHAR(8) NOT NULL,
  months INT NOT NULL,
  order_no VARCHAR(64) UNIQUE NOT NULL,
  amount NUMERIC(18,2) NOT NULL,
  currency VARCHAR(8) NOT NULL,
  starts_at TIMESTAMPTZ NOT NULL,
  ends_at TIMESTAMPTZ NOT NULL,
  -- 到期提醒的发送时间
  reminded_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT subscription_purchases_term_check CHECK ((term = 'month' AND months = 1) OR (term = 'year' AND months = 12)),
  CONSTRAINT subscription_purchases_period_check CHECK (ends_at > starts_at)
);
CREATE INDEX IF NOT EXISTS subscription_purchases_user_idx ON subscription_purchases(user_id, ends_at DESC);
CREATE INDEX IF NOT EXISTS subscription_purchases_reminder_idx ON subscription_purchases(ends_at) WHERE reminded_at IS NULL;

-- 每个月一条（购买时一次生成），升级补发也各记一条
CREATE TABLE IF NOT EXISTS subscription_grants (
  id BIGSERIAL PRIMARY KEY,
  purchase_id BIGINT NOT NULL REFERENCES subscription_purchases(id),
  user_id BIGINT NOT NULL REFERENCES users(id),
  -- 第几个月，从 1 开始
  month_index INT NOT NULL,
  -- month：每月发放；upgrade：升级补发
  kind VARCHAR(16) NOT NULL,
  plan_id BIGINT NOT NULL REFERENCES subscription_plans(id),
  credits NUMERIC(18,6) NOT NULL,
  window_start TIMESTAMPTZ NOT NULL,
  window_end TIMESTAMPTZ NOT NULL,
  -- 发放键，同时作为账本入账的幂等键
  grant_key VARCHAR(160) UNIQUE NOT NULL,
  -- 产生这条记录的订单（购买或升级）
  order_no VARCHAR(64) NOT NULL DEFAULT '',
  -- 为空表示待发放
  granted_at TIMESTAMPTZ,
  lot_id BIGINT REFERENCES credit_lots(id),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT subscription_grants_kind_check CHECK (kind IN ('month','upgrade')),
  CONSTRAINT subscription_grants_credits_check CHECK (credits > 0),
  CONSTRAINT subscription_grants_window_check CHECK (window_end > window_start)
);
CREATE UNIQUE INDEX IF NOT EXISTS subscription_grants_month_uidx ON subscription_grants(purchase_id, month_index) WHERE kind = 'month';
CREATE INDEX IF NOT EXISTS subscription_grants_due_idx ON subscription_grants(window_start) WHERE granted_at IS NULL;
CREATE INDEX IF NOT EXISTS subscription_grants_user_idx ON subscription_grants(user_id, window_start DESC);

-- 套餐的购买和升级复用现有订单
ALTER TABLE orders ADD COLUMN IF NOT EXISTS order_type VARCHAR(16) NOT NULL DEFAULT 'recharge';
ALTER TABLE orders ADD COLUMN IF NOT EXISTS subscription_plan_id BIGINT REFERENCES subscription_plans(id);
ALTER TABLE orders ADD COLUMN IF NOT EXISTS plan_term VARCHAR(8);
-- 升级的目标购买和起始月份；plan_monthly_credits 为下单时记录的每月算力：购买为套餐每月算力，升级为每月补发的差额
ALTER TABLE orders ADD COLUMN IF NOT EXISTS subscription_purchase_id BIGINT REFERENCES subscription_purchases(id);
ALTER TABLE orders ADD COLUMN IF NOT EXISTS plan_from_month INT;
ALTER TABLE orders ADD COLUMN IF NOT EXISTS plan_monthly_credits NUMERIC(18,6);
ALTER TABLE orders DROP CONSTRAINT IF EXISTS orders_order_type_check;
ALTER TABLE orders ADD CONSTRAINT orders_order_type_check CHECK (order_type IN ('recharge','plan','plan_upgrade'));
