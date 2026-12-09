-- 各入账来源的默认有效天数；null 表示永不过期。修改只影响之后的入账。
INSERT INTO system_configs (key, value, updated_at)
VALUES ('credit_lot_expiry_days',
        '{"signup_bonus":30,"package":180,"card":null,"checkin":null,"referral":null}'::jsonb,
        now())
ON CONFLICT (key) DO NOTHING;
