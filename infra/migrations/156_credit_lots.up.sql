-- 算力批次账本（add-credit-lots）
-- 余额由批次组成：wallets.compute_balance = Σ(remaining + frozen)，frozen_compute = Σ frozen。
-- 所有增减都通过下面的 ledger_* 函数完成，api 与 worker 共用同一份规则。

CREATE TABLE IF NOT EXISTS credit_lots (
  id BIGSERIAL PRIMARY KEY,
  user_id BIGINT NOT NULL REFERENCES wallets(user_id),
  source VARCHAR(32) NOT NULL,
  amount NUMERIC(18,6) NOT NULL,
  remaining NUMERIC(18,6) NOT NULL DEFAULT 0,
  frozen NUMERIC(18,6) NOT NULL DEFAULT 0,
  expires_at TIMESTAMPTZ,
  status VARCHAR(16) NOT NULL DEFAULT 'active',
  grant_key VARCHAR(160),
  ref_type VARCHAR(32) NOT NULL DEFAULT '',
  ref_id VARCHAR(128) NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  closed_at TIMESTAMPTZ,
  CONSTRAINT credit_lots_status_check CHECK (status IN ('active','expired','voided')),
  CONSTRAINT credit_lots_frozen_check CHECK (frozen >= 0),
  -- 只有通用余额批次允许为负（欠额）
  CONSTRAINT credit_lots_remaining_check CHECK (remaining >= 0 OR source = 'balance')
);
CREATE UNIQUE INDEX IF NOT EXISTS credit_lots_grant_key_uidx ON credit_lots(grant_key) WHERE grant_key IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS credit_lots_balance_uidx ON credit_lots(user_id) WHERE source = 'balance';
CREATE INDEX IF NOT EXISTS credit_lots_user_status_idx ON credit_lots(user_id, status, expires_at);
CREATE INDEX IF NOT EXISTS credit_lots_due_idx ON credit_lots(expires_at) WHERE status = 'active' AND expires_at IS NOT NULL;

