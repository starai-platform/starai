export type PlanCurrency = "JPY" | "USD";
export type PlanInterval = "month" | "year";

export type PlanPrice = {
  currency: PlanCurrency;
  unit_amount: number;
  tax_behavior?: string;
};

export type SubscriptionPlan = {
  code: string;
  name: string;
  description: string;
  tier_rank: number;
  interval: PlanInterval;
  monthly_credits: number;
  is_enabled: boolean;
  sort_order: number;
  prices: PlanPrice[];
};

export type SubscriptionGrant = {
  kind: "period" | "upgrade";
  credits: number;
  plan_name: string;
  window_start: string;
  window_end: string;
  created_at: string;
};

export type SubscriptionStatus = "incomplete" | "active" | "suspended" | "canceled" | "expired";

export type MySubscription = {
  public_id: string;
  status: SubscriptionStatus;
  currency: PlanCurrency;
  plan: SubscriptionPlan;
  pending_plan?: SubscriptionPlan | null;
  current_period_start: string | null;
  current_period_end: string | null;
  cancel_at_period_end: boolean;
  next_charge_amount?: number | null;
  grants: SubscriptionGrant[];
};

export type MySubscriptionResponse = {
  subscription: MySubscription | null;
  plans: SubscriptionPlan[];
  locked_currency: string;
  has_open_subscription: boolean;
};

export function planPrice(plan: SubscriptionPlan, currency: string): PlanPrice | undefined {
  return plan.prices.find((price) => price.currency === currency);
}

export function formatPlanAmount(amount: number, currency: string, locale: string) {
  try {
    return new Intl.NumberFormat(locale, { style: "currency", currency, maximumFractionDigits: currency === "JPY" ? 0 : 2 }).format(amount);
  } catch {
    return `${currency} ${amount}`;
  }
}

/** JPY prices are tax inclusive and USD prices exclude tax unless Stripe says otherwise. */
export function taxIncluded(price: PlanPrice) {
  if (price.tax_behavior === "inclusive") return true;
  if (price.tax_behavior === "exclusive") return false;
  return price.currency === "JPY";
}

export function addInterval(from: Date, interval: PlanInterval) {
  const next = new Date(from);
  if (interval === "year") next.setFullYear(next.getFullYear() + 1);
  else next.setMonth(next.getMonth() + 1);
  return next;
}
