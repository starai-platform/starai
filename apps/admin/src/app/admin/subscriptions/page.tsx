"use client";

import { useCallback, useEffect, useState } from "react";
import { Search, X } from "lucide-react";
import { adminApi } from "@/lib/api";

type Purchase = {
  public_id: string;
  plan_code: string;
  plan_name: string;
  term: "month" | "year";
  months: number;
  order_no: string;
  /** The payment that created the purchase. */
  amount: number;
  /** The first payment plus the paid upgrades. */
  paid_total?: number;
  currency: string;
  starts_at: string;
  ends_at: string;
  status: "active" | "queued" | "ended";
  created_at: string;
  user_public_id?: string;
  nickname?: string;
};

type Grant = {
  id: number;
  month_index: number;
  months: number;
  kind: "month" | "upgrade";
  plan_name: string;
  credits: number;
  window_start: string;
  window_end: string;
  granted_at: string | null;
  order_no: string;
};

type PlanOrder = { order_no: string; order_type: string; channel: string; amount: number; currency: string; status: string; paid_at: string | null; created_at: string };

const STATUS_META: Record<string, { label: string; className: string }> = {
  active: { label: "生效中", className: "bg-emerald-50 text-emerald-600" },
  queued: { label: "排队中", className: "bg-blue-50 text-blue-600" },
  ended: { label: "已结束", className: "bg-gray-100 text-gray-400" },
};

const ORDER_TYPE: Record<string, string> = { plan: "购买", plan_upgrade: "升级", recharge: "充值" };
const ORDER_STATUS: Record<string, string> = { paid: "已支付", pending: "待支付", expired: "已过期", failed: "失败" };

function time(value?: string | null) {
  return value ? new Date(value).toLocaleString("zh-CN", { hour12: false }) : "-";
}

function money(amount: number, currency: string) {
  try {
    return new Intl.NumberFormat("zh-CN", { style: "currency", currency, maximumFractionDigits: currency === "JPY" ? 0 : 2 }).format(amount);
  } catch {
    return `${amount} ${currency}`;
  }
}

/** What the user paid for a purchase in total, and how, when it was upgraded. */
function paidLabel(p: Purchase) {
  const total = p.paid_total ?? p.amount;
  const upgrades = Math.round((total - p.amount) * 100) / 100;
  if (upgrades <= 0) return money(total, p.currency);
  return `${money(total, p.currency)}（首次 ${money(p.amount, p.currency)} + 升级补差价 ${money(upgrades, p.currency)}）`;
}

function StatusBadge({ status }: { status: string }) {
  const meta = STATUS_META[status] || { label: status, className: "bg-gray-100 text-gray-500" };
  return <span className={`rounded-full px-2 py-1 text-xs ${meta.className}`}>{meta.label}</span>;
}

