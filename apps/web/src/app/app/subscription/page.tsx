"use client";

import { useCallback, useEffect, useState } from "react";
import Link from "next/link";
import { api } from "@/lib/api";
import { useI18n } from "@/i18n/I18nProvider";
import {
  formatPlanAmount,
  planPrice,
  type MySubscription,
  type MySubscriptionResponse,
  type SubscriptionPlan,
} from "@/components/subscription/types";

const STATUS_STYLE: Record<string, string> = {
  active: "bg-green-50 text-green-600 dark:bg-green-500/10 dark:text-green-300",
  suspended: "bg-red-50 text-red-600 dark:bg-red-500/10 dark:text-red-300",
  canceled: "bg-amber-50 text-amber-700 dark:bg-amber-500/10 dark:text-amber-300",
  expired: "bg-gray-100 text-gray-500 dark:bg-white/10 dark:text-gray-400",
  incomplete: "bg-gray-100 text-gray-500 dark:bg-white/10 dark:text-gray-400",
};

const STATUS_FALLBACK: Record<string, string> = {
  active: "生效中",
  suspended: "已停用",
  canceled: "已取消（到期结束）",
  expired: "已结束",
  incomplete: "待支付",
};

export default function SubscriptionPage() {
  const { td, formatDate, formatNumber } = useI18n();
  const [data, setData] = useState<MySubscriptionResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [processing, setProcessing] = useState(false);
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");

  const load = useCallback(async () => {
    try {
      const result = await api<MySubscriptionResponse>("/api/subscriptions/me");
      setData(result);
      return result;
    } catch (err) {
      setError(err instanceof Error ? err.message : td("subscription.actionFailed", "操作失败"));
      return null;
    } finally {
      setLoading(false);
    }
  }, [td]);

  useEffect(() => {
    const fromCheckout = new URLSearchParams(window.location.search).get("checkout") === "success";
    setProcessing(fromCheckout);
    let attempts = 0;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const poll = async () => {
      const result = await load();
      const active = result?.subscription && result.subscription.status !== "incomplete";
      attempts += 1;
      if (fromCheckout && !active && attempts < 10) {
        timer = setTimeout(poll, 3000);
      } else {
        setProcessing(false);
      }
    };
    poll();
    return () => {
      if (timer) clearTimeout(timer);
    };
  }, [load]);

  const run = async (key: string, path: string, confirmText?: string, body?: unknown) => {
    if (confirmText && !window.confirm(confirmText)) return;
    setBusy(key);
    setError("");
    try {
      await api(path, { method: "POST", body: body === undefined ? undefined : JSON.stringify(body) });
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : td("subscription.actionFailed", "操作失败"));
    } finally {
      setBusy("");
    }
  };

  const openPortal = async () => {
    setBusy("portal");
    setError("");
    try {
      const result = await api<{ url: string }>("/api/subscriptions/portal", { method: "POST" });
      window.location.assign(result.url);
    } catch (err) {
      setError(err instanceof Error ? err.message : td("subscription.actionFailed", "操作失败"));
      setBusy("");
    }
  };

  const sub = data?.subscription || null;
  const endDate = sub?.current_period_end ? formatDate(sub.current_period_end) : "-";

  return (
    <div className="page-container page-padding max-w-4xl flex-1 overflow-y-auto py-6 sm:py-8">
      <div className="mb-6 flex flex-wrap items-end justify-between gap-3">
        <h1 className="text-2xl font-bold text-gray-950 dark:text-gray-100">{td("subscription.me.title", "我的订阅")}</h1>
        <Link href="/app/plans" className="text-sm text-gray-500 hover:text-gray-900 dark:text-gray-400 dark:hover:text-gray-100">
          {td("subscription.me.browse", "查看订阅套餐")}
        </Link>
      </div>

      {processing && (
        <div className="mb-4 rounded-xl border border-blue-100 bg-blue-50 px-4 py-3 text-sm text-blue-700" data-testid="subscription-processing">
          {td("subscription.me.processing", "支付处理中，订阅生效后会自动刷新")}
        </div>
      )}
      {error && <div className="mb-4 rounded-xl border border-red-100 bg-red-50 px-4 py-3 text-sm text-red-600">{error}</div>}

      {loading ? null : !sub || sub.status === "incomplete" ? (
        <div className="rounded-2xl border border-dashed border-gray-200 px-6 py-12 text-center dark:border-white/10">
          <div className="text-sm text-gray-500">{td("subscription.me.none", "你还没有订阅")}</div>
          <Link href="/app/plans" className="mt-4 inline-block rounded-xl bg-gray-950 px-5 py-2 text-sm font-semibold text-white dark:bg-white dark:text-gray-950">
            {td("subscription.me.browse", "查看订阅套餐")}
          </Link>
        </div>
      ) : (
        <>
          <SubscriptionSummary sub={sub} endDate={endDate} />

          {sub.status !== "expired" && (
            <div className="mb-6 flex flex-wrap gap-2">
              <button type="button" onClick={openPortal} disabled={!!busy} className="rounded-xl border border-gray-200 bg-white px-4 py-2 text-sm font-medium text-gray-700 hover:bg-gray-50 disabled:opacity-50 dark:border-white/10 dark:bg-white/5 dark:text-gray-200">
                {td("subscription.me.portal", "管理支付方式")}
              </button>
              {(sub.status === "active" || sub.status === "suspended") && (
                <button
                  type="button"
                  disabled={!!busy}
                  data-testid="subscription-cancel"
                  onClick={() => run("cancel", "/api/subscriptions/cancel", td("subscription.me.confirmCancel", "取消后不再续费，当期权益和算力保留到 {date}。确定取消？", { date: endDate }))}
                  className="rounded-xl border border-red-100 bg-white px-4 py-2 text-sm font-medium text-red-600 hover:bg-red-50 disabled:opacity-50 dark:border-red-500/20 dark:bg-white/5"
                >
                  {td("subscription.me.cancel", "取消订阅")}
                </button>
              )}
              {sub.status === "canceled" && (
                <button type="button" disabled={!!busy} onClick={() => run("resume", "/api/subscriptions/resume")} className="rounded-xl bg-gray-950 px-4 py-2 text-sm font-semibold text-white disabled:opacity-50 dark:bg-white dark:text-gray-950">
                  {td("subscription.me.resume", "恢复自动续费")}
                </button>
              )}
              {sub.pending_plan && (
                <button type="button" disabled={!!busy} onClick={() => run("revert", "/api/subscriptions/revert-change")} className="rounded-xl border border-gray-200 bg-white px-4 py-2 text-sm font-medium text-gray-700 hover:bg-gray-50 disabled:opacity-50 dark:border-white/10 dark:bg-white/5 dark:text-gray-200">
                  {td("subscription.me.revert", "撤销变更")}
                </button>
              )}
            </div>
          )}

          {sub.status === "active" && (
            <PlanSwitcher
              sub={sub}
              plans={data?.plans || []}
              busy={!!busy}
              onChange={(plan, upgrade) =>
                run(
                  `change-${plan.code}`,
                  "/api/subscriptions/change",
                  upgrade
                    ? td("subscription.me.confirmUpgrade", "升级后立即生效，并按剩余天数补收差价，同时补发两档的算力差额。确定升级？")
                    : td("subscription.me.confirmSwitch", "将从下个计费周期开始变更为该套餐，本期不变。确定？"),
                  { plan_code: plan.code }
                )
              }
            />
          )}

          <div className="mb-2 text-sm font-semibold text-gray-900 dark:text-gray-100">{td("subscription.me.grants", "算力发放记录")}</div>
          <div className="overflow-hidden rounded-2xl border border-gray-100 bg-white dark:border-white/10 dark:bg-gray-900">
            {sub.grants.length === 0 ? (
              <div className="px-5 py-8 text-center text-sm text-gray-400">-</div>
            ) : (
              <div className="divide-y divide-gray-100 dark:divide-white/10">
                {sub.grants.map((g) => (
                  <div key={`${g.kind}-${g.window_start}-${g.created_at}`} className="flex items-center justify-between gap-3 px-5 py-3 text-sm">
                    <div className="min-w-0">
                      <div className="font-medium text-gray-900 dark:text-gray-100">
                        {g.kind === "upgrade" ? td("subscription.grant.upgrade", "升级补发") : td("subscription.grant.period", "每期发放")} · {g.plan_name}
                      </div>
                      <div className="mt-0.5 text-xs text-gray-400">
                        {td("subscription.me.window", "有效期")} {formatDate(g.window_start)} – {formatDate(g.window_end)}
                      </div>
                    </div>
                    <div className="font-semibold text-primary">+{formatNumber(g.credits)}</div>
                  </div>
                ))}
              </div>
            )}
          </div>
          <p className="mt-3 text-xs text-gray-400">{td("subscription.confirm.creditsNote", "订阅算力当月有效，不结转到下个月。")}</p>
        </>
      )}
    </div>
  );
}

