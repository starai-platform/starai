"use client";

import { useEffect, useMemo, useState } from "react";
import Link from "next/link";
import { api, hasUserSession } from "@/lib/api";
import { useI18n } from "@/i18n/I18nProvider";
import { SubscriptionConfirm } from "@/components/subscription/SubscriptionConfirm";
import {
  formatPlanAmount,
  planPrice,
  taxIncluded,
  type MySubscriptionResponse,
  type PlanCurrency,
  type PlanInterval,
  type SubscriptionPlan,
} from "@/components/subscription/types";

const CURRENCIES: PlanCurrency[] = ["JPY", "USD"];

export default function PlansPage() {
  const { td, locale, formatNumber } = useI18n();
  const [plans, setPlans] = useState<SubscriptionPlan[] | null>(null);
  const [me, setMe] = useState<MySubscriptionResponse | null>(null);
  const [billingInterval, setBillingInterval] = useState<PlanInterval>("month");
  const [currency, setCurrency] = useState<PlanCurrency>("JPY");
  const [selected, setSelected] = useState<SubscriptionPlan | null>(null);
  const [cancelled, setCancelled] = useState(false);

  useEffect(() => {
    setCancelled(new URLSearchParams(window.location.search).get("checkout") === "cancel");
    api<{ items: SubscriptionPlan[] }>("/api/subscription-plans")
      .then((r) => setPlans(r.items || []))
      .catch(() => setPlans([]));
    if (hasUserSession()) {
      api<MySubscriptionResponse>("/api/subscriptions/me")
        .then((r) => {
          setMe(r);
          if (r.locked_currency === "JPY" || r.locked_currency === "USD") setCurrency(r.locked_currency);
        })
        .catch(() => setMe(null));
    }
  }, []);

  const locked = me?.locked_currency || "";
  const intervals = useMemo(() => Array.from(new Set((plans || []).map((p) => p.interval))), [plans]);
  const visible = useMemo(
    () => (plans || []).filter((p) => p.interval === billingInterval && planPrice(p, currency)).sort((a, b) => a.tier_rank - b.tier_rank || a.sort_order - b.sort_order),
    [plans, billingInterval, currency]
  );

  const subscribe = (plan: SubscriptionPlan) => {
    if (!hasUserSession()) {
      window.location.assign("/?login=1");
      return;
    }
    setSelected(plan);
  };

  return (
    <div className="page-container page-padding max-w-5xl flex-1 overflow-y-auto py-6 sm:py-8">
      <div className="mb-6">
        <h1 className="text-2xl font-bold text-gray-950 dark:text-gray-100">{td("subscription.plans.title", "订阅套餐")}</h1>
        <p className="mt-2 max-w-2xl text-sm leading-relaxed text-gray-500 dark:text-gray-400">
          {td("subscription.plans.desc", "订阅后每月自动发放算力，当月有效、不结转；订阅算力会优先使用。")}
        </p>
      </div>

      {cancelled && (
        <div className="mb-4 rounded-xl border border-amber-100 bg-amber-50 px-4 py-3 text-sm text-amber-700">
          {td("subscription.checkoutCancelled", "已取消支付，未产生扣款")}
        </div>
      )}

      <div className="mb-5 flex flex-wrap items-center gap-3">
        <div className="flex rounded-full bg-gray-100 p-1 dark:bg-white/10">
          {(intervals.length ? intervals : (["month", "year"] as PlanInterval[])).map((value) => (
            <button
              key={value}
              type="button"
              onClick={() => setBillingInterval(value)}
              className={`rounded-full px-4 py-1.5 text-xs font-medium transition ${billingInterval === value ? "bg-white text-gray-950 shadow-sm dark:bg-gray-900 dark:text-gray-100" : "text-gray-500 dark:text-gray-400"}`}
            >
              {value === "year" ? td("subscription.interval.year", "年付") : td("subscription.interval.month", "月付")}
            </button>
          ))}
        </div>
        <div className="flex rounded-full bg-gray-100 p-1 dark:bg-white/10">
          {CURRENCIES.map((value) => (
            <button
              key={value}
              type="button"
              disabled={!!locked && locked !== value}
              onClick={() => setCurrency(value)}
              className={`rounded-full px-4 py-1.5 text-xs font-medium transition disabled:cursor-not-allowed disabled:opacity-40 ${currency === value ? "bg-white text-gray-950 shadow-sm dark:bg-gray-900 dark:text-gray-100" : "text-gray-500 dark:text-gray-400"}`}
            >
              {value}
            </button>
          ))}
        </div>
        {locked && (
          <span className="text-xs text-gray-400" data-testid="currency-locked">
            {td("subscription.currencyLocked", "你的账户已使用 {currency} 付款，只能选择 {currency}", { currency: locked })}
          </span>
        )}
      </div>

      {plans !== null && visible.length === 0 ? (
        <div className="rounded-2xl border border-dashed border-gray-200 px-6 py-12 text-center text-sm text-gray-400 dark:border-white/10">
          {td("subscription.empty", "暂无可订阅的套餐")}
        </div>
      ) : (
        <div className="grid gap-4 md:grid-cols-3">
          {visible.map((plan) => {
            const price = planPrice(plan, currency)!;
            const isCurrent = me?.subscription?.plan.code === plan.code && me.has_open_subscription;
            return (
              <div key={plan.code} data-testid="plan-card" className={`flex flex-col rounded-2xl border bg-white p-5 shadow-sm dark:bg-gray-900 ${isCurrent ? "border-gray-900 dark:border-white" : "border-gray-100 dark:border-white/10"}`}>
                <div className="text-sm font-semibold text-gray-900 dark:text-gray-100">{plan.name}</div>
                {plan.description && <p className="mt-1 text-xs leading-relaxed text-gray-500 dark:text-gray-400">{plan.description}</p>}
                <div className="mt-4 flex items-baseline gap-1">
                  <span className="text-3xl font-bold text-gray-950 dark:text-gray-100">{formatPlanAmount(price.unit_amount, currency, locale)}</span>
                  <span className="text-sm text-gray-500">{plan.interval === "year" ? td("subscription.perYear", "/年") : td("subscription.perMonth", "/月")}</span>
                </div>
                <div className="mt-1 text-[11px] text-gray-400">{taxIncluded(price) ? td("subscription.taxIncluded", "含税") : td("subscription.taxExcluded", "不含税")}</div>
                <div className="mt-4 rounded-xl bg-gray-50 px-3 py-2 text-sm font-medium text-gray-800 dark:bg-white/5 dark:text-gray-200">
                  {td("subscription.monthlyCredits", "每月 {credits} 算力", { credits: formatNumber(plan.monthly_credits) })}
                  {plan.interval === "year" && <div className="mt-0.5 text-[11px] font-normal text-gray-500">{td("subscription.yearlyNote", "年付按月发放，共 12 次")}</div>}
                </div>
                <div className="mt-5 flex-1" />
                {me?.has_open_subscription ? (
                  <Link href="/app/subscription" className="block rounded-xl border border-gray-200 py-2.5 text-center text-sm font-medium text-gray-700 hover:bg-gray-50 dark:border-white/10 dark:text-gray-200 dark:hover:bg-white/5">
                    {isCurrent ? td("subscription.me.current", "当前套餐") : td("subscription.manage", "管理我的订阅")}
                  </Link>
                ) : (
                  <button type="button" onClick={() => subscribe(plan)} data-testid="plan-subscribe" className="rounded-xl bg-gray-950 py-2.5 text-sm font-semibold text-white hover:bg-gray-800 dark:bg-white dark:text-gray-950">
                    {td("subscription.subscribe", "订阅")}
                  </button>
                )}
              </div>
            );
          })}
        </div>
      )}

      {selected && <SubscriptionConfirm plan={selected} currency={currency} onClose={() => setSelected(null)} />}
    </div>
  );
}
