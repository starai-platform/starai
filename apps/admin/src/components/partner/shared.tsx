"use client";

import type { ReactNode } from "react";
import { API_URL, getAdminToken } from "@/lib/api";

export type AdminPartner = {
  public_id: string;
  level: 1 | 2;
  name: string;
  rate_bp: number;
  rate_percent: number;
  status: "active" | "stopped";
  stop_type?: "normal" | "violation";
  bound: boolean;
  user_public_id?: string;
  user_label?: string;
  parent_public_id?: string;
  parent_name?: string;
  created_at: string;
  stopped_at?: string;
  codes?: number;
  subs?: number;
  registrations?: number;
  paid_amount?: number;
  commission_total?: number;
  balance?: number;
  flagged?: number;
};

export type PartnerCode = { id: number; code: string; label: string; status: string; created_at: string };

export type Commission = {
  id: number;
  order_no: string;
  user: string;
  partner_name: string;
  share_level: number;
  order_type: string;
  order_amount: number;
  base_amount: number;
  rate_percent: number;
  amount: number;
  refunded: number;
  net: number;
  status: "pending" | "settled" | "cancelled";
  earned_at: string;
  statement_id?: string;
};

export type Statement = {
  public_id: string;
  partner_public_id: string;
  partner_name: string;
  partner_level: number;
  period: string;
  commission_total: number;
  clawback_total: number;
  adjustment_total: number;
  settle_amount: number;
  status: "pending_approval" | "posted" | "withheld";
  created_at: string;
  posted_at?: string;
};

export type StatementDetail = {
  statement: Statement;
  commissions: Commission[];
  adjustments: { kind: string; amount: number; order_no?: string; reason: string; created_at: string }[];
};

export function usd(value?: number) {
  const v = Number(value || 0);
  return (v < 0 ? "-" : "") + "US$" + Math.abs(v).toFixed(2);
}

export function time(value?: string | null) {
  return value ? new Date(value).toLocaleString("zh-CN", { hour12: false }) : "-";
}

export const ORDER_TYPE: Record<string, string> = { recharge: "充值", plan: "套餐购买", plan_upgrade: "套餐升级" };
export const COMMISSION_STATUS: Record<string, { label: string; className: string }> = {
  pending: { label: "未结算", className: "bg-blue-50 text-blue-600" },
  settled: { label: "已结算", className: "bg-emerald-50 text-emerald-600" },
  cancelled: { label: "已取消", className: "bg-gray-100 text-gray-400" },
};
export const STATEMENT_STATUS: Record<string, { label: string; className: string }> = {
  posted: { label: "已入账", className: "bg-emerald-50 text-emerald-600" },
  pending_approval: { label: "待确认", className: "bg-amber-50 text-amber-600" },
  withheld: { label: "不入账", className: "bg-red-50 text-red-600" },
};

export function Badge({ meta }: { meta?: { label: string; className: string } }) {
  if (!meta) return null;
  return <span className={`whitespace-nowrap rounded-full px-2 py-1 text-xs ${meta.className}`}>{meta.label}</span>;
}

export function PartnerStatus({ p }: { p: Pick<AdminPartner, "status" | "stop_type"> }) {
  if (p.status === "active") return <Badge meta={{ label: "启用", className: "bg-emerald-50 text-emerald-600" }} />;
  return p.stop_type === "violation" ? <Badge meta={{ label: "违规停用", className: "bg-red-50 text-red-600" }} /> : <Badge meta={{ label: "正常停用", className: "bg-gray-100 text-gray-500" }} />;
}

export function Modal({ title, onClose, children, wide }: { title: ReactNode; onClose: () => void; children: ReactNode; wide?: boolean }) {
  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/40 p-4" onClick={onClose}>
      <div className={`flex max-h-[88vh] w-full ${wide ? "max-w-6xl" : "max-w-lg"} flex-col overflow-hidden rounded-2xl bg-white shadow-xl`} onClick={(e) => e.stopPropagation()}>
        <div className="flex items-center justify-between border-b border-gray-100 px-5 py-3">
          <h3 className="font-semibold text-gray-950">{title}</h3>
          <button type="button" onClick={onClose} className="text-sm text-gray-500 hover:text-gray-900">
            关闭
          </button>
        </div>
        <div className="overflow-y-auto p-5">{children}</div>
      </div>
    </div>
  );
}

