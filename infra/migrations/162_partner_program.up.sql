-- 代理分成（两级渠道代理）。代码中用 partner 指代“代理”，agent 已用于 AI 智能体。
-- 金额单位 USD，NUMERIC(18,2)；比例用万分比整数（12.5% = 1250）。

CREATE TABLE IF NOT EXISTS partners (
  id BIGSERIAL PRIMARY KEY,
  public_id VARCHAR(32) UNIQUE NOT NULL,
  level SMALLINT NOT NULL,
  parent_id BIGINT REFERENCES partners(id),
  -- 绑定的账号。唯一且停用后保留，保证一个账号一生只绑定一次代理身份。
  user_id BIGINT UNIQUE REFERENCES users(id),
  name VARCHAR(64) NOT NULL,
  rate_bp INT NOT NULL,
  status VARCHAR(16) NOT NULL DEFAULT 'active',
  stop_type VARCHAR(16),
  stopped_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT partners_level_check CHECK (
    (level = 1 AND parent_id IS NULL AND user_id IS NOT NULL) OR (level = 2 AND parent_id IS NOT NULL)),
  CONSTRAINT partners_rate_check CHECK (rate_bp BETWEEN 0 AND 10000),
  CONSTRAINT partners_status_check CHECK (status IN ('active','stopped')),
  CONSTRAINT partners_stop_type_check CHECK (
    (status = 'active' AND stop_type IS NULL) OR (status = 'stopped' AND stop_type IN ('normal','violation')))
);
CREATE INDEX IF NOT EXISTS idx_partners_parent ON partners(parent_id);

CREATE TABLE IF NOT EXISTS partner_codes (
  id BIGSERIAL PRIMARY KEY,
  partner_id BIGINT NOT NULL REFERENCES partners(id),
  code VARCHAR(16) UNIQUE NOT NULL,
  label VARCHAR(64) NOT NULL DEFAULT '',
  status VARCHAR(16) NOT NULL DEFAULT 'active',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT partner_codes_format_check CHECK (code ~ '^[A-Z0-9]{4,16}$' AND code ~ '[A-Z]'),
  CONSTRAINT partner_codes_status_check CHECK (status IN ('active','disabled'))
);
CREATE INDEX IF NOT EXISTS idx_partner_codes_partner ON partner_codes(partner_id);

CREATE TABLE IF NOT EXISTS partner_invites (
  id BIGSERIAL PRIMARY KEY,
  partner_id BIGINT NOT NULL REFERENCES partners(id),
  token_hash VARCHAR(64) UNIQUE NOT NULL,
  status VARCHAR(16) NOT NULL DEFAULT 'active',
  used_by BIGINT REFERENCES users(id),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  used_at TIMESTAMPTZ,
  CONSTRAINT partner_invites_status_check CHECK (status IN ('active','used','revoked'))
);
CREATE INDEX IF NOT EXISTS idx_partner_invites_partner ON partner_invites(partner_id);

