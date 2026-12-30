"use client";

import { useCallback, useEffect, useState } from "react";
import { api } from "@/lib/api";
import { useI18n } from "@/i18n/I18nProvider";
import { Overview } from "@/components/partner/Overview";
import { Codes } from "@/components/partner/Codes";
import { Subs } from "@/components/partner/Subs";
import { Balance, Commissions, Statements, Users } from "@/components/partner/Records";
import { Badge, inputCls } from "@/components/partner/ui";
import type { PartnerDTO, PartnerView } from "@/components/partner/types";

type Tab = "overview" | "codes" | "subs" | "users" | "commissions" | "statements" | "balance";

export default function PartnerCenterPage() {
  const { td } = useI18n();
  const [view, setView] = useState<PartnerView | null>(null);
  const [error, setError] = useState("");
  const [tab, setTab] = useState<Tab>("overview");
  const [subs, setSubs] = useState<PartnerDTO[]>([]);
  // Partner whose records are shown; "" is the signed-in partner, "all" (statements) adds its level-2 partners.
  const [target, setTarget] = useState("");

  const loadSubs = useCallback(() => {
    api<{ items: PartnerDTO[] }>("/api/partner/subs")
      .then((r) => setSubs(r.items || []))
      .catch(() => setSubs([]));
  }, []);

  useEffect(() => {
    api<PartnerView>("/api/partner/me")
      .then((v) => {
        setView(v);
        if (v.partner?.level === 1) loadSubs();
      })
      .catch((err) => setError(err instanceof Error ? err.message : td("partner.loadFailed", "加载失败")));
  }, [loadSubs, td]);

  if (error) return <div className="p-6 text-sm text-red-500">{error}</div>;
  if (!view) return <div className="p-6 text-sm text-gray-400">{td("partner.loading", "加载中…")}</div>;
  if (!view.is_partner || !view.partner) {
    return <div className="p-6 text-sm text-gray-500">{td("partner.notPartner", "当前账号没有代理身份。")}</div>;
  }
  const p = view.partner;
  const isTop = p.level === 1;
  const tabs: [Tab, string][] = [
    ["overview", td("partner.tab.overview", "概览")],
    ["codes", td("partner.tab.codes", "推广码")],
    ...(isTop ? ([["subs", td("partner.tab.subs", "二级代理")]] as [Tab, string][]) : []),
    ["users", td("partner.tab.users", "用户")],
    ["commissions", td("partner.tab.commissions", "分成明细")],
    ["statements", td("partner.tab.statements", "对账单")],
    ["balance", td("partner.tab.balance", "佣金余额")],
  ];
  const showTarget = isTop && subs.length > 0 && (tab === "users" || tab === "commissions" || tab === "statements" || tab === "balance");
  const effectiveTarget = (tab === "users" || tab === "commissions" || tab === "balance") && target === "all" ? "" : target;

  return (
    <div className="mx-auto max-w-6xl space-y-5 p-4 sm:p-6">
      <header className="flex flex-wrap items-center gap-3">
        <h1 className="text-xl font-semibold text-gray-900 dark:text-gray-100">{td("nav.partner", "推广中心")}</h1>
        <Badge tone="blue">{isTop ? td("partner.level1", "一级代理") : td("partner.level2", "二级代理")}</Badge>
        <span className="text-sm text-gray-500">
          {p.name} · {td("partner.rate", "分成比例")} {p.rate_percent}%
          {!isTop && p.parent_name ? ` · ${td("partner.parent", "所属一级代理")} ${p.parent_name}` : ""}
        </span>
      </header>
      {p.status !== "active" && (
        <p className="rounded-xl bg-gray-100 px-4 py-2 text-sm text-gray-600 dark:bg-white/10 dark:text-gray-300">{td("partner.stoppedNotice", "代理身份已停用，只能查看历史数据。")}</p>
      )}
      <nav className="flex flex-wrap gap-2 border-b border-gray-100 pb-2 dark:border-white/10">
        {tabs.map(([key, label]) => (
          <button
            key={key}
            type="button"
            onClick={() => setTab(key)}
            className={`rounded-full px-4 py-1.5 text-sm ${tab === key ? "bg-primary text-white" : "text-gray-600 hover:bg-gray-100 dark:text-gray-300 dark:hover:bg-white/10"}`}
          >
            {label}
          </button>
        ))}
      </nav>
      {showTarget && (
        <label className="flex items-center gap-2 text-sm text-gray-500">
          {td("partner.viewing", "查看")}
          <select className={inputCls} value={target} onChange={(e) => setTarget(e.target.value)}>
            <option value="">{td("partner.self", "我自己")}</option>
            {tab === "statements" && <option value="all">{td("partner.allPartners", "我和全部二级代理")}</option>}
            {subs.map((s) => (
              <option key={s.public_id} value={s.public_id}>
                {s.name}
              </option>
            ))}
          </select>
        </label>
      )}
      {tab === "overview" && <Overview view={view} />}
      {tab === "codes" && <Codes target="" canEdit={view.can_edit} />}
      {tab === "subs" && isTop && <Subs myRate={p.rate_percent} canEdit={view.can_manage} onChanged={loadSubs} />}
      {tab === "users" && <Users target={effectiveTarget} />}
      {tab === "commissions" && <Commissions target={effectiveTarget} />}
      {tab === "statements" && <Statements target={effectiveTarget} />}
      {tab === "balance" && <Balance target={effectiveTarget} />}
    </div>
  );
}