CREATE TABLE IF NOT EXISTS balance_freeze_allocations (
  id BIGSERIAL PRIMARY KEY,
  freeze_id BIGINT NOT NULL REFERENCES balance_freezes(id) ON DELETE CASCADE,
  lot_id BIGINT NOT NULL REFERENCES credit_lots(id),
  amount NUMERIC(18,6) NOT NULL CHECK (amount > 0),
  seq INT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS balance_freeze_allocations_freeze_idx ON balance_freeze_allocations(freeze_id, seq);
CREATE INDEX IF NOT EXISTS balance_freeze_allocations_lot_idx ON balance_freeze_allocations(lot_id);

-- 批次级流水：入账、补欠额、消耗、直接扣费、欠额、过期、作废、改投
CREATE TABLE IF NOT EXISTS credit_lot_movements (
  id BIGSERIAL PRIMARY KEY,
  user_id BIGINT NOT NULL,
  lot_id BIGINT NOT NULL REFERENCES credit_lots(id),
  kind VARCHAR(16) NOT NULL,
  amount NUMERIC(18,6) NOT NULL,
  related_lot_id BIGINT,
  ref_type VARCHAR(32) NOT NULL DEFAULT '',
  ref_id VARCHAR(128) NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS credit_lot_movements_user_idx ON credit_lot_movements(user_id, id DESC);
CREATE INDEX IF NOT EXISTS credit_lot_movements_lot_idx ON credit_lot_movements(lot_id);

ALTER TABLE wallet_transactions ADD COLUMN IF NOT EXISTS lot_id BIGINT;

-- ---------------------------------------------------------------------------
-- 内部函数
-- ---------------------------------------------------------------------------

-- 确保钱包存在并加行锁；所有账本操作都以此串行化同一用户
CREATE OR REPLACE FUNCTION ledger_lock_wallet(p_user BIGINT) RETURNS void
LANGUAGE plpgsql AS $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM wallets WHERE user_id = p_user) THEN
    INSERT INTO wallets (user_id, compute_balance, frozen_compute) VALUES (p_user, 0, 0)
    ON CONFLICT (user_id) DO NOTHING;
  END IF;
  PERFORM 1 FROM wallets WHERE user_id = p_user FOR UPDATE;
END $$;

-- 用批次重算钱包汇总值，返回新余额
CREATE OR REPLACE FUNCTION ledger_sync_wallet(p_user BIGINT) RETURNS NUMERIC
LANGUAGE plpgsql AS $$
DECLARE
  v_balance NUMERIC;
  v_frozen NUMERIC;
BEGIN
  SELECT COALESCE(SUM(remaining + frozen), 0), COALESCE(SUM(frozen), 0)
    INTO v_balance, v_frozen
  FROM credit_lots WHERE user_id = p_user;
  UPDATE wallets SET compute_balance = v_balance, frozen_compute = v_frozen, updated_at = now()
  WHERE user_id = p_user;
  RETURN v_balance;
END $$;

-- 通用余额批次（永不过期，每个用户一个），不存在就新建
CREATE OR REPLACE FUNCTION ledger_general_lot(p_user BIGINT) RETURNS BIGINT
LANGUAGE plpgsql AS $$
DECLARE
  v_id BIGINT;
BEGIN
  SELECT id INTO v_id FROM credit_lots WHERE user_id = p_user AND source = 'balance' FOR UPDATE;
  IF v_id IS NULL THEN
    INSERT INTO credit_lots (user_id, source, amount, remaining)
    VALUES (p_user, 'balance', 0, 0) RETURNING id INTO v_id;
  END IF;
  RETURN v_id;
END $$;

-- 可用额度 = 有效批次的正剩余之和 + 欠额（负数）
CREATE OR REPLACE FUNCTION ledger_available(p_user BIGINT) RETURNS NUMERIC
LANGUAGE sql STABLE AS $$
  SELECT COALESCE(SUM(remaining) FILTER (
           WHERE status = 'active' AND remaining > 0 AND (expires_at IS NULL OR expires_at > now())), 0)
       + LEAST(COALESCE(MIN(remaining) FILTER (WHERE source = 'balance'), 0), 0)
  FROM credit_lots WHERE user_id = p_user;
$$;

-- 退回额度的改投目标：当期订阅批次，否则通用余额批次
CREATE OR REPLACE FUNCTION ledger_redirect_target(p_user BIGINT) RETURNS BIGINT
LANGUAGE plpgsql AS $$
DECLARE
  v_id BIGINT;
BEGIN
  SELECT id INTO v_id FROM credit_lots
  WHERE user_id = p_user AND source = 'subscription' AND status = 'active' AND expires_at > now()
  ORDER BY expires_at DESC, id DESC LIMIT 1
  FOR UPDATE;
  IF v_id IS NULL THEN
    v_id := ledger_general_lot(p_user);
  END IF;
  RETURN v_id;
END $$;

-- 按扣点顺序取额度。p_freeze_id 非空时转入冻结并记录分配；为空时直接消耗。返回实际取到的数量
CREATE OR REPLACE FUNCTION ledger_take(p_user BIGINT, p_amount NUMERIC, p_freeze_id BIGINT, p_ref_type TEXT, p_ref_id TEXT)
RETURNS NUMERIC
LANGUAGE plpgsql AS $$
DECLARE
  r RECORD;
  v_left NUMERIC := p_amount;
  v_part NUMERIC;
  v_seq INT := 0;
BEGIN
  IF p_amount <= 0 THEN
    RETURN 0;
  END IF;
  IF p_freeze_id IS NOT NULL THEN
    SELECT COALESCE(MAX(seq), 0) INTO v_seq FROM balance_freeze_allocations WHERE freeze_id = p_freeze_id;
  END IF;
  FOR r IN
    SELECT id, remaining FROM credit_lots
    WHERE user_id = p_user AND status = 'active' AND remaining > 0
      AND (expires_at IS NULL OR expires_at > now())
    ORDER BY CASE WHEN source = 'subscription' THEN 0 WHEN expires_at IS NOT NULL THEN 1 ELSE 2 END,
             expires_at NULLS LAST, id
    FOR UPDATE
  LOOP
    EXIT WHEN v_left <= 0;
    v_part := LEAST(r.remaining, v_left);
    IF p_freeze_id IS NOT NULL THEN
      UPDATE credit_lots SET remaining = remaining - v_part, frozen = frozen + v_part, updated_at = now() WHERE id = r.id;
      v_seq := v_seq + 1;
      INSERT INTO balance_freeze_allocations (freeze_id, lot_id, amount, seq) VALUES (p_freeze_id, r.id, v_part, v_seq);
    ELSE
      UPDATE credit_lots SET remaining = remaining - v_part, updated_at = now() WHERE id = r.id;
      INSERT INTO credit_lot_movements (user_id, lot_id, kind, amount, ref_type, ref_id)
      VALUES (p_user, r.id, 'consume', v_part, COALESCE(p_ref_type, ''), COALESCE(p_ref_id, ''));
    END IF;
    v_left := v_left - v_part;
  END LOOP;
  RETURN p_amount - v_left;
END $$;

-- 把冻结中的额度按"最后动用的先退"退回；原批次失效时改投。返回退回数量
CREATE OR REPLACE FUNCTION ledger_return_alloc(p_user BIGINT, p_freeze_id BIGINT, p_amount NUMERIC, p_ref_type TEXT, p_ref_id TEXT)
RETURNS NUMERIC
LANGUAGE plpgsql AS $$
DECLARE
  a RECORD;
  v_left NUMERIC := p_amount;
  v_part NUMERIC;
  v_target BIGINT;
BEGIN
  IF p_amount <= 0 THEN
    RETURN 0;
  END IF;
  FOR a IN
    SELECT al.id, al.lot_id, al.amount, l.status, l.expires_at
    FROM balance_freeze_allocations al JOIN credit_lots l ON l.id = al.lot_id
    WHERE al.freeze_id = p_freeze_id
    ORDER BY al.seq DESC
    FOR UPDATE OF al, l
  LOOP
    EXIT WHEN v_left <= 0;
    v_part := LEAST(a.amount, v_left);
    IF a.status = 'active' AND (a.expires_at IS NULL OR a.expires_at > now()) THEN
      UPDATE credit_lots SET frozen = frozen - v_part, remaining = remaining + v_part, updated_at = now() WHERE id = a.lot_id;
    ELSE
      v_target := ledger_redirect_target(p_user);
      UPDATE credit_lots SET frozen = frozen - v_part, updated_at = now() WHERE id = a.lot_id;
      UPDATE credit_lots SET remaining = remaining + v_part, updated_at = now() WHERE id = v_target;
      INSERT INTO credit_lot_movements (user_id, lot_id, kind, amount, related_lot_id, ref_type, ref_id)
      VALUES (p_user, a.lot_id, 'redirect', v_part, v_target, COALESCE(p_ref_type, ''), COALESCE(p_ref_id, ''));
    END IF;
    IF v_part >= a.amount THEN
      DELETE FROM balance_freeze_allocations WHERE id = a.id;
    ELSE
      UPDATE balance_freeze_allocations SET amount = amount - v_part WHERE id = a.id;
    END IF;
    v_left := v_left - v_part;
  END LOOP;
  RETURN p_amount - v_left;
END $$;

-- 从冻结中消耗额度（先锁定的先消耗）。返回消耗数量
CREATE OR REPLACE FUNCTION ledger_consume_alloc(p_user BIGINT, p_freeze_id BIGINT, p_amount NUMERIC, p_ref_type TEXT, p_ref_id TEXT)
RETURNS NUMERIC
LANGUAGE plpgsql AS $$
DECLARE
  a RECORD;
  v_left NUMERIC := p_amount;
  v_part NUMERIC;
BEGIN
  IF p_amount <= 0 THEN
    RETURN 0;
  END IF;
  FOR a IN
    SELECT al.id, al.lot_id, al.amount
    FROM balance_freeze_allocations al
    WHERE al.freeze_id = p_freeze_id
    ORDER BY al.seq ASC
    FOR UPDATE OF al
  LOOP
    EXIT WHEN v_left <= 0;
    v_part := LEAST(a.amount, v_left);
    UPDATE credit_lots SET frozen = frozen - v_part, updated_at = now() WHERE id = a.lot_id;
    INSERT INTO credit_lot_movements (user_id, lot_id, kind, amount, ref_type, ref_id)
    VALUES (p_user, a.lot_id, 'consume', v_part, COALESCE(p_ref_type, ''), COALESCE(p_ref_id, ''));
    IF v_part >= a.amount THEN
      DELETE FROM balance_freeze_allocations WHERE id = a.id;
    ELSE
      UPDATE balance_freeze_allocations SET amount = amount - v_part WHERE id = a.id;
    END IF;
    v_left := v_left - v_part;
  END LOOP;
  RETURN p_amount - v_left;
END $$;

-- 直接扣除（不经冻结）；不够的部分记为通用余额欠额
CREATE OR REPLACE FUNCTION ledger_take_or_debt(p_user BIGINT, p_amount NUMERIC, p_ref_type TEXT, p_ref_id TEXT)
RETURNS void
LANGUAGE plpgsql AS $$
DECLARE
  v_taken NUMERIC;
  v_general BIGINT;
BEGIN
  v_taken := ledger_take(p_user, p_amount, NULL, p_ref_type, p_ref_id);
  IF v_taken < p_amount THEN
    v_general := ledger_general_lot(p_user);
    UPDATE credit_lots SET remaining = remaining - (p_amount - v_taken), updated_at = now() WHERE id = v_general;
    INSERT INTO credit_lot_movements (user_id, lot_id, kind, amount, ref_type, ref_id)
    VALUES (p_user, v_general, 'debt', p_amount - v_taken, COALESCE(p_ref_type, ''), COALESCE(p_ref_id, ''));
  END IF;
END $$;

-- 结算单笔冻结（不写钱包流水）
CREATE OR REPLACE FUNCTION ledger_settle_freeze_core(p_freeze_id BIGINT, p_charge NUMERIC) RETURNS void
LANGUAGE plpgsql AS $$
DECLARE
  f RECORD;
  v_charge NUMERIC := GREATEST(COALESCE(p_charge, 0), 0);
BEGIN
  SELECT id, user_id, amount, ref_type, ref_id INTO f FROM balance_freezes WHERE id = p_freeze_id FOR UPDATE;
  IF v_charge <= f.amount THEN
    PERFORM ledger_return_alloc(f.user_id, f.id, f.amount - v_charge, f.ref_type, f.ref_id);
    PERFORM ledger_consume_alloc(f.user_id, f.id, v_charge, f.ref_type, f.ref_id);
  ELSE
    PERFORM ledger_consume_alloc(f.user_id, f.id, f.amount, f.ref_type, f.ref_id);
    PERFORM ledger_take_or_debt(f.user_id, v_charge - f.amount, f.ref_type, f.ref_id);
  END IF;
  UPDATE balance_freezes SET status = 'charged', released_at = now() WHERE id = f.id;
END $$;

-- 释放单笔冻结（全额退回）
CREATE OR REPLACE FUNCTION ledger_release_freeze_core(p_freeze_id BIGINT) RETURNS NUMERIC
LANGUAGE plpgsql AS $$
DECLARE
  f RECORD;
BEGIN
  SELECT id, user_id, amount, ref_type, ref_id INTO f FROM balance_freezes WHERE id = p_freeze_id FOR UPDATE;
  PERFORM ledger_return_alloc(f.user_id, f.id, f.amount, f.ref_type, f.ref_id);
  UPDATE balance_freezes SET status = 'released', released_at = now() WHERE id = f.id;
  RETURN f.amount;
END $$;

-- ---------------------------------------------------------------------------
-- 对外函数
-- ---------------------------------------------------------------------------

-- 入账。p_grant_key 非空时幂等：同一 key 只生效一次（created=false 表示重复）
CREATE OR REPLACE FUNCTION ledger_grant(
  p_user BIGINT, p_amount NUMERIC, p_source TEXT, p_expires_at TIMESTAMPTZ, p_grant_key TEXT,
  p_tx_type TEXT, p_ref_type TEXT, p_ref_id TEXT, p_remark TEXT)
RETURNS TABLE (lot_id BIGINT, created BOOLEAN)
LANGUAGE plpgsql AS $$
DECLARE
  v_amount NUMERIC := round(p_amount, 6);
  v_lot BIGINT;
  v_general BIGINT;
  v_general_remaining NUMERIC;
  v_repay NUMERIC := 0;
  v_balance NUMERIC;
BEGIN
  IF v_amount IS NULL OR v_amount <= 0 THEN
    RAISE EXCEPTION 'INVALID_AMOUNT';
  END IF;
  PERFORM ledger_lock_wallet(p_user);
  IF p_grant_key IS NOT NULL THEN
    SELECT id INTO v_lot FROM credit_lots WHERE grant_key = p_grant_key;
    IF v_lot IS NOT NULL THEN
      RETURN QUERY SELECT v_lot, false;
      RETURN;
    END IF;
  END IF;

  IF p_source = 'balance' THEN
    v_lot := ledger_general_lot(p_user);
    UPDATE credit_lots SET amount = amount + v_amount, remaining = remaining + v_amount, updated_at = now() WHERE id = v_lot;
    INSERT INTO credit_lot_movements (user_id, lot_id, kind, amount, ref_type, ref_id)
    VALUES (p_user, v_lot, 'grant', v_amount, COALESCE(p_ref_type, ''), COALESCE(p_ref_id, ''));
  ELSE
    SELECT id, remaining INTO v_general, v_general_remaining
    FROM credit_lots WHERE user_id = p_user AND source = 'balance' FOR UPDATE;
    IF v_general IS NOT NULL AND v_general_remaining < 0 THEN
      v_repay := LEAST(-v_general_remaining, v_amount);
      UPDATE credit_lots SET remaining = remaining + v_repay, updated_at = now() WHERE id = v_general;
    END IF;
    INSERT INTO credit_lots (user_id, source, amount, remaining, expires_at, grant_key, ref_type, ref_id)
    VALUES (p_user, p_source, v_amount, v_amount - v_repay, p_expires_at, p_grant_key,
            COALESCE(p_ref_type, ''), COALESCE(p_ref_id, ''))
    RETURNING id INTO v_lot;
    INSERT INTO credit_lot_movements (user_id, lot_id, kind, amount, ref_type, ref_id)
    VALUES (p_user, v_lot, 'grant', v_amount, COALESCE(p_ref_type, ''), COALESCE(p_ref_id, ''));
    IF v_repay > 0 THEN
      INSERT INTO credit_lot_movements (user_id, lot_id, kind, amount, related_lot_id, ref_type, ref_id)
      VALUES (p_user, v_lot, 'repay', v_repay, v_general, COALESCE(p_ref_type, ''), COALESCE(p_ref_id, ''));
    END IF;
  END IF;

  v_balance := ledger_sync_wallet(p_user);
  INSERT INTO wallet_transactions (user_id, type, direction, amount, balance_after, ref_type, ref_id, remark, lot_id)
  VALUES (p_user, p_tx_type, 'in', v_amount, v_balance, COALESCE(p_ref_type, ''), COALESCE(p_ref_id, ''), COALESCE(p_remark, ''), v_lot);
  RETURN QUERY SELECT v_lot, true;
END $$;

-- 冻结或调整冻结额，返回冻结记录 ID；余额不足时抛出 INSUFFICIENT_BALANCE
CREATE OR REPLACE FUNCTION ledger_freeze(p_user BIGINT, p_amount NUMERIC, p_ref_type TEXT, p_ref_id TEXT)
RETURNS BIGINT
LANGUAGE plpgsql AS $$
DECLARE
  v_amount NUMERIC := round(p_amount, 6);
  v_id BIGINT;
  v_old NUMERIC;
  v_delta NUMERIC;
BEGIN
  PERFORM ledger_lock_wallet(p_user);
  SELECT id, amount INTO v_id, v_old FROM balance_freezes
  WHERE user_id = p_user AND ref_type = p_ref_type AND ref_id = p_ref_id AND status = 'frozen'
  ORDER BY id LIMIT 1 FOR UPDATE;
  IF v_id IS NOT NULL THEN
    v_delta := v_amount - v_old;
    IF v_delta > 0 THEN
      IF ledger_available(p_user) < v_delta THEN
        RAISE EXCEPTION 'INSUFFICIENT_BALANCE';
      END IF;
      PERFORM ledger_take(p_user, v_delta, v_id, p_ref_type, p_ref_id);
    ELSIF v_delta < 0 THEN
      PERFORM ledger_return_alloc(p_user, v_id, -v_delta, p_ref_type, p_ref_id);
    END IF;
    IF v_delta <> 0 THEN
      UPDATE balance_freezes SET amount = v_amount WHERE id = v_id;
    END IF;
  ELSE
    IF v_amount <= 0 THEN
      RETURN NULL;
    END IF;
    IF ledger_available(p_user) < v_amount THEN
      RAISE EXCEPTION 'INSUFFICIENT_BALANCE';
    END IF;
    INSERT INTO balance_freezes (user_id, amount, ref_type, ref_id, status)
    VALUES (p_user, v_amount, p_ref_type, p_ref_id, 'frozen') RETURNING id INTO v_id;
    PERFORM ledger_take(p_user, v_amount, v_id, p_ref_type, p_ref_id);
  END IF;
  PERFORM ledger_sync_wallet(p_user);
  RETURN v_id;
END $$;

-- 按业务引用结算。返回结算前的冻结总额（0 表示没有有效冻结，调用方按原逻辑处理）
CREATE OR REPLACE FUNCTION ledger_settle(
  p_user BIGINT, p_actual NUMERIC, p_ref_type TEXT, p_ref_id TEXT, p_tx_type TEXT, p_remark TEXT)
RETURNS NUMERIC
LANGUAGE plpgsql AS $$
DECLARE
  f RECORD;
  v_locked NUMERIC;
  v_charge NUMERIC := GREATEST(round(COALESCE(p_actual, 0), 6), 0);
  v_left NUMERIC;
  v_part NUMERIC;
  v_count INT;
  v_i INT := 0;
  v_balance NUMERIC;
BEGIN
  PERFORM ledger_lock_wallet(p_user);
  SELECT COALESCE(SUM(amount), 0), COUNT(*) INTO v_locked, v_count FROM balance_freezes
  WHERE user_id = p_user AND ref_type = p_ref_type AND ref_id = p_ref_id AND status = 'frozen';
  IF v_locked <= 0 THEN
    RETURN 0;
  END IF;
  v_left := v_charge;
  FOR f IN
    SELECT id, amount FROM balance_freezes
    WHERE user_id = p_user AND ref_type = p_ref_type AND ref_id = p_ref_id AND status = 'frozen'
    ORDER BY id FOR UPDATE
  LOOP
    v_i := v_i + 1;
    IF v_i = v_count THEN
      v_part := v_left;
    ELSE
      v_part := LEAST(v_left, f.amount);
    END IF;
    PERFORM ledger_settle_freeze_core(f.id, v_part);
    v_left := v_left - v_part;
  END LOOP;
  v_balance := ledger_sync_wallet(p_user);
  IF v_charge > 0 THEN
    INSERT INTO wallet_transactions (user_id, type, direction, amount, balance_after, ref_type, ref_id, remark)
    VALUES (p_user, p_tx_type, 'out', v_charge, v_balance, p_ref_type, p_ref_id, COALESCE(p_remark, ''));
  END IF;
  RETURN v_locked;
END $$;

-- 按业务引用释放全部冻结，返回释放总额
CREATE OR REPLACE FUNCTION ledger_release(p_user BIGINT, p_ref_type TEXT, p_ref_id TEXT)
RETURNS NUMERIC
LANGUAGE plpgsql AS $$
DECLARE
  f RECORD;
  v_total NUMERIC := 0;
BEGIN
  PERFORM ledger_lock_wallet(p_user);
  FOR f IN
    SELECT id FROM balance_freezes
    WHERE user_id = p_user AND ref_type = p_ref_type AND ref_id = p_ref_id AND status = 'frozen'
    ORDER BY id DESC FOR UPDATE
  LOOP
    v_total := v_total + ledger_release_freeze_core(f.id);
  END LOOP;
  IF v_total > 0 THEN
    PERFORM ledger_sync_wallet(p_user);
  END IF;
  RETURN v_total;
END $$;

-- 按冻结记录 ID 结算（运营兜底使用），写扣费流水；返回扣费金额
CREATE OR REPLACE FUNCTION ledger_settle_freeze(p_freeze_id BIGINT, p_charge NUMERIC, p_tx_type TEXT, p_remark TEXT)
RETURNS NUMERIC
LANGUAGE plpgsql AS $$
DECLARE
  f RECORD;
  v_charge NUMERIC := GREATEST(round(COALESCE(p_charge, 0), 6), 0);
  v_balance NUMERIC;
BEGIN
  SELECT user_id, ref_type, ref_id, status INTO f FROM balance_freezes WHERE id = p_freeze_id;
  IF f.user_id IS NULL THEN
    RETURN 0;
  END IF;
  PERFORM ledger_lock_wallet(f.user_id);
  SELECT user_id, ref_type, ref_id, status INTO f FROM balance_freezes WHERE id = p_freeze_id FOR UPDATE;
  IF f.status <> 'frozen' THEN
    RETURN 0;
  END IF;
  PERFORM ledger_settle_freeze_core(p_freeze_id, v_charge);
  v_balance := ledger_sync_wallet(f.user_id);
  IF v_charge > 0 THEN
    INSERT INTO wallet_transactions (user_id, type, direction, amount, balance_after, ref_type, ref_id, remark)
    VALUES (f.user_id, p_tx_type, 'out', v_charge, v_balance, f.ref_type, f.ref_id, COALESCE(p_remark, ''));
  END IF;
  RETURN v_charge;
END $$;

-- 按冻结记录 ID 释放；返回释放金额（已不是冻结状态时返回 0）
CREATE OR REPLACE FUNCTION ledger_release_freeze(p_freeze_id BIGINT)
RETURNS NUMERIC
LANGUAGE plpgsql AS $$
DECLARE
  v_user BIGINT;
  v_status TEXT;
  v_amount NUMERIC;
BEGIN
  SELECT user_id INTO v_user FROM balance_freezes WHERE id = p_freeze_id;
  IF v_user IS NULL THEN
    RETURN 0;
  END IF;
  PERFORM ledger_lock_wallet(v_user);
  SELECT status INTO v_status FROM balance_freezes WHERE id = p_freeze_id FOR UPDATE;
  IF v_status <> 'frozen' THEN
    RETURN 0;
  END IF;
  v_amount := ledger_release_freeze_core(p_freeze_id);
  PERFORM ledger_sync_wallet(v_user);
  RETURN v_amount;
END $$;

-- 从冻结中分段扣费（工作流逐步确认）：最多扣到冻结额为止，冻结额相应减少。返回实扣金额
CREATE OR REPLACE FUNCTION ledger_charge_from_freeze(
  p_user BIGINT, p_amount NUMERIC, p_ref_type TEXT, p_ref_id TEXT, p_tx_type TEXT, p_remark TEXT)
RETURNS NUMERIC
LANGUAGE plpgsql AS $$
DECLARE
  f RECORD;
  v_left NUMERIC := GREATEST(round(COALESCE(p_amount, 0), 6), 0);
  v_part NUMERIC;
  v_charged NUMERIC := 0;
  v_balance NUMERIC;
BEGIN
  PERFORM ledger_lock_wallet(p_user);
  FOR f IN
    SELECT id, amount FROM balance_freezes
    WHERE user_id = p_user AND ref_type = p_ref_type AND ref_id = p_ref_id AND status = 'frozen'
    ORDER BY id FOR UPDATE
  LOOP
    EXIT WHEN v_left <= 0;
    v_part := LEAST(v_left, f.amount);
    PERFORM ledger_consume_alloc(p_user, f.id, v_part, p_ref_type, p_ref_id);
    IF v_part >= f.amount THEN
      UPDATE balance_freezes SET amount = 0, status = 'charged', released_at = now() WHERE id = f.id;
    ELSE
      UPDATE balance_freezes SET amount = amount - v_part WHERE id = f.id;
    END IF;
    v_left := v_left - v_part;
    v_charged := v_charged + v_part;
  END LOOP;
  IF v_charged > 0 THEN
    v_balance := ledger_sync_wallet(p_user);
    INSERT INTO wallet_transactions (user_id, type, direction, amount, balance_after, ref_type, ref_id, remark)
    VALUES (p_user, p_tx_type, 'out', v_charged, v_balance, p_ref_type, p_ref_id, COALESCE(p_remark, ''));
  END IF;
  RETURN v_charged;
END $$;

-- 不经冻结的直接扣费，返回钱包流水 ID。p_allow_debt=false 时余额不足抛出 INSUFFICIENT_BALANCE
CREATE OR REPLACE FUNCTION ledger_debit(
  p_user BIGINT, p_amount NUMERIC, p_allow_debt BOOLEAN, p_tx_type TEXT, p_ref_type TEXT, p_ref_id TEXT, p_remark TEXT)
RETURNS BIGINT
LANGUAGE plpgsql AS $$
DECLARE
  v_amount NUMERIC := round(p_amount, 6);
  v_balance NUMERIC;
  v_tx BIGINT;
BEGIN
  IF v_amount IS NULL OR v_amount <= 0 THEN
    RAISE EXCEPTION 'INVALID_AMOUNT';
  END IF;
  PERFORM ledger_lock_wallet(p_user);
  IF NOT p_allow_debt AND ledger_available(p_user) < v_amount THEN
    RAISE EXCEPTION 'INSUFFICIENT_BALANCE';
  END IF;
  PERFORM ledger_take_or_debt(p_user, v_amount, p_ref_type, p_ref_id);
  v_balance := ledger_sync_wallet(p_user);
  INSERT INTO wallet_transactions (user_id, type, direction, amount, balance_after, ref_type, ref_id, remark)
  VALUES (p_user, p_tx_type, 'out', v_amount, v_balance, COALESCE(p_ref_type, ''), COALESCE(p_ref_id, ''), COALESCE(p_remark, ''))
  RETURNING id INTO v_tx;
  RETURN v_tx;
END $$;

-- 关闭批次（过期或作废）：清除未锁定的剩余额度，锁定部分等结算或释放时改投。返回清除数量
CREATE OR REPLACE FUNCTION ledger_close_lot(p_lot_id BIGINT, p_status TEXT, p_tx_type TEXT, p_remark TEXT)
RETURNS NUMERIC
LANGUAGE plpgsql AS $$
DECLARE
  v_user BIGINT;
  l RECORD;
  v_amount NUMERIC;
  v_balance NUMERIC;
BEGIN
  IF p_status NOT IN ('expired', 'voided') THEN
    RAISE EXCEPTION 'INVALID_LOT_STATUS';
  END IF;
  SELECT user_id INTO v_user FROM credit_lots WHERE id = p_lot_id;
  IF v_user IS NULL THEN
    RETURN 0;
  END IF;
  PERFORM ledger_lock_wallet(v_user);
  SELECT id, source, status, remaining INTO l FROM credit_lots WHERE id = p_lot_id FOR UPDATE;
  IF l.status <> 'active' OR l.source = 'balance' THEN
    RETURN 0;
  END IF;
  v_amount := GREATEST(l.remaining, 0);
  UPDATE credit_lots SET remaining = remaining - v_amount, status = p_status, closed_at = now(), updated_at = now()
  WHERE id = p_lot_id;
  v_balance := ledger_sync_wallet(v_user);
  IF v_amount > 0 THEN
    INSERT INTO credit_lot_movements (user_id, lot_id, kind, amount)
    VALUES (v_user, p_lot_id, CASE WHEN p_status = 'expired' THEN 'expire' ELSE 'void' END, v_amount);
    INSERT INTO wallet_transactions (user_id, type, direction, amount, balance_after, ref_type, ref_id, remark, lot_id)
    VALUES (v_user, p_tx_type, 'out', v_amount, v_balance, 'credit_lot', p_lot_id::text, COALESCE(p_remark, ''), p_lot_id);
  END IF;
  RETURN v_amount;
END $$;

-- 把直接写入 wallets / balance_freezes 的旧数据纳入账本：没有分配记录的冻结由通用余额批次承担，
-- 钱包余额与批次合计的差额记入通用余额批次。只用于迁移和测试夹具，正常业务不会调用。
CREATE OR REPLACE FUNCTION ledger_adopt_legacy(p_user BIGINT) RETURNS void
LANGUAGE plpgsql AS $$
DECLARE
  v_general BIGINT;
  f RECORD;
  v_wallet NUMERIC;
  v_total NUMERIC;
BEGIN
  PERFORM 1 FROM wallets WHERE user_id = p_user FOR UPDATE;
  IF NOT FOUND THEN
    RETURN;
  END IF;
  v_general := ledger_general_lot(p_user);
  FOR f IN
    SELECT b.id, b.amount FROM balance_freezes b
    WHERE b.user_id = p_user AND b.status = 'frozen' AND b.amount > 0
      AND NOT EXISTS (SELECT 1 FROM balance_freeze_allocations a WHERE a.freeze_id = b.id)
    ORDER BY b.id
  LOOP
    INSERT INTO balance_freeze_allocations (freeze_id, lot_id, amount, seq) VALUES (f.id, v_general, f.amount, 1);
    UPDATE credit_lots SET frozen = frozen + f.amount, updated_at = now() WHERE id = v_general;
  END LOOP;
  SELECT COALESCE(compute_balance, 0) INTO v_wallet FROM wallets WHERE user_id = p_user;
  SELECT COALESCE(SUM(remaining + frozen), 0) INTO v_total FROM credit_lots WHERE user_id = p_user;
  IF v_wallet <> v_total THEN
    UPDATE credit_lots
    SET remaining = remaining + (v_wallet - v_total),
        amount = amount + GREATEST(v_wallet - v_total, 0),
        updated_at = now()
    WHERE id = v_general;
  END IF;
  PERFORM ledger_sync_wallet(p_user);
END $$;

-- 现有余额纳入账本（项目未上线，仅让开发/测试库满足账本等式）
SELECT ledger_adopt_legacy(w.user_id)
FROM wallets w
WHERE COALESCE(w.compute_balance, 0) <> 0
   OR EXISTS (SELECT 1 FROM balance_freezes b WHERE b.user_id = w.user_id AND b.status = 'frozen' AND b.amount > 0);
