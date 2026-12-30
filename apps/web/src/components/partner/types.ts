export type PartnerDTO = {
  public_id: string;
  level: 1 | 2;
  name: string;
  rate_bp: number;
  rate_percent: number;
  status: "active" | "stopped";
  stop_type?: "normal" | "violation";
  bound: boolean;
  user_label?: string;
  parent_name?: string;
  created_at: string;
  stopped_at?: string;
};

export type PartnerView = { is_partner: boolean; partner?: PartnerDTO; can_manage: boolean; can_edit: boolean };

export type PartnerCode = { id: number; code: string; label: string; status: "active" | "disabled"; created_at: string };

export type StatsRow = {
  key: string;
  label: string;
  registrations: number;
  paying_users: number;
  paid_amount: number;
  commission: number;
  my_commission?: number;
};

export type PartnerStats = { totals: StatsRow; partners?: StatsRow[]; codes: StatsRow[]; series: StatsRow[] };

export type PartnerUser = { user: string; registered_at: string; code: string; partner_name: string; paid: boolean; paid_total: number; source: string };

export type PartnerCommission = {
  id: number;
  order_no: string;
  user: string;
  partner_name: string;
  share_level: number;
  order_type: string;
  order_amount: number;
  base_amount: number;
  rate_percent: number;
  amount: number;
  refunded: number;
  net: number;
  status: "pending" | "settled" | "cancelled";
  earned_at: string;
  statement_id?: string;
};

export type PartnerStatement = {
  public_id: string;
  partner_public_id: string;
  partner_name: string;
  partner_level: number;
  period: string;
  commission_total: number;
  clawback_total: number;
  adjustment_total: number;
  settle_amount: number;
  status: "pending_approval" | "posted" | "withheld";
  created_at: string;
  posted_at?: string;
};

export type PartnerAdjustment = { kind: "clawback" | "manual"; amount: number; order_no?: string; reason: string; created_at: string };

export type StatementDetail = { statement: PartnerStatement; commissions: PartnerCommission[]; adjustments: PartnerAdjustment[] };

export type PartnerBalance = {
  balance: number;
  unsettled: number;
  frozen: boolean;
  total: number;
  transactions: { amount: number; balance_after: number; remark: string; statement_id?: string; created_at: string }[];
};

export type Paged<T> = { items: T[]; total: number; page: number; page_size: number };

/** Formats a USD amount, e.g. -3 → "-US$3.00". */
export function usd(value: number | undefined): string {
  const v = Number(value || 0);
  const sign = v < 0 ? "-" : "";
  return sign + "US$" + Math.abs(v).toFixed(2);
}

export function partnerLink(code: string): string {
  const origin = typeof window === "undefined" ? "" : window.location.origin;
  return origin + "/?referral_code=" + encodeURIComponent(code);
}

export function shortTime(iso: string | undefined, locale: string): string {
  if (!iso) return "--";
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? "--" : d.toLocaleString(locale, { year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit" });
}

/** The last `days` days (UTC) as from/to dates for the stats API (to is inclusive). */
export function lastDays(days: number, now = new Date()): { from: string; to: string } {
  const to = new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), now.getUTCDate()));
  const from = new Date(to.getTime() - (days - 1) * 86400000);
  return { from: from.toISOString().slice(0, 10), to: to.toISOString().slice(0, 10) };
}