CREATE TABLE IF NOT EXISTS partner_attributions (
  user_id BIGINT PRIMARY KEY REFERENCES users(id),
  partner_id BIGINT NOT NULL REFERENCES partners(id),
  code_id BIGINT NOT NULL REFERENCES partner_codes(id),
  source VARCHAR(16) NOT NULL DEFAULT 'signup',
  signup_ip VARCHAR(64) NOT NULL DEFAULT '',
  flagged BOOLEAN NOT NULL DEFAULT false,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT partner_attributions_source_check CHECK (source IN ('signup','backfill'))
);
CREATE INDEX IF NOT EXISTS idx_partner_attr_partner_time ON partner_attributions(partner_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_partner_attr_code_ip_time ON partner_attributions(code_id, signup_ip, created_at);

CREATE TABLE IF NOT EXISTS partner_statements (
  id BIGSERIAL PRIMARY KEY,
  public_id VARCHAR(32) UNIQUE NOT NULL,
  partner_id BIGINT NOT NULL REFERENCES partners(id),
  period DATE NOT NULL,
  commission_total NUMERIC(18,2) NOT NULL DEFAULT 0,
  clawback_total NUMERIC(18,2) NOT NULL DEFAULT 0,
  adjustment_total NUMERIC(18,2) NOT NULL DEFAULT 0,
  settle_amount NUMERIC(18,2) NOT NULL DEFAULT 0,
  status VARCHAR(20) NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  posted_at TIMESTAMPTZ,
  posted_by BIGINT,
  CONSTRAINT partner_statements_status_check CHECK (status IN ('pending_approval','posted','withheld')),
  CONSTRAINT partner_statements_once UNIQUE (partner_id, period)
);
CREATE INDEX IF NOT EXISTS idx_partner_statements_period ON partner_statements(period DESC, status);

CREATE TABLE IF NOT EXISTS partner_commissions (
  id BIGSERIAL PRIMARY KEY,
  order_no VARCHAR(64) NOT NULL REFERENCES orders(order_no),
  user_id BIGINT NOT NULL REFERENCES users(id),
  partner_id BIGINT NOT NULL REFERENCES partners(id),
  share_level SMALLINT NOT NULL,
  order_type VARCHAR(16) NOT NULL,
  order_amount NUMERIC(18,2) NOT NULL,
  currency VARCHAR(3) NOT NULL,
  base_amount NUMERIC(18,2) NOT NULL,
  rate_bp INT NOT NULL,
  amount NUMERIC(18,2) NOT NULL,
  refunded_amount NUMERIC(18,2) NOT NULL DEFAULT 0,
  -- 预留：支付通道费、税费、代扣税，本期为 0。
  channel_fee NUMERIC(18,2) NOT NULL DEFAULT 0,
  tax NUMERIC(18,2) NOT NULL DEFAULT 0,
  withholding NUMERIC(18,2) NOT NULL DEFAULT 0,
  status VARCHAR(16) NOT NULL DEFAULT 'pending',
  statement_id BIGINT REFERENCES partner_statements(id),
  earned_at TIMESTAMPTZ NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT partner_commissions_once UNIQUE (order_no, partner_id),
  CONSTRAINT partner_commissions_share_check CHECK (share_level IN (1,2)),
  CONSTRAINT partner_commissions_status_check CHECK (status IN ('pending','settled','cancelled')),
  CONSTRAINT partner_commissions_refund_check CHECK (refunded_amount >= 0 AND refunded_amount <= amount)
);
CREATE INDEX IF NOT EXISTS idx_partner_comm_partner_status ON partner_commissions(partner_id, status, earned_at);
CREATE INDEX IF NOT EXISTS idx_partner_comm_statement ON partner_commissions(statement_id);
CREATE INDEX IF NOT EXISTS idx_partner_comm_user ON partner_commissions(user_id);

CREATE TABLE IF NOT EXISTS partner_order_refunds (
  id BIGSERIAL PRIMARY KEY,
  order_no VARCHAR(64) NOT NULL REFERENCES orders(order_no),
  amount NUMERIC(18,2) NOT NULL,
  admin_id BIGINT,
  note TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT partner_order_refunds_amount_check CHECK (amount > 0)
);
CREATE INDEX IF NOT EXISTS idx_partner_refunds_order ON partner_order_refunds(order_no);

CREATE TABLE IF NOT EXISTS partner_adjustments (
  id BIGSERIAL PRIMARY KEY,
  partner_id BIGINT NOT NULL REFERENCES partners(id),
  kind VARCHAR(16) NOT NULL,
  amount NUMERIC(18,2) NOT NULL,
  order_no VARCHAR(64),
  commission_id BIGINT REFERENCES partner_commissions(id),
  reason TEXT NOT NULL DEFAULT '',
  admin_id BIGINT,
  statement_id BIGINT REFERENCES partner_statements(id),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT partner_adjustments_kind_check CHECK (kind IN ('clawback','manual')),
  CONSTRAINT partner_adjustments_amount_check CHECK (amount <> 0)
);
CREATE INDEX IF NOT EXISTS idx_partner_adj_partner_open ON partner_adjustments(partner_id) WHERE statement_id IS NULL;
CREATE INDEX IF NOT EXISTS idx_partner_adj_statement ON partner_adjustments(statement_id);

CREATE TABLE IF NOT EXISTS partner_balances (
  partner_id BIGINT PRIMARY KEY REFERENCES partners(id),
  balance NUMERIC(18,2) NOT NULL DEFAULT 0,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS partner_balance_transactions (
  id BIGSERIAL PRIMARY KEY,
  partner_id BIGINT NOT NULL REFERENCES partners(id),
  amount NUMERIC(18,2) NOT NULL,
  balance_after NUMERIC(18,2) NOT NULL,
  statement_id BIGINT REFERENCES partner_statements(id),
  remark TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_partner_balance_tx ON partner_balance_transactions(partner_id, created_at DESC);

CREATE TABLE IF NOT EXISTS partner_rate_changes (
  id BIGSERIAL PRIMARY KEY,
  partner_id BIGINT NOT NULL REFERENCES partners(id),
  old_bp INT NOT NULL,
  new_bp INT NOT NULL,
  actor_kind VARCHAR(16) NOT NULL,
  actor_id BIGINT,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT partner_rate_changes_actor_check CHECK (actor_kind IN ('admin','partner','system'))
);
CREATE INDEX IF NOT EXISTS idx_partner_rate_changes ON partner_rate_changes(partner_id, created_at DESC);

INSERT INTO system_configs (key, value, updated_at) VALUES
  ('partner_default_rate_bp', '3000'::jsonb, now()),
  ('partner_settlement_day', '1'::jsonb, now()),
  ('partner_statement_requires_approval', 'false'::jsonb, now())
ON CONFLICT (key) DO NOTHING;