export default function SubscriptionsPage() {
  const [items, setItems] = useState<Purchase[]>([]);
  const [status, setStatus] = useState("all");
  const [query, setQuery] = useState("");
  const [search, setSearch] = useState("");
  const [page, setPage] = useState(1);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(true);
  const [message, setMessage] = useState("");
  const [detailID, setDetailID] = useState("");
  const pageSize = 20;

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const params = new URLSearchParams({ page: String(page), page_size: String(pageSize), status });
      if (search) params.set("q", search);
      const result = await adminApi<{ items: Purchase[]; total: number }>(`/subscriptions?${params}`);
      setItems(result.items || []);
      setTotal(result.total || 0);
      setMessage("");
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "加载购买记录失败");
    } finally {
      setLoading(false);
    }
  }, [page, status, search]);

  useEffect(() => {
    void load();
  }, [load]);

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 className="text-2xl font-bold text-gray-950">套餐购买记录</h1>
          <p className="mt-1 max-w-3xl text-sm text-gray-500">
            每次购买付款成功生成一条购买记录，升级记在原购买上，金额为实付合计（第一次付款加升级补的差价）。套餐生效期间用户只能升级；购买前打开的付款页在有效期内付款时，会顺延到当前套餐之后（排队中）。年付的算力每月开始时自动发放。套餐不自动续费，退款需在支付渠道处理后，用余额调整功能人工处理算力。
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <form
            onSubmit={(e) => {
              e.preventDefault();
              setPage(1);
              setSearch(query.trim());
            }}
            className="flex h-10 items-center gap-2 rounded-xl border border-gray-200 bg-white px-3"
          >
            <Search size={14} className="text-gray-400" />
            <input value={query} onChange={(e) => setQuery(e.target.value)} placeholder="用户 ID / 昵称 / 订单号" className="w-48 text-sm outline-none" />
          </form>
          <select
            value={status}
            onChange={(e) => {
              setPage(1);
              setStatus(e.target.value);
            }}
            className="h-10 rounded-xl border border-gray-200 bg-white px-3 text-sm"
          >
            <option value="all">全部状态</option>
            {Object.entries(STATUS_META).map(([value, meta]) => (
              <option key={value} value={value}>
                {meta.label}
              </option>
            ))}
          </select>
        </div>
      </div>

      {message && <div className="rounded-xl bg-red-50 px-4 py-3 text-sm text-red-600">{message}</div>}

      <div className="overflow-x-auto rounded-2xl border border-gray-200 bg-white shadow-sm">
        <table className="w-full min-w-[960px] text-sm">
          <thead className="bg-gray-50 text-gray-500">
            <tr>
              <th className="px-4 py-3 text-left">用户</th>
              <th className="px-4 py-3 text-left">套餐</th>
              <th className="px-4 py-3 text-left">实付金额</th>
              <th className="px-4 py-3 text-left">起止时间</th>
              <th className="px-4 py-3 text-left">状态</th>
              <th className="px-4 py-3 text-left">购买时间</th>
              <th className="px-4 py-3 text-right">操作</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-gray-100">
            {items.map((p) => (
              <tr key={p.public_id} className="hover:bg-gray-50/70">
                <td className="px-4 py-3">
                  <div className="font-medium text-gray-900">{p.nickname || "-"}</div>
                  <div className="font-mono text-xs text-gray-400">{p.user_public_id}</div>
                </td>
                <td className="px-4 py-3">
                  {p.plan_name} · {p.term === "year" ? "年付" : "月付"}
                </td>
                <td className="px-4 py-3">{money(p.paid_total ?? p.amount, p.currency)}</td>
                <td className="px-4 py-3 text-gray-500">
                  {time(p.starts_at)} – {time(p.ends_at)}
                </td>
                <td className="px-4 py-3">
                  <StatusBadge status={p.status} />
                </td>
                <td className="px-4 py-3 text-gray-500">{time(p.created_at)}</td>
                <td className="px-4 py-3 text-right">
                  <button type="button" onClick={() => setDetailID(p.public_id)} className="rounded-lg border border-gray-200 px-3 py-1.5 text-xs text-gray-600 hover:bg-gray-50">
                    详情
                  </button>
                </td>
              </tr>
            ))}
            {!loading && items.length === 0 && (
              <tr>
                <td colSpan={7} className="px-4 py-12 text-center text-gray-400">
                  暂无购买记录
                </td>
              </tr>
            )}
            {loading && (
              <tr>
                <td colSpan={7} className="px-4 py-12 text-center text-gray-400">
                  加载中...
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>

      {total > pageSize && (
        <div className="flex items-center justify-end gap-2 text-sm">
          <button type="button" disabled={page <= 1} onClick={() => setPage(page - 1)} className="rounded-lg border px-3 py-1.5 disabled:opacity-40">
            上一页
          </button>
          <span className="text-gray-500">
            {page} / {Math.ceil(total / pageSize)}
          </span>
          <button type="button" disabled={page * pageSize >= total} onClick={() => setPage(page + 1)} className="rounded-lg border px-3 py-1.5 disabled:opacity-40">
            下一页
          </button>
        </div>
      )}

      {detailID && <PurchaseDetail publicID={detailID} onClose={() => setDetailID("")} />}
    </div>
  );
}

