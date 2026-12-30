"use client";

import { useCallback, useEffect, useMemo, useState } from "react";
import Link from "next/link";
import { api, hasUserSession } from "@/lib/api";
import { useI18n } from "@/i18n/I18nProvider";
import { SubscriptionConfirm, type ConfirmTarget } from "@/components/subscription/SubscriptionConfirm";
import {
  entitlementHasWatermark,
  formatPlanAmount,
  formatPlanTime,
  modelAccessText,
  termPrice,
  type MyPlanResponse,
  type PaymentConfig,
  type PlanOrder,
  type PlanTerm,
  type SubscriptionPlan,
  type TierEntitlements,
} from "@/components/subscription/types";

type DefaultTiers = {
  free: TierEntitlements;
  recharge: TierEntitlements;
};

const FALLBACK_DEFAULT_TIERS: DefaultTiers = {
  free: {
    max_resolution: "720p",
    watermark_required: true,
    commercial_use: false,
    max_concurrent_jobs: 1,
    queue_priority: "normal",
    allowed_model_codes: [],
  },
  recharge: {
    max_resolution: "720p",
    watermark_required: false,
    commercial_use: true,
    max_concurrent_jobs: 1,
    queue_priority: "normal",
    allowed_model_codes: [],
  },
};

export default function PlansPage() {
  const { td, locale, formatNumber } = useI18n();
  const [plans, setPlans] = useState<SubscriptionPlan[] | null>(null);
  const [currency, setCurrency] = useState("");
  const [defaultTiers, setDefaultTiers] = useState<DefaultTiers>(FALLBACK_DEFAULT_TIERS);
  const [me, setMe] = useState<MyPlanResponse | null>(null);
  const [payment, setPayment] = useState<PaymentConfig | null>(null);
  const [term, setTerm] = useState<PlanTerm>("month");
  const [target, setTarget] = useState<ConfirmTarget | null>(null);
  const [notice, setNotice] = useState("");
  const [cancelled, setCancelled] = useState(false);

  const loadMe = useCallback(async () => {
    if (!hasUserSession()) return null;
    try {
      const next = await api<MyPlanResponse>("/api/subscriptions/me");
      setMe(next);
      return next;
    } catch {
      setMe(null);
      return null;
    }
  }, []);

  useEffect(() => {
    setCancelled(new URLSearchParams(window.location.search).has("canceled"));
    api<{ items: SubscriptionPlan[]; currency: string; default_tiers?: DefaultTiers }>("/api/subscription-plans")
      .then((r) => {
        setPlans(r.items || []);
        setCurrency(r.currency || "");
        if (r.default_tiers?.free && r.default_tiers?.recharge) {
          setDefaultTiers(r.default_tiers);
        }
      })
      .catch(() => setPlans([]));
    api<PaymentConfig>("/api/payment/config")
      .then(setPayment)
      .catch(() => setPayment(null));
    // With a plan, open the tab of its term: upgrades are priced for it.
    void loadMe().then((next) => {
      if (next?.current) setTerm(next.current.purchase.term);
    });
  }, [loadMe]);

  const current = me?.current || null;
  // A user whose plan has not ended can only upgrade it; buying again opens once it ends.
  const locked = !!me?.membership_ends_at;
  const quotes = useMemo(() => new Map((me?.upgrades || []).map((q) => [q.plan_code, q])), [me]);
  const visible = useMemo(
    () => (plans || []).filter((p) => termPrice(p, term) != null).sort((a, b) => a.tier_rank - b.tier_rank || a.sort_order - b.sort_order),
    [plans, term]
  );
  const shownCurrency = currency || me?.currency || "USD";
  const money = (value: number) => formatPlanAmount(value, shownCurrency, locale);
  const payable = payment?.payment_enabled === true;
  const termLabel = (value: PlanTerm) => (value === "year" ? td("subscription.term.year", "年付") : td("subscription.term.month", "月付"));

  const open = (next: ConfirmTarget) => {
    if (!hasUserSession()) {
      window.location.assign("/?login=1");
      return;
    }
    setNotice("");
    setTarget(next);
  };

  const onPaid = async (order: PlanOrder) => {
    setTarget(null);
    setNotice(order.order_type === "plan_upgrade" ? td("subscription.upgraded", "升级成功，算力已补发") : td("subscription.purchased", "购买成功，套餐已生效"));
    await loadMe();
  };

  return (
    <div className="page-container page-padding max-w-5xl flex-1 overflow-y-auto py-6 sm:py-8">
      <div className="mb-6">
        <h1 className="text-2xl font-bold text-gray-950 dark:text-gray-100">{td("subscription.plans.title", "包月套餐")}</h1>
        <p className="mt-2 max-w-2xl text-sm leading-relaxed text-gray-500 dark:text-gray-400">
          {td("subscription.plans.desc", "按月或按年购买，算力每月发放、当月有效，并且优先使用。不会自动续费，到期后可以再次购买。")}
        </p>
      </div>

      {cancelled && (
        <div className="mb-4 rounded-xl border border-amber-100 bg-amber-50 px-4 py-3 text-sm text-amber-700">{td("subscription.checkoutCancelled", "已取消支付，未产生扣款")}</div>
      )}
      {notice && (
        <div className="mb-4 rounded-xl border border-emerald-100 bg-emerald-50 px-4 py-3 text-sm text-emerald-700" data-testid="plan-notice">
          {notice}
        </div>
      )}
      {payment && !payable && (
        <div className="mb-4 rounded-xl border border-gray-200 bg-gray-50 px-4 py-3 text-sm text-gray-600 dark:border-white/10 dark:bg-white/5 dark:text-gray-300">
          {td("subscription.paymentUnavailable", "在线支付暂未开启，暂时无法购买")}
        </div>
      )}
      {current && (
        <div className="mb-5 flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-gray-100 bg-white px-5 py-4 text-sm shadow-sm dark:border-white/10 dark:bg-gray-900" data-testid="plan-current">
          <div className="space-y-1">
            <div className="text-gray-700 dark:text-gray-200">
              {td("subscription.currentSummary", "当前套餐：{plan}（{term}），本月算力有效期至 {date}", {
                plan: current.plan.name,
                term: termLabel(current.purchase.term),
                date: formatPlanTime(current.window_end, locale),
              })}
            </div>
            <div className="text-xs text-gray-500 dark:text-gray-400" data-testid="plan-locked-note">
              {td("subscription.activeOnlyUpgrade", "套餐生效期间只能升级到更高档位，{date} 到期后可以重新选择套餐。", {
                date: formatPlanTime(me?.membership_ends_at || current.purchase.ends_at, locale),
              })}
            </div>
          </div>
          <Link href="/app/subscription" className="text-sm font-medium text-gray-900 underline-offset-4 hover:underline dark:text-gray-100">
            {td("subscription.viewMine", "查看我的套餐")}
          </Link>
        </div>
      )}

      {plans !== null && (
        <div className="mb-5 overflow-x-auto rounded-2xl border border-gray-100 bg-white dark:border-white/10 dark:bg-gray-900" data-testid="plan-compare">
          <table className="min-w-full text-left text-xs text-gray-600 dark:text-gray-300">
            <thead className="text-gray-900 dark:text-gray-100">
              <tr>
                <th className="px-4 py-3 font-medium">{td("tier.compare.item", "权益")}</th>
                <th className="px-4 py-3 font-medium">{td("tier.name.free", "免费")}</th>
                <th className="px-4 py-3 font-medium">{td("tier.name.recharge", "充值用户")}</th>
                {visible.map((plan) => (
                  <th key={plan.code} className="px-4 py-3 font-medium">{plan.name}</th>
                ))}
              </tr>
            </thead>
            <tbody>
              {[
                {
                  label: td("tier.compare.resolution", "最高分辨率"),
                  free: defaultTiers.free.max_resolution || "—",
                  recharge: defaultTiers.recharge.max_resolution || "—",
                  value: (plan: SubscriptionPlan) => plan.entitlements?.max_resolution || "—",
                },
                {
                  label: td("tier.compare.watermark", "水印"),
                  free: entitlementHasWatermark(defaultTiers.free)
                    ? td("tier.plan.withWatermark", "作品含水印")
                    : td("tier.plan.noWatermark", "无水印下载"),
                  recharge: entitlementHasWatermark(defaultTiers.recharge)
                    ? td("tier.plan.withWatermark", "作品含水印")
                    : td("tier.plan.noWatermark", "无水印下载"),
                  value: (plan: SubscriptionPlan) => (entitlementHasWatermark(plan.entitlements)
                    ? td("tier.plan.withWatermark", "作品含水印")
                    : td("tier.plan.noWatermark", "无水印下载")),
                },
                {
                  label: td("tier.compare.commercial", "商用"),
                  free: defaultTiers.free.commercial_use
                    ? td("tier.badge.commercial", "可商用")
                    : td("tier.badge.nonCommercial", "仅限个人非商业用途"),
                  recharge: defaultTiers.recharge.commercial_use
                    ? td("tier.badge.commercial", "可商用")
                    : td("tier.badge.nonCommercial", "仅限个人非商业用途"),
                  value: (plan: SubscriptionPlan) => (plan.entitlements?.commercial_use
                    ? td("tier.badge.commercial", "可商用")
                    : td("tier.badge.nonCommercial", "仅限个人非商业用途")),
                },
                {
                  label: td("tier.compare.concurrency", "同时任务"),
                  free: String(defaultTiers.free.max_concurrent_jobs ?? "—"),
                  recharge: String(defaultTiers.recharge.max_concurrent_jobs ?? "—"),
                  value: (plan: SubscriptionPlan) => String(plan.entitlements?.max_concurrent_jobs ?? "—"),
                },
                {
                  label: td("tier.compare.priority", "排队"),
                  free: defaultTiers.free.queue_priority === "high"
                    ? td("tier.plan.priorityHigh", "排队优先级：优先处理")
                    : td("tier.plan.priorityNormal", "排队优先级：普通"),
                  recharge: defaultTiers.recharge.queue_priority === "high"
                    ? td("tier.plan.priorityHigh", "排队优先级：优先处理")
                    : td("tier.plan.priorityNormal", "排队优先级：普通"),
                  value: (plan: SubscriptionPlan) => (plan.entitlements?.queue_priority === "high"
                    ? td("tier.plan.priorityHigh", "排队优先级：优先处理")
                    : td("tier.plan.priorityNormal", "排队优先级：普通")),
                },
                {
                  label: td("tier.compare.models", "可用型号"),
                  free: modelAccessText(defaultTiers.free.allowed_model_codes, {
                    all: td("tier.plan.modelsAll", "全部型号可用"),
                    limited: (list) => td("tier.plan.modelsLimited", "可用型号：{codes}", { codes: list }),
                  }),
                  recharge: modelAccessText(defaultTiers.recharge.allowed_model_codes, {
                    all: td("tier.plan.modelsAll", "全部型号可用"),
                    limited: (list) => td("tier.plan.modelsLimited", "可用型号：{codes}", { codes: list }),
                  }),
                  value: (plan: SubscriptionPlan) => modelAccessText(plan.entitlements?.allowed_model_codes, {
                    all: td("tier.plan.modelsAll", "全部型号可用"),
                    limited: (list) => td("tier.plan.modelsLimited", "可用型号：{codes}", { codes: list }),
                  }),
                },
              ].map((row) => (
                <tr key={row.label} className="border-t border-gray-100 dark:border-white/10">
                  <td className="px-4 py-2.5 font-medium text-gray-800 dark:text-gray-200">{row.label}</td>
                  <td className="px-4 py-2.5">{row.free}</td>
                  <td className="px-4 py-2.5">{row.recharge}</td>
                  {visible.map((plan) => (
                    <td key={plan.code} className="px-4 py-2.5">{row.value(plan)}</td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      <div className="mb-5 flex flex-wrap items-center gap-3">
        <div className="flex rounded-full bg-gray-100 p-1 dark:bg-white/10">
          {(["month", "year"] as PlanTerm[]).map((value) => (
            <button
              key={value}
              type="button"
              onClick={() => setTerm(value)}
              data-testid={`plan-term-${value}`}
              className={`rounded-full px-4 py-1.5 text-xs font-medium transition ${term === value ? "bg-white text-gray-950 shadow-sm dark:bg-gray-900 dark:text-gray-100" : "text-gray-500 dark:text-gray-400"}`}
            >
              {termLabel(value)}
            </button>
          ))}
        </div>
        {term === "year" && <span className="text-xs text-gray-400">{td("subscription.yearlyNote", "一次购买 12 个月，算力按月发放")}</span>}
      </div>

      {plans !== null && visible.length === 0 ? (
        <div className="rounded-2xl border border-dashed border-gray-200 px-6 py-12 text-center text-sm text-gray-400 dark:border-white/10">
          {term === "year" ? td("subscription.emptyYear", "暂无提供年付的套餐") : td("subscription.empty", "暂无可购买的套餐")}
        </div>
      ) : (
        <div className="grid gap-4 md:grid-cols-3">
          {visible.map((plan) => {
            const price = termPrice(plan, term) ?? 0;
            const isCurrent = current?.plan.code === plan.code;
            // Upgrades change the current purchase, so they are offered under its own term.
            const quote = current && term === current.purchase.term ? quotes.get(plan.code) : undefined;
            return (
              <div
                key={plan.code}
                data-testid="plan-card"
                className={`flex flex-col rounded-2xl border bg-white p-5 shadow-sm dark:bg-gray-900 ${isCurrent ? "border-gray-900 dark:border-white" : "border-gray-100 dark:border-white/10"}`}
              >
                <div className="flex items-center justify-between gap-2">
                  <div className="text-sm font-semibold text-gray-900 dark:text-gray-100">{plan.name}</div>
                  {isCurrent && (
                    <span className="rounded-full bg-gray-900 px-2 py-0.5 text-[10px] font-medium text-white dark:bg-white dark:text-gray-900">
                      {td("subscription.currentBadge", "当前套餐")}
                    </span>
                  )}
                </div>
                {plan.description && <p className="mt-1 text-xs leading-relaxed text-gray-500 dark:text-gray-400">{plan.description}</p>}
                <div className="mt-4 flex items-baseline gap-1">
                  <span className="text-3xl font-bold text-gray-950 dark:text-gray-100">{money(price)}</span>
                  <span className="text-sm text-gray-500">{term === "year" ? td("subscription.perYear", "/年") : td("subscription.perMonth", "/月")}</span>
                </div>
                {term === "year" && (
                  <div className="mt-1 flex flex-wrap gap-x-2 text-[11px] text-gray-400">
                    <span>{td("subscription.annualEquivalent", "相当于 {amount}/月", { amount: money(Math.round((price / 12) * 100) / 100) })}</span>
                    {plan.annual_saving_percent > 0 && (
                      <span className="font-medium text-emerald-600">{td("subscription.annualSaving", "比按月购买省 {percent}%", { percent: plan.annual_saving_percent })}</span>
                    )}
                  </div>
                )}
                <div className="mt-4 rounded-xl bg-gray-50 px-3 py-2 text-sm font-medium text-gray-800 dark:bg-white/5 dark:text-gray-200">
                  {td("subscription.monthlyCredits", "每月 {credits} 算力", { credits: formatNumber(plan.monthly_credits) })}
                </div>
                {plan.entitlements && (
                  <ul className="mt-3 space-y-1.5 text-xs text-gray-600 dark:text-gray-300" data-testid="plan-entitlements">
                    <li>{td("tier.plan.maxResolution", "最高分辨率：{resolution}", { resolution: plan.entitlements.max_resolution })}</li>
                    <li>
                      {entitlementHasWatermark(plan.entitlements)
                        ? td("tier.plan.withWatermark", "作品含水印")
                        : td("tier.plan.noWatermark", "无水印下载")}
                    </li>
                    <li>
                      {plan.entitlements.commercial_use
                        ? td("tier.badge.commercial", "可商用")
                        : td("tier.badge.nonCommercial", "仅限个人非商业用途")}
                    </li>
                    <li>{td("tier.plan.concurrency", "同时进行任务数：{count}", { count: plan.entitlements.max_concurrent_jobs })}</li>
                    <li>
                      {plan.entitlements.queue_priority === "high"
                        ? td("tier.plan.priorityHigh", "排队优先级：优先处理")
                        : td("tier.plan.priorityNormal", "排队优先级：普通")}
                    </li>
                    <li>
                      {modelAccessText(plan.entitlements.allowed_model_codes, {
                        all: td("tier.plan.modelsAll", "全部型号可用"),
                        limited: (list) => td("tier.plan.modelsLimited", "可用型号：{codes}", { codes: list }),
                      })}
                    </li>
                  </ul>
                )}
                <div className="mt-5 flex-1" />
                <div className="space-y-2">
                  {!locked && (
                    <button
                      type="button"
                      disabled={!!payment && !payable}
                      onClick={() => open({ kind: "buy", plan, term })}
                      data-testid="plan-buy"
                      className="w-full rounded-xl bg-gray-950 py-2.5 text-sm font-semibold text-white hover:bg-gray-800 disabled:cursor-not-allowed disabled:opacity-40 dark:bg-white dark:text-gray-950"
                    >
                      {td("subscription.buy", "购买")}
                    </button>
                  )}
                  {quote && quote.available && current && (
                    <button
                      type="button"
                      disabled={!!payment && !payable}
                      onClick={() => open({ kind: "upgrade", plan, quote, currentName: current.plan.name })}
                      data-testid="plan-upgrade"
                      className="w-full rounded-xl border border-gray-900 py-2.5 text-sm font-semibold text-gray-900 hover:bg-gray-50 disabled:cursor-not-allowed disabled:opacity-40 dark:border-white dark:text-gray-100 dark:hover:bg-white/5"
                    >
                      {td("subscription.upgradeNow", "立即升级 · 补 {amount}", { amount: money(quote.amount) })}
                    </button>
                  )}
                  {quote && !quote.available && (
                    <div className="text-[11px] leading-relaxed text-gray-400">
                      {quote.reason_code === "no_annual"
                        ? td("subscription.reason.noAnnual", "该套餐不提供年付，年付套餐不能升级到它")
                        : quote.reason_code === "no_gain"
                          ? td("subscription.reason.noGain", "该套餐的价格或算力不高于当前套餐，不能升级")
                          : td("subscription.reason.unavailable", "暂时不能升级到该套餐")}
                    </div>
                  )}
                  {locked && !isCurrent && !quote && (
                    <div className="text-[11px] leading-relaxed text-gray-400">{td("subscription.buyAfterEnd", "当前套餐到期后可以购买")}</div>
                  )}
                </div>
              </div>
            );
          })}
        </div>
      )}

      {target && (
        <SubscriptionConfirm
          target={target}
          currency={shownCurrency}
          preview={me?.preview || null}
          payment={payment}
          onClose={() => setTarget(null)}
          onPaid={(order) => void onPaid(order)}
        />
      )}
    </div>
  );
}
