export type PlanTerm = "month" | "year";

export type TierEntitlements = {
  max_resolution: "480p" | "720p" | "1080p" | string;
  watermark?: boolean;
  watermark_required?: boolean;
  commercial_use: boolean;
  max_concurrent_jobs: number;
  queue_priority: "normal" | "high" | string;
  allowed_model_codes: string[];
};

export type MyEntitlementsResponse = {
  tier_code: string;
  tier_source: "subscription" | "recharge" | "free" | "admin_override" | "disabled" | string;
  plan_code?: string;
  plan_name?: string;
  entitlements: TierEntitlements;
  usage: {
    active_jobs: number;
    max_concurrent_jobs: number;
  };
  override: {
    tier_code: string;
    expires_at: string;
    reason?: string;
  } | null;
};

export type SubscriptionPlan = {
  code: string;
  name: string;
  description: string;
  tier_rank: number;
  monthly_credits: number;
  monthly_price: number;
  annual_price: number | null;
  annual_saving_percent: number;
  is_enabled: boolean;
  sort_order: number;
  entitlements?: TierEntitlements;
};

export type PurchaseStatus = "active" | "queued" | "ended";

export type PlanPurchase = {
  public_id: string;
  plan_code: string;
  plan_name: string;
  tier_rank: number;
  term: PlanTerm;
  months: number;
  order_no: string;
  amount: number;
  currency: string;
  starts_at: string;
  ends_at: string;
  status: PurchaseStatus;
  created_at: string;
  user_public_id?: string;
  nickname?: string;
};

export type PlanGrant = {
  id: number;
  purchase_public_id: string;
  month_index: number;
  months: number;
  kind: "month" | "upgrade";
  plan_name: string;
  credits: number;
  window_start: string;
  window_end: string;
  granted_at: string | null;
  order_no: string;
};

export type CurrentPlan = {
  purchase: PlanPurchase;
  plan: SubscriptionPlan;
  month_index: number;
  window_start: string;
  window_end: string;
  credits: number;
};

export type UpgradeQuote = {
  plan_code: string;
  plan_name: string;
  term: PlanTerm;
  amount: number;
  currency: string;
  remaining_months: number;
  credits_now: number;
  monthly_credits: number;
  window_end: string;
  purchase_ends_at: string;
  available: boolean;
  reason?: string;
  reason_code?: "no_annual" | "no_gain" | "not_higher" | "unavailable";
};

export type PurchasePreview = {
  starts_at: string;
  month_ends_at: string;
  year_ends_at: string;
  extends: boolean;
};

/** One paid plan order: a purchase, or an upgrade with the price difference paid. */
export type PlanPayment = {
  order_no: string;
  order_type: "plan" | "plan_upgrade";
  plan_name: string;
  term: PlanTerm;
  amount: number;
  currency: string;
  paid_at: string;
};

export type MyPlanResponse = {
  currency: string;
  plans: SubscriptionPlan[];
  current: CurrentPlan | null;
  membership_ends_at: string | null;
  queued: PlanPurchase[];
  purchases: PlanPurchase[];
  payments: PlanPayment[];
  upcoming: PlanGrant[];
  grants: PlanGrant[];
  preview: PurchasePreview;
  upgrades: UpgradeQuote[];
};

export type PaymentConfig = {
  payment_enabled?: boolean;
  payment_provider?: string;
  payment_currency?: string;
  payment_mock_mode?: boolean;
  payment_unavailable_reason?: string;
};

export type PlanOrder = {
  order_no: string;
  status: string;
  amount: number;
  currency: string;
  checkout_url?: string;
  order_type?: string;
  plan_name?: string;
};

export function termPrice(plan: SubscriptionPlan, term: PlanTerm): number | null {
  return term === "year" ? plan.annual_price : plan.monthly_price;
}

/** Empty allowlist means every model is available (same rule as runtime ModelAllowed). */
export function modelAccessText(
  codes: string[] | undefined | null,
  labels: { all: string; limited: (list: string) => string }
): string {
  const list = (codes || []).map((code) => code.trim()).filter(Boolean);
  if (list.length === 0) return labels.all;
  return labels.limited(list.join(", "));
}

export function entitlementHasWatermark(ent: Pick<TierEntitlements, "watermark" | "watermark_required"> | undefined | null): boolean {
  return !!(ent?.watermark_required || ent?.watermark);
}

export function formatPlanAmount(amount: number, currency: string, locale: string) {
  try {
    return new Intl.NumberFormat(locale, { style: "currency", currency, maximumFractionDigits: currency === "JPY" ? 0 : 2 }).format(amount);
  } catch {
    return `${currency} ${amount}`;
  }
}

/** Date and time in the user's locale and time zone. */
export function formatPlanTime(value: string | Date, locale: string) {
  try {
    return new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeStyle: "short" }).format(new Date(value));
  } catch {
    return String(value);
  }
}
