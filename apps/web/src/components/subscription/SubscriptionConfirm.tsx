"use client";

import { useState } from "react";
import { X } from "lucide-react";
import { api } from "@/lib/api";
import { useI18n } from "@/i18n/I18nProvider";
import {
  entitlementHasWatermark,
  formatPlanAmount,
  formatPlanTime,
  modelAccessText,
  termPrice,
  type PaymentConfig,
  type PlanOrder,
  type PlanTerm,
  type PurchasePreview,
  type SubscriptionPlan,
  type UpgradeQuote,
} from "./types";

export type ConfirmTarget =
  | { kind: "buy"; plan: SubscriptionPlan; term: PlanTerm }
  | { kind: "upgrade"; plan: SubscriptionPlan; quote: UpgradeQuote; currentName: string };

/**
 * Final confirmation before payment: what is bought, the amount, when it runs, how the
 * credits are granted, and that it neither renews automatically nor can be cancelled.
 * The payment order is only created after the user confirms here.
 */
export function SubscriptionConfirm({
  target,
  currency,
  preview,
  payment,
  onClose,
  onPaid,
}: {
  target: ConfirmTarget;
  currency: string;
  preview: PurchasePreview | null;
  payment: PaymentConfig | null;
  onClose: () => void;
  onPaid: (order: PlanOrder) => void;
}) {
  const { td, locale, formatNumber } = useI18n();
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState("");
  const time = (value: string) => formatPlanTime(value, locale);
  const money = (value: number) => formatPlanAmount(value, currency, locale);

  let title: string;
  let rows: Array<[string, string]>;
  const notes: string[] = [];
  const entitlementRows = (plan: SubscriptionPlan): Array<[string, string]> => {
    const ent = plan.entitlements;
    if (!ent) return [];
    return [
      [td("tier.compare.resolution", "最高分辨率"), ent.max_resolution || "—"],
      [
        td("tier.compare.watermark", "水印"),
        entitlementHasWatermark(ent) ? td("tier.plan.withWatermark", "作品含水印") : td("tier.plan.noWatermark", "无水印下载"),
      ],
      [
        td("tier.compare.commercial", "商用"),
        ent.commercial_use ? td("tier.badge.commercial", "可商用") : td("tier.badge.nonCommercial", "仅限个人非商业用途"),
      ],
      [td("tier.compare.concurrency", "同时任务"), String(ent.max_concurrent_jobs ?? "—")],
      [
        td("tier.compare.priority", "排队"),
        ent.queue_priority === "high"
          ? td("tier.plan.priorityHigh", "排队优先级：优先处理")
          : td("tier.plan.priorityNormal", "排队优先级：普通"),
      ],
      [
        td("tier.compare.models", "可用型号"),
        modelAccessText(ent.allowed_model_codes, {
          all: td("tier.plan.modelsAll", "全部型号可用"),
          limited: (list) => td("tier.plan.modelsLimited", "可用型号：{codes}", { codes: list }),
        }),
      ],
    ];
  };
  if (target.kind === "buy") {
    const price = termPrice(target.plan, target.term);
    if (price == null) return null;
    const start = preview?.starts_at || new Date().toISOString();
    const end = preview ? (target.term === "year" ? preview.year_ends_at : preview.month_ends_at) : "";
    title = td("subscription.confirm.title", "确认购买");
    rows = [
      [td("subscription.confirm.plan", "套餐"), target.plan.name],
      [
        td("subscription.confirm.term", "购买时长"),
        target.term === "year" ? td("subscription.confirm.termYear", "年付（12 个月）") : td("subscription.confirm.termMonth", "月付（1 个月）"),
      ],
      [td("subscription.confirm.amount", "金额"), money(price)],
      [
        td("subscription.confirm.period", "生效时间"),
        end ? td("subscription.confirm.periodValue", "{start} 至 {end}", { start: time(start), end: time(end) }) : time(start),
      ],
      [td("subscription.confirm.credits", "每月算力"), td("subscription.monthlyCredits", "每月 {credits} 算力", { credits: formatNumber(target.plan.monthly_credits) })],
      [
        td("subscription.confirm.grant", "发放方式"),
        target.term === "year"
          ? td("subscription.confirm.grantYear", "第 1 个月付款后立即发放，之后每个月开始时自动发放")
          : td("subscription.confirm.grantMonth", "付款后立即发放"),
      ],
      ...entitlementRows(target.plan),
    ];
    notes.push(td("subscription.confirm.noAutoRenew", "不会自动续费，到期后需要再次购买；到期前 3 天会发送站内提醒。"));
    notes.push(td("subscription.confirm.creditsNote", "套餐算力当月有效，不结转到下个月，并且优先于其他算力使用。"));
  } else {
    const quote = target.quote;
    title = td("subscription.confirm.upgradeTitle", "确认升级");
    rows = [
      [td("subscription.confirm.currentPlan", "当前套餐"), target.currentName],
      [td("subscription.confirm.upgradeTo", "升级到"), target.plan.name],
      [td("subscription.confirm.amount", "金额"), money(quote.amount)],
      [
        td("subscription.confirm.upgradeCredits", "立即补发"),
        td("subscription.confirm.upgradeCreditsValue", "{credits} 算力，有效期至 {date}", { credits: formatNumber(quote.credits_now), date: time(quote.window_end) }),
      ],
    ];
    if (quote.remaining_months > 1) {
      rows.push([
        td("subscription.confirm.upgradeRemaining", "之后的月份"),
        td("subscription.confirm.upgradeRemainingValue", "之后 {months} 个月每月 {credits} 算力", {
          months: quote.remaining_months - 1,
          credits: formatNumber(quote.monthly_credits),
        }),
      ]);
    }
    rows.push(...entitlementRows(target.plan));
    notes.push(td("subscription.confirm.upgradeNote", "升级立即生效：按剩余月数补差价，当月补发两档的算力差额；已排队的其他购买不受影响。"));
  }
  notes.push(td("subscription.confirm.noRefund", "付款后立即生效，不支持取消或退款。"));
  if (payment?.payment_mock_mode) notes.push(td("subscription.mockNotice", "当前为开发环境的模拟支付，确认后立即生效，不会真实扣款。"));

  const pay = async () => {
    setSubmitting(true);
    setError("");
    try {
      const channel = payment?.payment_provider || "mock";
      const order =
        target.kind === "buy"
          ? await api<PlanOrder>("/api/subscriptions/orders", { method: "POST", body: JSON.stringify({ plan_code: target.plan.code, term: target.term, channel }) })
          : await api<PlanOrder>("/api/subscriptions/upgrade-orders", { method: "POST", body: JSON.stringify({ plan_code: target.plan.code, channel }) });
      if (order.status === "pending" && order.checkout_url) {
        window.location.assign(order.checkout_url);
        return;
      }
      onPaid(order);
    } catch (err) {
      setError(err instanceof Error ? err.message : td("subscription.actionFailed", "操作失败"));
      setSubmitting(false);
    }
  };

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
          <h3 id="subscription-confirm-title" className="text-lg font-semibold">{title}</h3>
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
          {notes.map((note) => (
            <li key={note}>{note}</li>
          ))}
        </ul>
        {error && <div className="mt-4 rounded-xl border border-red-100 bg-red-50 px-3 py-2 text-xs text-red-600">{error}</div>}
        <div className="mt-5 flex gap-2">
          <button type="button" onClick={onClose} disabled={submitting} className="flex-1 rounded-xl border border-gray-200 py-2.5 text-sm font-medium text-gray-700 hover:bg-gray-50 disabled:opacity-50 dark:border-white/10 dark:text-gray-200 dark:hover:bg-white/5">
            {td("subscription.confirm.back", "返回")}
          </button>
          <button type="button" onClick={pay} disabled={submitting} data-testid="subscription-pay" className="flex-1 rounded-xl bg-gray-950 py-2.5 text-sm font-semibold text-white hover:bg-gray-800 disabled:opacity-60 dark:bg-white dark:text-gray-950">
            {submitting ? td("subscription.confirm.processing", "正在处理…") : td("subscription.confirm.pay", "确认并支付")}
          </button>
        </div>
      </div>
    </div>
  );
}