export function Table({ head, rows, empty = "暂无数据" }: { head: ReactNode[]; rows: ReactNode[][]; empty?: string }) {
  return (
    <div className="overflow-x-auto rounded-2xl border border-gray-200 bg-white">
      <table className="w-full text-left text-sm">
        <thead className="bg-gray-50 text-xs text-gray-500">
          <tr>
            {head.map((h, i) => (
              <th key={i} className="whitespace-nowrap px-4 py-3 font-medium">
                {h}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.length === 0 ? (
            <tr>
              <td colSpan={head.length} className="px-4 py-10 text-center text-gray-400">
                {empty}
              </td>
            </tr>
          ) : (
            rows.map((cells, i) => (
              <tr key={i} className="border-t border-gray-100">
                {cells.map((c, j) => (
                  <td key={j} className="whitespace-nowrap px-4 py-3 text-gray-700">
                    {c}
                  </td>
                ))}
              </tr>
            ))
          )}
        </tbody>
      </table>
    </div>
  );
}

export function StatementView({ detail }: { detail: StatementDetail }) {
  const s = detail.statement;
  return (
    <div className="space-y-4 text-sm">
      <div className="grid grid-cols-2 gap-3 md:grid-cols-5">
        {[
          ["状态", <Badge key="s" meta={STATEMENT_STATUS[s.status]} />],
          ["本期分成", usd(s.commission_total)],
          ["退款扣回", usd(s.clawback_total)],
          ["调账", usd(s.adjustment_total)],
          ["本期结算", usd(s.settle_amount)],
        ].map(([label, value], i) => (
          <div key={i} className="rounded-xl bg-gray-50 p-3">
            <div className="text-xs text-gray-500">{label}</div>
            <div className="mt-1 font-semibold">{value}</div>
          </div>
        ))}
      </div>
      <Table
        head={["订单号", "用户", "付款时间", "类型", "订单金额", "比例", "分成", "已冲减", "净额"]}
        rows={detail.commissions.map((c) => [<span key="o" className="font-mono text-xs">{c.order_no}</span>, c.user, time(c.earned_at), ORDER_TYPE[c.order_type] || c.order_type, usd(c.order_amount), `${c.rate_percent}%`, usd(c.amount), usd(c.refunded), usd(c.net)])}
      />
      {detail.adjustments.length > 0 && (
        <Table
          head={["调整类型", "金额", "订单号", "原因", "时间"]}
          rows={detail.adjustments.map((a) => [a.kind === "clawback" ? "退款扣回" : "手工调账", usd(a.amount), a.order_no || "-", a.reason || "-", time(a.created_at)])}
        />
      )}
    </div>
  );
}

/** Downloads a statement CSV with the admin session. */
export async function downloadStatementCSV(publicID: string) {
  const token = getAdminToken();
  const res = await fetch(`${API_URL}/admin/api/partner-statements/${encodeURIComponent(publicID)}/export`, {
    credentials: "include",
    headers: token ? { Authorization: `Bearer ${token}` } : undefined,
  });
  if (!res.ok) {
    let message = `导出失败（${res.status}）`;
    try {
      message = (await res.json()).message || message;
    } catch {
      /* not JSON */
    }
    throw new Error(message);
  }
  const blob = await res.blob();
  const name = /filename="([^"]+)"/.exec(res.headers.get("content-disposition") || "")?.[1] || `statement-${publicID}.csv`;
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  a.click();
  URL.revokeObjectURL(url);
}

export const inputCls = "h-10 rounded-xl border border-gray-200 bg-white px-3 text-sm outline-none focus:border-gray-400";
export const primaryBtn = "rounded-xl bg-gray-950 px-4 py-2 text-sm font-medium text-white disabled:opacity-50";
export const ghostBtn = "rounded-xl border border-gray-200 px-3 py-1.5 text-sm text-gray-700 hover:bg-gray-50 disabled:opacity-50";
