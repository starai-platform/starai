"use client";

import { useEffect, useState } from "react";
import { api } from "@/lib/api";
import { useI18n } from "@/i18n/I18nProvider";
import { Card, Table, inputCls } from "./ui";
import { lastDays, usd, type PartnerBalance, type PartnerStats, type PartnerView, type StatsRow } from "./types";

const RANGES = [7, 30, 90, 365];

export function Overview({ view }: { view: PartnerView }) {
  const { td, formatNumber } = useI18n();
  const [days, setDays] = useState(30);
  const [granularity, setGranularity] = useState<"day" | "month">("day");
  const [stats, setStats] = useState<PartnerStats | null>(null);
  const [balance, setBalance] = useState<PartnerBalance | null>(null);
  const [error, setError] = useState("");

  useEffect(() => {
    const { from, to } = lastDays(days);
    api<PartnerStats>(`/api/partner/stats?from=${from}&to=${to}&granularity=${granularity}`)
      .then((s) => {
        setStats(s);
        setError("");
      })
      .catch((err) => setError(err instanceof Error ? err.message : td("partner.loadFailed", "加载失败")));
  }, [days, granularity, td]);

  useEffect(() => {
    api<PartnerBalance>("/api/partner/balance?page_size=1").then(setBalance).catch(() => setBalance(null));
  }, []);

  const head = [
    td("partner.registrations", "注册数"),
    td("partner.payingUsers", "付费人数"),
    td("partner.paidAmount", "付费金额"),
    td("partner.commission", "分成"),
  ];
  const figures = (r: StatsRow) => [formatNumber(r.registrations), formatNumber(r.paying_users), usd(r.paid_amount), usd(r.commission)];
  const isTop = view.partner?.level === 1;
  const pending = "—";

  return (
    <div className="space-y-5">
      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        <Stat
          label={td("partner.balance", "佣金余额")}
          value={balance ? usd(balance.balance) : pending}
          hint={balance?.frozen ? td("partner.frozen", "余额已冻结") : undefined}
        />
        <Stat label={td("partner.unsettled", "未结算")} value={balance ? usd(balance.unsettled) : pending} />
        <Stat
          label={td("partner.registrations", "注册数")}
          value={stats ? formatNumber(stats.totals.registrations || 0) : pending}
        />
        <Stat label={td("partner.commission", "分成")} value={stats ? usd(stats.totals.commission) : pending} />
      </div>

      <div className="flex flex-wrap items-center gap-2">
        <select className={inputCls} value={days} onChange={(e) => setDays(Number(e.target.value))}>
          {RANGES.map((d) => (
            <option key={d} value={d}>
              {td("partner.lastDays", "近 {days} 天", { days: d })}
            </option>
          ))}
        </select>
        <select className={inputCls} value={granularity} onChange={(e) => setGranularity(e.target.value as "day" | "month")}>
          <option value="day">{td("partner.byDay", "按日")}</option>
          <option value="month">{td("partner.byMonth", "按月")}</option>
        </select>
        {error && <span className="text-sm text-red-500">{error}</span>}
      </div>

      {stats && (
        <>
          <Card title={td("partner.summary", "汇总")}>
            <Table head={head} rows={[figures(stats.totals)]} />
          </Card>
          {isTop && stats.partners && (
            <Card title={td("partner.byPartner", "按代理")}>
              <Table
                head={[td("partner.name", "名称"), ...head, td("partner.myCommission", "我的分成")]}
                rows={stats.partners.map((r) => [r.label, ...figures(r), r.my_commission === undefined ? "--" : usd(r.my_commission)])}
              />
            </Card>
          )}
          <Card title={td("partner.byCode", "按推广码")}>
            <Table head={[td("partner.code", "推广码"), td("partner.label", "渠道标签"), ...head]} rows={stats.codes.map((r) => [<span key="c" className="font-mono">{r.key}</span>, r.label || "--", ...figures(r)])} />
          </Card>
          <Card title={td("partner.trend", "趋势")}>
            <Table head={[td("partner.date", "日期"), ...head]} rows={[...stats.series].reverse().map((r) => [r.label, ...figures(r)])} />
          </Card>
        </>
      )}
    </div>
  );
}

function Stat({ label, value, hint }: { label: string; value: string; hint?: string }) {
  return (
    <div className="rounded-2xl border border-gray-200 bg-white p-4 dark:border-white/10 dark:bg-white/[0.03]">
      <div className="text-xs text-gray-500 dark:text-gray-400">{label}</div>
      <div className="mt-1 text-xl font-semibold tabular-nums text-gray-900 dark:text-gray-100">{value}</div>
      {hint && <div className="mt-1 text-xs text-red-500">{hint}</div>}
    </div>
  );
}
