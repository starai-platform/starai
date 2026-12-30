"use client";

import { useEffect, useState } from "react";
import { api } from "@/lib/api";
import { useI18n } from "@/i18n/I18nProvider";
import { Badge, Card, Modal, Pager, Table, inputCls, linkBtnCls } from "./ui";
import { shortTime, usd, type Paged, type PartnerBalance, type PartnerCommission, type PartnerStatement, type PartnerUser, type StatementDetail } from "./types";

function useErrorText() {
  const { td } = useI18n();
  return (err: unknown) => (err instanceof Error ? err.message : td("partner.loadFailed", "加载失败"));
}

/** Users attributed to `target` (a level-1 partner also sees its level-2 partners' users). */
export function Users({ target }: { target: string }) {
  const { td, locale } = useI18n();
  const errorText = useErrorText();
  const [page, setPage] = useState(1);
  const [data, setData] = useState<Paged<PartnerUser> | null>(null);
  const [error, setError] = useState("");
  useEffect(() => setPage(1), [target]);
  useEffect(() => {
    api<Paged<PartnerUser>>(`/api/partner/users?page=${page}&page_size=20&partner=${encodeURIComponent(target)}`)
      .then((d) => {
        setData(d);
        setError("");
      })
      .catch((err) => setError(errorText(err)));
  }, [page, target]); // eslint-disable-line react-hooks/exhaustive-deps
  return (
    <Card title={td("partner.tab.users", "用户")}>
      {error && <p className="mb-3 text-sm text-red-500">{error}</p>}
      <Table
        head={[td("partner.user", "用户"), td("partner.registeredAt", "注册时间"), td("partner.code", "推广码"), td("partner.source", "所属代理"), td("partner.paidStatus", "付费"), td("partner.paidTotal", "累计付费")]}
        rows={(data?.items || []).map((u) => [
          u.user,
          shortTime(u.registered_at, locale),
          <span key="c" className="font-mono">{u.code}</span>,
          u.partner_name,
          u.paid ? <Badge key="p" tone="green">{td("partner.paid", "已付费")}</Badge> : <Badge key="p" tone="gray">{td("partner.unpaid", "未付费")}</Badge>,
          usd(u.paid_total),
        ])}
      />
      {data && <Pager page={page} pageSize={data.page_size} total={data.total} onPage={setPage} />}
    </Card>
  );
}

export function StatementStatus({ status }: { status: string }) {
  const { td } = useI18n();
  if (status === "posted") return <Badge tone="green">{td("partner.statement.posted", "已入账")}</Badge>;
  if (status === "pending_approval") return <Badge tone="amber">{td("partner.statement.pending", "待确认")}</Badge>;
  return <Badge tone="red">{td("partner.statement.withheld", "不入账")}</Badge>;
}

const ORDER_TYPES: Record<string, [string, string]> = {
  recharge: ["partner.orderType.recharge", "充值"],
  plan: ["partner.orderType.plan", "套餐购买"],
  plan_upgrade: ["partner.orderType.upgrade", "套餐升级"],
};

function CommissionStatus({ status }: { status: string }) {
  const { td } = useI18n();
  if (status === "settled") return <Badge tone="green">{td("partner.commission.settled", "已结算")}</Badge>;
  if (status === "cancelled") return <Badge tone="gray">{td("partner.commission.cancelled", "已取消")}</Badge>;
  return <Badge tone="amber">{td("partner.commission.pending", "未结算")}</Badge>;
}

