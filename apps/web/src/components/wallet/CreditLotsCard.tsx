"use client";

import { useEffect, useState } from "react";
import { api } from "@/lib/api";
import { useI18n } from "@/i18n/I18nProvider";

export type CreditLot = {
  id: number;
  source: string;
  amount: number;
  remaining: number;
  frozen: number;
  expires_at: string | null;
  status: string;
  created_at: string;
};

export type CreditSummary = {
  available: number;
  debt: number;
  by_source: Record<string, number>;
  next_expiry: string | null;
  next_expiry_amount: number;
  lots: CreditLot[];
};

const SOURCE_FALLBACK: Record<string, string> = {
  subscription: "包月套餐",
  package: "充值包",
  signup_bonus: "注册赠送",
  card: "卡密",
  checkin: "签到",
  referral: "推荐奖励",
  admin: "后台赠送",
  balance: "通用余额",
};

// Show subscription credits first, then the rest in the order they are consumed.
const SOURCE_ORDER = ["subscription", "signup_bonus", "package", "card", "checkin", "referral", "admin", "balance"];

export function creditSourceLabel(td: (key: string, fallback: string) => string, source: string) {
  return td(`wallet.credits.source.${source}`, SOURCE_FALLBACK[source] || source);
}

/** Usable compute grouped by source, with the soonest expiry and any outstanding debt. */
export function CreditLotsCard({ refreshKey }: { refreshKey?: number }) {
  const { td, formatDate } = useI18n();
  const [summary, setSummary] = useState<CreditSummary | null>(null);

  useEffect(() => {
    api<CreditSummary>("/api/wallet/credits").then(setSummary).catch(() => setSummary(null));
  }, [refreshKey]);

  if (!summary) return null;
  const sources = Object.entries(summary.by_source || {})
    .filter(([, amount]) => amount > 0)
    .sort(([a], [b]) => SOURCE_ORDER.indexOf(a) - SOURCE_ORDER.indexOf(b));

  return (
    <div className="soft-card mb-6 p-5" data-testid="credit-lots-card">
      <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
        <div className="text-sm font-semibold text-gray-900 dark:text-gray-100">{td("wallet.credits.title", "可用算力明细")}</div>
        <div className="text-xs text-gray-400">{td("wallet.credits.order", "扣点顺序：包月套餐算力优先，其次按到期时间先后，永不过期的最后使用")}</div>
      </div>
      {sources.length === 0 && summary.debt <= 0 ? (
        <div className="text-sm text-gray-400">{td("wallet.credits.empty", "暂无可用算力")}</div>
      ) : (
        <div className="grid gap-3 text-sm sm:grid-cols-4">
          {sources.map(([source, amount]) => (
            <div key={source} className="rounded-xl bg-gray-50 px-3 py-2 dark:bg-white/5">
              <div className="text-[11px] text-gray-400">{creditSourceLabel(td, source)}</div>
              <div className="mt-0.5 font-semibold text-gray-900 dark:text-gray-100">{amount.toFixed(2)}</div>
            </div>
          ))}
        </div>
      )}
      {summary.next_expiry && summary.next_expiry_amount > 0 && (
        <div className="mt-3 rounded-xl border border-amber-100 bg-amber-50 px-3 py-2 text-xs text-amber-700" data-testid="credit-next-expiry">
          {td("wallet.credits.nextExpiry", "{amount} 算力将于 {date} 到期", {
            amount: summary.next_expiry_amount.toFixed(2),
            date: formatDate(summary.next_expiry),
          })}
        </div>
      )}
      {summary.debt > 0 && (
        <div className="mt-3 rounded-xl border border-red-100 bg-red-50 px-3 py-2 text-xs text-red-600" data-testid="credit-debt">
          {td("wallet.credits.debt", "待抵扣 {amount} 算力：下次入账时会先抵扣这部分", { amount: summary.debt.toFixed(2) })}
        </div>
      )}
    </div>
  );
}