function PurchaseDetail({ publicID, onClose }: { publicID: string; onClose: () => void }) {
  const [detail, setDetail] = useState<{ purchase: Purchase; grants: Grant[]; orders: PlanOrder[] } | null>(null);
  const [notice, setNotice] = useState("");

  useEffect(() => {
    adminApi<{ purchase: Purchase; grants: Grant[]; orders: PlanOrder[] }>(`/subscriptions/${encodeURIComponent(publicID)}`)
      .then(setDetail)
      .catch((error) => setNotice(error instanceof Error ? error.message : "加载失败"));
  }, [publicID]);

  const p = detail?.purchase;
  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/40 p-4" onClick={onClose}>
      <div className="max-h-[90vh] w-full max-w-4xl overflow-y-auto rounded-2xl bg-white p-6 shadow-2xl" onClick={(e) => e.stopPropagation()}>
        <div className="mb-4 flex items-center justify-between">
          <h2 className="font-semibold text-gray-950">购买详情</h2>
          <button type="button" onClick={onClose} className="rounded-lg bg-gray-100 p-2 text-gray-500">
            <X size={16} />
          </button>
        </div>
        {notice && <div className="mb-4 rounded-xl bg-red-50 px-4 py-3 text-sm text-red-600">{notice}</div>}
        {!detail || !p ? (
          !notice && <div className="py-10 text-center text-sm text-gray-400">加载中...</div>
        ) : (
          <>
            <div className="grid gap-3 text-sm sm:grid-cols-3">
              <Info label="用户" value={`${p.nickname || "-"}（${p.user_public_id || "-"}）`} />
              <Info label="购买 ID" value={p.public_id} />
              <Info label="状态" value={STATUS_META[p.status]?.label || p.status} />
              <Info label="当前套餐" value={`${p.plan_name} · ${p.term === "year" ? "年付（12 个月）" : "月付（1 个月）"}`} />
              <Info label="实付金额" value={paidLabel(p)} />
              <Info label="起止时间" value={`${time(p.starts_at)} – ${time(p.ends_at)}`} />
            </div>

            <div className="mb-2 mt-6 text-sm font-semibold text-gray-900">每月发放（{detail.grants.length}）</div>
            <div className="overflow-hidden rounded-xl border">
              <table className="w-full text-sm">
                <thead className="bg-gray-50 text-xs text-gray-500">
                  <tr>
                    <th className="px-3 py-2 text-left">月份</th>
                    <th className="px-3 py-2 text-left">类型</th>
                    <th className="px-3 py-2 text-left">套餐</th>
                    <th className="px-3 py-2 text-right">算力</th>
                    <th className="px-3 py-2 text-left">有效期</th>
                    <th className="px-3 py-2 text-left">发放</th>
                  </tr>
                </thead>
                <tbody className="divide-y">
                  {detail.grants.map((g) => (
                    <tr key={g.id}>
                      <td className="px-3 py-2">
                        {g.month_index}/{g.months}
                      </td>
                      <td className="px-3 py-2">{g.kind === "upgrade" ? "升级补发" : "每月发放"}</td>
                      <td className="px-3 py-2">{g.plan_name}</td>
                      <td className="px-3 py-2 text-right">{g.credits.toLocaleString()}</td>
                      <td className="px-3 py-2">
                        {time(g.window_start)} – {time(g.window_end)}
                      </td>
                      <td className="px-3 py-2">{g.granted_at ? time(g.granted_at) : <span className="text-amber-600">待发放</span>}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>

            <div className="mb-2 mt-6 text-sm font-semibold text-gray-900">支付订单（{detail.orders.length}）</div>
            <div className="overflow-hidden rounded-xl border">
              <table className="w-full text-sm">
                <thead className="bg-gray-50 text-xs text-gray-500">
                  <tr>
                    <th className="px-3 py-2 text-left">订单号</th>
                    <th className="px-3 py-2 text-left">类型</th>
                    <th className="px-3 py-2 text-left">渠道</th>
                    <th className="px-3 py-2 text-right">金额</th>
                    <th className="px-3 py-2 text-left">状态</th>
                    <th className="px-3 py-2 text-left">支付时间</th>
                  </tr>
                </thead>
                <tbody className="divide-y">
                  {detail.orders.map((o) => (
                    <tr key={o.order_no}>
                      <td className="px-3 py-2 font-mono text-xs">{o.order_no}</td>
                      <td className="px-3 py-2">{ORDER_TYPE[o.order_type] || o.order_type}</td>
                      <td className="px-3 py-2">{o.channel}</td>
                      <td className="px-3 py-2 text-right">{money(o.amount, o.currency)}</td>
                      <td className="px-3 py-2">{ORDER_STATUS[o.status] || o.status}</td>
                      <td className="px-3 py-2">{time(o.paid_at)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </>
        )}
      </div>
    </div>
  );
}

function Info({ label, value }: { label: string; value: string }) {
  return (
    <div className="rounded-xl bg-gray-50 px-3 py-2">
      <div className="text-[11px] text-gray-400">{label}</div>
      <div className="mt-0.5 break-all text-gray-900">{value}</div>
    </div>
  );
}