/** Commission lines (unsettled, settled, cancelled) of `target`. */
export function Commissions({ target }: { target: string }) {
  const { td, locale } = useI18n();
  const errorText = useErrorText();
  const [page, setPage] = useState(1);
  const [status, setStatus] = useState("");
  const [data, setData] = useState<Paged<PartnerCommission> | null>(null);
  const [error, setError] = useState("");
  useEffect(() => setPage(1), [target, status]);
  useEffect(() => {
    let active = true;
    const params = new URLSearchParams({ page: String(page), page_size: "20" });
    if (target) params.set("partner", target);
    if (status) params.set("status", status);
    api<Paged<PartnerCommission>>(`/api/partner/commissions?${params}`)
      .then((d) => {
        if (!active) return;
        setData(d);
        setError("");
      })
      .catch((err) => {
        if (!active) return;
        setError(errorText(err));
      });
    return () => {
      active = false;
    };
  }, [page, target, status]); // eslint-disable-line react-hooks/exhaustive-deps
  return (
    <Card
      title={td("partner.tab.commissions", "分成明细")}
      actions={
        <select className={inputCls} value={status} onChange={(e) => setStatus(e.target.value)}>
          <option value="">{td("partner.commission.allStatus", "全部状态")}</option>
          <option value="pending">{td("partner.commission.pending", "未结算")}</option>
          <option value="settled">{td("partner.commission.settled", "已结算")}</option>
          <option value="cancelled">{td("partner.commission.cancelled", "已取消")}</option>
        </select>
      }
    >
      {error && <p className="mb-3 text-sm text-red-500">{error}</p>}
      <Table
        head={[
          td("partner.paidAt", "付款时间"),
          td("partner.orderNo", "订单号"),
          td("partner.user", "用户"),
          td("partner.shareLevel", "份额"),
          td("partner.orderType", "订单类型"),
          td("partner.orderAmount", "订单金额"),
          td("partner.rate", "分成比例"),
          td("partner.commission", "分成"),
          td("partner.refunded", "已冲减"),
          td("partner.net", "净额"),
          td("partner.status", "状态"),
          td("partner.statementId", "对账单"),
        ]}
        rows={(data?.items || []).map((c) => {
          const [key, fallback] = ORDER_TYPES[c.order_type] || [c.order_type, c.order_type];
          return [
            shortTime(c.earned_at, locale),
            <span key="o" className="font-mono">{c.order_no}</span>,
            c.user,
            c.share_level === 1 ? td("partner.level1Short", "一级") : td("partner.level2Short", "二级"),
            td(key, fallback),
            usd(c.order_amount),
            `${c.rate_percent}%`,
            usd(c.amount),
            usd(c.refunded),
            usd(c.net),
            <CommissionStatus key="s" status={c.status} />,
            c.statement_id ? <span key="st" className="font-mono text-xs">{c.statement_id}</span> : "--",
          ];
        })}
      />
      {data && <Pager page={page} pageSize={data.page_size} total={data.total} onPage={setPage} />}
    </Card>
  );
}

export function StatementView({ detail }: { detail: StatementDetail }) {
  const { td, locale } = useI18n();
  const s = detail.statement;
  return (
    <div className="space-y-4 text-sm">
      <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
        <Figure label={td("partner.commissionTotal", "本期分成")} value={usd(s.commission_total)} />
        <Figure label={td("partner.clawback", "退款扣回")} value={usd(s.clawback_total)} />
        <Figure label={td("partner.adjustment", "调账")} value={usd(s.adjustment_total)} />
        <Figure label={td("partner.settleAmount", "本期结算")} value={usd(s.settle_amount)} />
      </div>
      <Table
        head={[td("partner.orderNo", "订单号"), td("partner.user", "用户"), td("partner.paidAt", "付款时间"), td("partner.orderType", "订单类型"), td("partner.orderAmount", "订单金额"), td("partner.rate", "分成比例"), td("partner.commission", "分成"), td("partner.refunded", "已冲减"), td("partner.net", "净额")]}
        rows={detail.commissions.map((c) => {
          const [key, fallback] = ORDER_TYPES[c.order_type] || [c.order_type, c.order_type];
          return [<span key="o" className="font-mono">{c.order_no}</span>, c.user, shortTime(c.earned_at, locale), td(key, fallback), usd(c.order_amount), `${c.rate_percent}%`, usd(c.amount), usd(c.refunded), usd(c.net)];
        })}
      />
      {detail.adjustments.length > 0 && (
        <Table
          head={[td("partner.adjustmentKind", "调整类型"), td("partner.amount", "金额"), td("partner.orderNo", "订单号"), td("partner.reason", "原因"), td("partner.time", "时间")]}
          rows={detail.adjustments.map((a) => [
            a.kind === "clawback" ? td("partner.adjust.clawback", "退款扣回") : td("partner.adjust.manual", "手工调账"),
            usd(a.amount),
            a.order_no || "--",
            a.reason || "--",
            shortTime(a.created_at, locale),
          ])}
        />
      )}
      <p className="text-xs text-gray-400">{td("partner.statementNote", "金额单位 USD，账期按 UTC 月份划分。")}</p>
    </div>
  );
}

function Figure({ label, value }: { label: string; value: string }) {
  return (
    <div className="rounded-xl bg-gray-50 p-3 dark:bg-white/5">
      <div className="text-xs text-gray-500">{label}</div>
      <div className="mt-1 font-semibold tabular-nums">{value}</div>
    </div>
  );
}

