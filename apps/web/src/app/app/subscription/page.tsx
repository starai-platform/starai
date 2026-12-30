"use client";

import { useCallback, useEffect, useState, type ReactNode } from "react";
import Link from "next/link";
import { api } from "@/lib/api";
import { useI18n } from "@/i18n/I18nProvider";
import {
  entitlementHasWatermark,
  formatPlanAmount,
  formatPlanTime,
  modelAccessText,
  type MyEntitlementsResponse,
  type MyPlanResponse,
  type PlanGrant,
  type PlanTerm,
} from "@/components/subscription/types";

const STATUS_STYLE: Record<string, string> = {
  active: "bg-green-50 text-green-600 dark:bg-green-500/10 dark:text-green-300",
  queued: "bg-blue-50 text-blue-600 dark:bg-blue-500/10 dark:text-blue-300",
  ended: "bg-gray-100 text-gray-500 dark:bg-white/10 dark:text-gray-400",
};

export default function MyPlanPage() {
  const { td, locale, formatNumber } = useI18n();
  const [data, setData] = useState<MyPlanResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [processing, setProcessing] = useState(false);
  const [paid, setPaid] = useState(false);
  const [error, setError] = useState("");
  const [entitlements, setEntitlements] = useState<MyEntitlementsResponse | null>(null);

  const load = useCallback(async () => {
    try {
      setData(await api<MyPlanResponse>("/api/subscriptions/me"));
      setError("");
    } catch (err) {
      setError(err instanceof Error ? err.message : td("subscription.actionFailed", "操作失败"));
    } finally {
      setLoading(false);
    }
  }, [td]);

  useEffect(() => {
    // Returning from the payment page: wait until the order is confirmed.
    const orderNo = new URLSearchParams(window.location.search).get("order_no");
    let timer: ReturnType<typeof setTimeout> | undefined;
    let attempts = 0;
    const poll = async () => {
      attempts += 1;
      try {
        const order = await api<{ status: string }>(`/api/payment/orders/${encodeURIComponent(orderNo || "")}`);
        if (order.status === "paid") {
          setProcessing(false);
          setPaid(true);
          await load();
          return;
        }
      } catch {
        /* keep polling */
      }
      if (attempts < 20) timer = setTimeout(poll, 3000);
      else setProcessing(false);
    };
    void load();
    api<MyEntitlementsResponse>("/api/me/entitlements").then(setEntitlements).catch(() => setEntitlements(null));
    if (orderNo) {
      setProcessing(true);
      void poll();
    }
    return () => {
      if (timer) clearTimeout(timer);
    };
  }, [load]);

  const time = (value: string) => formatPlanTime(value, locale);
  const termLabel = (value: PlanTerm) => (value === "year" ? td("subscription.term.year", "年付") : td("subscription.term.month", "月付"));
  const statusLabel = (status: string) =>
    status === "queued" ? td("subscription.status.queued", "排队中") : status === "ended" ? td("subscription.status.ended", "已结束") : td("subscription.status.active", "生效中");
  const grantLabel = (g: PlanGrant) =>
    g.kind === "upgrade" ? td("subscription.grant.upgrade", "升级补发") : td("subscription.grant.month", "第 {month}/{months} 个月", { month: g.month_index, months: g.months });

  const current = data?.current || null;
  const hasPlan = !!current || (data?.queued.length || 0) > 0;
  const canUpgrade = (data?.upgrades || []).some((q) => q.available);

  return (
    <div className="page-container page-padding max-w-4xl flex-1 overflow-y-auto py-6 sm:py-8">
      <div className="mb-6">
        <h1 className="text-2xl font-bold text-gray-950 dark:text-gray-100">{td("subscription.me.title", "我的套餐")}</h1>
      </div>

      {processing && (
        <div className="mb-4 rounded-xl border border-blue-100 bg-blue-50 px-4 py-3 text-sm text-blue-700" data-testid="plan-processing">
          {td("subscription.me.processing", "正在确认付款，完成后会自动刷新")}
        </div>
      )}
      {paid && (
        <div className="mb-4 rounded-xl border border-emerald-100 bg-emerald-50 px-4 py-3 text-sm text-emerald-700" data-testid="plan-paid">
          {td("subscription.me.paid", "付款成功，套餐已生效")}
        </div>
      )}
      {error && <div className="mb-4 rounded-xl border border-red-100 bg-red-50 px-4 py-3 text-sm text-red-600">{error}</div>}

      {entitlements && (
        <div className="mb-6 rounded-2xl border border-gray-100 bg-white p-5 shadow-sm dark:border-white/10 dark:bg-gray-900" data-testid="tier-current">
          <div className="text-lg font-semibold text-gray-950 dark:text-gray-100">
            {td("tier.current", "当前档位：{name}", {
              name: entitlements.tier_code === "free"
                ? td("tier.name.free", "免费")
                : entitlements.tier_code === "recharge"
                  ? td("tier.name.recharge", "充值用户")
                  : entitlements.plan_name || entitlements.tier_code,
            })}
          </div>
          <ul className="mt-3 space-y-1.5 text-sm text-gray-600 dark:text-gray-300">
            <li>{td("tier.plan.maxResolution", "最高分辨率：{resolution}", { resolution: entitlements.entitlements.max_resolution })}</li>
            <li>
              {entitlementHasWatermark(entitlements.entitlements)
                ? td("tier.plan.withWatermark", "作品含水印")
                : td("tier.plan.noWatermark", "无水印下载")}
            </li>
            <li>{entitlements.entitlements.commercial_use ? td("tier.badge.commercial", "可商用") : td("tier.badge.nonCommercial", "仅限个人非商业用途")}</li>
            <li>{td("tier.usage", "进行中 {active}/{max}", { active: entitlements.usage.active_jobs, max: entitlements.usage.max_concurrent_jobs })}</li>
            <li>{entitlements.entitlements.queue_priority === "high" ? td("tier.plan.priorityHigh", "排队优先级：优先处理") : td("tier.plan.priorityNormal", "排队优先级：普通")}</li>
            <li>
              {modelAccessText(entitlements.entitlements.allowed_model_codes, {
                all: td("tier.plan.modelsAll", "全部型号可用"),
                limited: (list) => td("tier.plan.modelsLimited", "可用型号：{codes}", { codes: list }),
              })}
            </li>
          </ul>
        </div>
      )}

      {loading ? null : !hasPlan ? (
        <div className="mb-6 rounded-2xl border border-dashed border-gray-200 px-6 py-12 text-center dark:border-white/10">
          <div className="text-sm text-gray-500">{td("subscription.me.none", "你还没有生效中的套餐")}</div>
          <Link href="/app/plans" className="mt-4 inline-block rounded-xl bg-gray-950 px-5 py-2 text-sm font-semibold text-white dark:bg-white dark:text-gray-950">
            {td("subscription.me.browse", "去购买套餐")}
          </Link>
        </div>
      ) : (
        current && (
          <div className="mb-6 rounded-2xl border border-gray-100 bg-white p-5 shadow-sm dark:border-white/10 dark:bg-gray-900" data-testid="plan-summary">
            <div className="flex flex-wrap items-center gap-2">
              <div className="text-lg font-semibold text-gray-950 dark:text-gray-100">{current.plan.name}</div>
              <span className="rounded-full bg-gray-100 px-2 py-0.5 text-xs text-gray-500 dark:bg-white/10 dark:text-gray-300">{termLabel(current.purchase.term)}</span>
              <span className={`rounded-full px-2 py-0.5 text-xs ${STATUS_STYLE.active}`}>{statusLabel("active")}</span>
              {current.purchase.months > 1 && (
                <span className="text-xs text-gray-400">{td("subscription.me.monthOf", "第 {month}/{months} 个月", { month: current.month_index, months: current.purchase.months })}</span>
              )}
            </div>
            <dl className="mt-4 grid gap-3 text-sm sm:grid-cols-3">
              <div>
                <dt className="text-xs text-gray-400">{td("subscription.me.thisMonth", "本月算力")}</dt>
                <dd className="mt-1 font-semibold text-gray-900 dark:text-gray-100">{formatNumber(current.credits)}</dd>
                <dd className="text-xs text-gray-400">{td("subscription.me.validUntil", "有效期至 {date}", { date: time(current.window_end) })}</dd>
              </div>
              <div>
                <dt className="text-xs text-gray-400">{td("subscription.me.purchaseEnds", "本次购买到期")}</dt>
                <dd className="mt-1 font-medium text-gray-900 dark:text-gray-100">{time(current.purchase.ends_at)}</dd>
              </div>
              {data?.membership_ends_at && data.membership_ends_at !== current.purchase.ends_at && (
                <div>
                  <dt className="text-xs text-gray-400">{td("subscription.me.membershipEnds", "全部套餐到期")}</dt>
                  <dd className="mt-1 font-medium text-gray-900 dark:text-gray-100">{time(data.membership_ends_at)}</dd>
                </div>
              )}
            </dl>
            {canUpgrade && (
              <div className="mt-5 flex flex-wrap gap-2">
                <Link href="/app/plans" className="rounded-xl bg-gray-950 px-4 py-2 text-sm font-semibold text-white dark:bg-white dark:text-gray-950" data-testid="plan-upgrade">
                  {td("subscription.me.upgrade", "升级")}
                </Link>
              </div>
            )}
          </div>
        )
      )}

      {(data?.queued.length || 0) > 0 && (
        <Section title={td("subscription.me.queued", "排队中的购买")}>
          {data!.queued.map((p) => (
            <div key={p.public_id} className="px-5 py-3 text-sm text-gray-700 dark:text-gray-200">
              {td("subscription.me.queuedItem", "{date} 起：{plan}（{term}）", { date: time(p.starts_at), plan: p.plan_name, term: termLabel(p.term) })}
            </div>
          ))}
        </Section>
      )}

      {(data?.upcoming.length || 0) > 0 && (
        <Section title={td("subscription.me.upcoming", "后续发放计划")}>
          {data!.upcoming.map((g) => (
            <div key={g.id} className="flex items-center justify-between gap-3 px-5 py-3 text-sm">
              <div className="text-gray-700 dark:text-gray-200">
                {time(g.window_start)} · {g.plan_name} · {grantLabel(g)}
              </div>
              <div className="font-medium text-gray-500">+{formatNumber(g.credits)}</div>
            </div>
          ))}
        </Section>
      )}

      {(data?.grants.length || 0) > 0 && (
        <Section title={td("subscription.me.grants", "发放记录")}>
          {data!.grants.map((g) => (
            <div key={g.id} className="flex items-center justify-between gap-3 px-5 py-3 text-sm">
              <div className="min-w-0">
                <div className="font-medium text-gray-900 dark:text-gray-100">
                  {g.plan_name} · {grantLabel(g)}
                </div>
                <div className="mt-0.5 text-xs text-gray-400">{td("subscription.me.validUntil", "有效期至 {date}", { date: time(g.window_end) })}</div>
              </div>
              <div className="font-semibold text-primary">+{formatNumber(g.credits)}</div>
            </div>
          ))}
        </Section>
      )}

      {(data?.payments?.length || 0) > 0 && (
        <Section title={td("subscription.me.purchases", "购买记录")}>
          {/* One row per payment: an upgrade shows the price difference actually paid. */}
          {data!.payments.map((p) => (
            <div key={p.order_no} className="flex flex-wrap items-center justify-between gap-3 px-5 py-3 text-sm" data-testid="plan-payment">
              <div className="min-w-0">
                <div className="font-medium text-gray-900 dark:text-gray-100">
                  {p.order_type === "plan_upgrade" ? (
                    td("subscription.me.paymentUpgradeTo", "升级到 {plan}", { plan: p.plan_name })
                  ) : (
                    <>
                      {p.plan_name} · {termLabel(p.term)}
                    </>
                  )}
                </div>
                <div className="mt-0.5 text-xs text-gray-400">
                  {p.order_type === "plan_upgrade" ? td("subscription.me.paymentDifference", "补差价") : td("subscription.me.paymentPurchase", "购买")} · {time(p.paid_at)}
                </div>
              </div>
              <span className="text-gray-700 dark:text-gray-200">{formatPlanAmount(p.amount, p.currency, locale)}</span>
            </div>
          ))}
        </Section>
      )}

      <p className="mt-3 text-xs text-gray-400">{td("subscription.me.noAutoRenew", "套餐不会自动续费；到期前 3 天会发送站内提醒。套餐算力当月有效，不结转。")}</p>
    </div>
  );
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <div className="mb-6">
      <div className="mb-2 text-sm font-semibold text-gray-900 dark:text-gray-100">{title}</div>
      <div className="divide-y divide-gray-100 overflow-hidden rounded-2xl border border-gray-100 bg-white dark:divide-white/10 dark:border-white/10 dark:bg-gray-900">{children}</div>
    </div>
  );
}
