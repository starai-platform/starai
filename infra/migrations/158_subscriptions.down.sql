DROP INDEX IF EXISTS users_stripe_customer_uidx;
ALTER TABLE users DROP COLUMN IF EXISTS stripe_customer_id;
DROP TABLE IF EXISTS stripe_events;
DROP TABLE IF EXISTS subscription_grants;
DROP TABLE IF EXISTS subscriptions;
DROP TABLE IF EXISTS subscription_plan_prices;
DROP TABLE IF EXISTS subscription_plans;