/** Statements of `target`; a level-1 partner may pass "all" for itself and its level-2 partners. */
export function Statements({ target }: { target: string }) {
  const { td, locale } = useI18n();
  const errorText = useErrorText();
  const [page, setPage] = useState(1);
  const [data, setData] = useState<Paged<PartnerStatement> | null>(null);
  const [detail, setDetail] = useState<StatementDetail | null>(null);
  const [error, setError] = useState("");
  useEffect(() => setPage(1), [target]);
  useEffect(() => {
    api<Paged<PartnerStatement>>(`/api/partner/statements?page=${page}&page_size=20&partner=${encodeURIComponent(target)}`)
      .then((d) => {
        setData(d);
        setError("");
      })
      .catch((err) => setError(errorText(err)));
  }, [page, target]); // eslint-disable-line react-hooks/exhaustive-deps
  const open = (id: string) =>
    api<StatementDetail>(`/api/partner/statements/${encodeURIComponent(id)}`)
      .then(setDetail)
      .catch((err) => setError(errorText(err)));
  return (
    <Card title={td("partner.tab.statements", "对账单")}>
      <p className="mb-3 text-xs text-gray-500">{td("partner.statementHint", "每月结算日平台出上个月的对账单，并把结算金额转入佣金余额。当月的分成在“概览”和“佣金余额”中实时可见。")}</p>
      {error && <p className="mb-3 text-sm text-red-500">{error}</p>}
      <Table
        head={[td("partner.period", "账期"), td("partner.name", "名称"), td("partner.commissionTotal", "本期分成"), td("partner.clawback", "退款扣回"), td("partner.adjustment", "调账"), td("partner.settleAmount", "本期结算"), td("partner.status", "状态"), td("partner.createdAt", "生成时间"), ""]}
        rows={(data?.items || []).map((s) => [
          s.period,
          s.partner_name,
          usd(s.commission_total),
          usd(s.clawback_total),
          usd(s.adjustment_total),
          <b key="t">{usd(s.settle_amount)}</b>,
          <StatementStatus key="s" status={s.status} />,
          shortTime(s.created_at, locale),
          <button key="d" type="button" className={linkBtnCls} onClick={() => void open(s.public_id)}>{td("partner.detail", "详情")}</button>,
        ])}
      />
      {data && <Pager page={page} pageSize={data.page_size} total={data.total} onPage={setPage} />}
      {detail && (
        <Modal wide title={`${detail.statement.partner_name} · ${detail.statement.period}`} onClose={() => setDetail(null)}>
          <StatementView detail={detail} />
        </Modal>
      )}
    </Card>
  );
}

export function Balance({ target }: { target: string }) {
  const { td, locale } = useI18n();
  const errorText = useErrorText();
  const [page, setPage] = useState(1);
  const [data, setData] = useState<PartnerBalance | null>(null);
  const [error, setError] = useState("");
  useEffect(() => setPage(1), [target]);
  useEffect(() => {
    api<PartnerBalance>(`/api/partner/balance?page=${page}&page_size=20&partner=${encodeURIComponent(target)}`)
      .then((d) => {
        setData(d);
        setError("");
      })
      .catch((err) => setError(errorText(err)));
  }, [page, target]); // eslint-disable-line react-hooks/exhaustive-deps
  return (
    <Card title={td("partner.tab.balance", "佣金余额")}>
      {error && <p className="mb-3 text-sm text-red-500">{error}</p>}
      <div className="mb-4 flex flex-wrap gap-6">
        <div>
          <div className="text-xs text-gray-500">{td("partner.balance", "佣金余额")}</div>
          <div className="text-2xl font-semibold tabular-nums">{data ? usd(data.balance) : "—"}</div>
          {data?.frozen && <div className="text-xs text-red-500">{td("partner.frozen", "余额已冻结")}</div>}
        </div>
        <div>
          <div className="text-xs text-gray-500">{td("partner.unsettled", "未结算")}</div>
          <div className="text-2xl font-semibold tabular-nums text-gray-500">{data ? usd(data.unsettled) : "—"}</div>
        </div>
      </div>
      <p className="mb-4 rounded-xl bg-amber-50 px-3 py-2 text-xs text-amber-700 dark:bg-amber-500/10 dark:text-amber-300">
        {td("partner.withdrawSoon", "佣金余额独立于钱包余额，只能提现，不能用于平台消费。提现功能即将开放。")}
      </p>
      <Table
        head={[td("partner.time", "时间"), td("partner.amount", "金额"), td("partner.balanceAfter", "变动后余额"), td("partner.remark", "说明")]}
        rows={(data?.transactions || []).map((t) => [shortTime(t.created_at, locale), usd(t.amount), usd(t.balance_after), t.remark])}
      />
      {data && <Pager page={page} pageSize={20} total={data.total} onPage={setPage} />}
    </Card>
  );
}