function SubscriptionSummary({ sub, endDate }: { sub: MySubscription; endDate: string }) {
  const { td, locale, formatNumber } = useI18n();
  const nextAmount = sub.next_charge_amount != null ? formatPlanAmount(sub.next_charge_amount, sub.currency, locale) : "";
  return (
    <div className="mb-4 rounded-2xl border border-gray-100 bg-white p-5 shadow-sm dark:border-white/10 dark:bg-gray-900" data-testid="subscription-summary">
      <div className="flex flex-wrap items-center gap-2">
        <div className="text-lg font-semibold text-gray-950 dark:text-gray-100">{sub.plan.name}</div>
        <span className="rounded-full bg-gray-100 px-2 py-0.5 text-xs text-gray-500 dark:bg-white/10 dark:text-gray-300">
          {sub.plan.interval === "year" ? td("subscription.interval.year", "年付") : td("subscription.interval.month", "月付")}
        </span>
        <span className={`rounded-full px-2 py-0.5 text-xs ${STATUS_STYLE[sub.status] || STATUS_STYLE.expired}`} data-testid="subscription-status">
          {td(`subscription.status.${sub.status}`, STATUS_FALLBACK[sub.status] || sub.status)}
        </span>
      </div>
      <div className="mt-2 text-sm text-gray-500 dark:text-gray-400">
        {td("subscription.monthlyCredits", "每月 {credits} 算力", { credits: formatNumber(sub.plan.monthly_credits) })}
      </div>
      <div className="mt-3 space-y-1 text-sm">
        {sub.status === "canceled" && <div className="text-amber-700">{td("subscription.me.endsOn", "订阅将于 {date} 结束，不再续费", { date: endDate })}</div>}
        {sub.status === "active" && nextAmount && (
          <div className="text-gray-700 dark:text-gray-300">{td("subscription.me.nextCharge", "下次扣款：{date}，{amount}", { date: endDate, amount: nextAmount })}</div>
        )}
        {sub.status === "suspended" && <div className="text-red-600">{td("subscription.me.suspended", "续费扣款失败，订阅已停用。请在“管理支付方式”中更新付款信息，扣款成功后会自动恢复。")}</div>}
        {sub.pending_plan && (
          <div className="text-gray-700 dark:text-gray-300" data-testid="subscription-pending">
            {td("subscription.me.pending", "{date} 起变更为 {plan}", { date: endDate, plan: sub.pending_plan.name })}
          </div>
        )}
      </div>
    </div>
  );
}

