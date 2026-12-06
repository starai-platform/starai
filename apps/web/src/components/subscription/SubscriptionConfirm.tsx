"use client";

import { useState } from "react";
import { X } from "lucide-react";
import { api } from "@/lib/api";
import { useI18n } from "@/i18n/I18nProvider";
import { addInterval, formatPlanAmount, planPrice, taxIncluded, type PlanCurrency, type SubscriptionPlan } from "./types";

/**
 * Final confirmation before payment (Japanese Specified Commercial Transactions Act):
 * amount, billing cycle, automatic renewal, next charge date and how to cancel.
 * Payment only starts after the user confirms here.
 */
export function SubscriptionConfirm({ plan, currency, onClose }: { plan: SubscriptionPlan; currency: PlanCurrency; onClose: () => void }) {
  const { td, locale, formatDate, formatNumber } = useI18n();
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState("");
  const price = planPrice(plan, currency);
  if (!price) return null;

  const cycle = plan.interval === "year" ? td("subscription.interval.year", "年付") : td("subscription.interval.month", "月付");
  const amount = `${formatPlanAmount(price.unit_amount, currency, locale)}${plan.interval === "year" ? td("subscription.perYear", "/年") : td("subscription.perMonth", "/月")}`;
  const tax = taxIncluded(price) ? td("subscription.taxIncluded", "含税") : td("subscription.taxExcluded", "不含税");

  const pay = async () => {
    setSubmitting(true);
    setError("");
    try {
      const result = await api<{ checkout_url: string }>("/api/subscriptions/checkout", {
        method: "POST",
        body: JSON.stringify({ plan_code: plan.code, currency }),
      });
      window.location.assign(result.checkout_url);
    } catch (err) {
      setError(err instanceof Error ? err.message : td("subscription.actionFailed", "操作失败"));
      setSubmitting(false);
    }
  };

  const rows: Array<[string, string]> = [
    [td("subscription.confirm.plan", "套餐"), plan.name],
    [td("subscription.confirm.amount", "金额"), `${amount} (${tax})`],
    [td("subscription.confirm.cycle", "计费周期"), cycle],
    [
      td("subscription.confirm.credits", "每月发放算力"),
      `${formatNumber(plan.monthly_credits)}${plan.interval === "year" ? ` · ${td("subscription.yearlyNote", "年付按月发放，共 12 次")}` : ""}`,
    ],
    [td("subscription.confirm.nextCharge", "下次扣款日"), formatDate(addInterval(new Date(), plan.interval))],
  ];

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/45 p-4" onClick={submitting ? undefined : onClose}>
      <div
        role="dialog"
        aria-modal="true"
        aria-labelledby="subscription-confirm-title"
        data-testid="subscription-confirm"
        className="w-full max-w-md rounded-2xl bg-white p-6 text-gray-900 shadow-xl dark:border dark:border-white/10 dark:bg-gray-950 dark:text-gray-100"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="mb-4 flex items-center justify-between">
          <h3 id="subscription-confirm-title" className="text-lg font-semibold">{td("subscription.confirm.title", "确认订阅")}</h3>
          <button type="button" onClick={onClose} disabled={submitting} aria-label={td("subscription.confirm.back", "返回")} className="rounded-lg p-1 text-gray-400 hover:bg-gray-100 dark:hover:bg-white/10">
            <X size={18} />
          </button>
        </div>
        <dl className="divide-y divide-gray-100 rounded-xl border border-gray-100 text-sm dark:divide-white/10 dark:border-white/10">
          {rows.map(([label, value]) => (
            <div key={label} className="flex justify-between gap-4 px-4 py-2.5">
              <dt className="shrink-0 text-gray-500 dark:text-gray-400">{label}</dt>
              <dd className="text-right font-medium">{value}</dd>
            </div>
          ))}
        </dl>
        <ul className="mt-4 space-y-2 text-xs leading-relaxed text-gray-500 dark:text-gray-400">
          <li>{td("subscription.confirm.autoRenew", "订阅会在每个计费周期结束时自动续费并扣款，直到你取消为止。")}</li>
          <li>{td("subscription.confirm.cancelHow", "解约方式：可随时在「我的订阅」中取消，取消后不再续费，当期权益保留到期末。")}</li>
          <li>{td("subscription.confirm.creditsNote", "订阅算力当月有效，不结转到下个月。")}</li>
        </ul>
        {error && <div className="mt-4 rounded-xl border border-red-100 bg-red-50 px-3 py-2 text-xs text-red-600">{error}</div>}
        <div className="mt-5 flex gap-2">
          <button type="button" onClick={onClose} disabled={submitting} className="flex-1 rounded-xl border border-gray-200 py-2.5 text-sm font-medium text-gray-700 hover:bg-gray-50 disabled:opacity-50 dark:border-white/10 dark:text-gray-200 dark:hover:bg-white/5">
            {td("subscription.confirm.back", "返回")}
          </button>
          <button type="button" onClick={pay} disabled={submitting} data-testid="subscription-pay" className="flex-1 rounded-xl bg-gray-950 py-2.5 text-sm font-semibold text-white hover:bg-gray-800 disabled:opacity-60 dark:bg-white dark:text-gray-950">
            {submitting ? td("subscription.confirm.redirecting", "正在跳转到支付页面…") : td("subscription.confirm.pay", "确认并支付")}
          </button>
        </div>
      </div>
    </div>
  );
}