function PlanSwitcher({ sub, plans, busy, onChange }: { sub: MySubscription; plans: SubscriptionPlan[]; busy: boolean; onChange: (plan: SubscriptionPlan, upgrade: boolean) => void }) {
  const { td, locale, formatNumber } = useI18n();
  const options = plans
    .filter((p) => p.code !== sub.plan.code && planPrice(p, sub.currency))
    .sort((a, b) => (a.interval === b.interval ? 0 : a.interval === "month" ? -1 : 1) || a.tier_rank - b.tier_rank);
  if (options.length === 0) return null;
  return (
    <div className="mb-6">
      <div className="mb-2 text-sm font-semibold text-gray-900 dark:text-gray-100">{td("subscription.me.changePlan", "变更套餐")}</div>
      <div className="grid gap-3 sm:grid-cols-2">
        {options.map((plan) => {
          const price = planPrice(plan, sub.currency)!;
          const upgrade = plan.interval === sub.plan.interval && plan.tier_rank > sub.plan.tier_rank;
          const pending = sub.pending_plan?.code === plan.code;
          return (
            <div key={plan.code} className="flex items-center justify-between gap-3 rounded-xl border border-gray-100 bg-white px-4 py-3 dark:border-white/10 dark:bg-gray-900">
              <div className="min-w-0 text-sm">
                <div className="font-medium text-gray-900 dark:text-gray-100">
                  {plan.name} · {plan.interval === "year" ? td("subscription.interval.year", "年付") : td("subscription.interval.month", "月付")}
                </div>
                <div className="mt-0.5 text-xs text-gray-500">
                  {formatPlanAmount(price.unit_amount, sub.currency, locale)} · {td("subscription.monthlyCredits", "每月 {credits} 算力", { credits: formatNumber(plan.monthly_credits) })}
                </div>
              </div>
              <button
                type="button"
                disabled={busy || pending}
                onClick={() => onChange(plan, upgrade)}
                className={`shrink-0 rounded-lg px-3 py-1.5 text-xs font-semibold disabled:opacity-50 ${upgrade ? "bg-gray-950 text-white dark:bg-white dark:text-gray-950" : "border border-gray-200 text-gray-700 dark:border-white/10 dark:text-gray-200"}`}
              >
                {upgrade ? td("subscription.me.upgrade", "升级（立即生效）") : td("subscription.me.switchNext", "下期变更为此套餐")}
              </button>
            </div>
          );
        })}
      </div>
    </div>
  );
}
