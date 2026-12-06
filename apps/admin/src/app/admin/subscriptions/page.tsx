"use client";

import { useCallback, useEffect, useState } from "react";
import { RefreshCw, X } from "lucide-react";
import { adminApi } from "@/lib/api";

type Plan = { code: string; name: string; interval: "month" | "year"; monthly_credits: number };

type Grant = { kind: "period" | "upgrade"; credits: number; plan_name: string; window_start: string; window_end: string; created_at: string };

type Subscription = {
  public_id: string;
  status: string;
  currency: string;
  plan: Plan;
  pending_plan?: Plan | null;
  current_period_start: string | null;
  current_period_end: string | null;
  cancel_at_period_end: boolean;
  next_charge_amount?: number | null;
  dispute_flag: boolean;
  dispute_note?: string;
  stripe_customer_id?: string;
  stripe_subscription_id?: string;
  created_at: string;
  ended_at?: string | null;
  grants: Grant[];
  user_public_id?: string;
  user_nickname?: string;
};

type StripeEvent = { event_id: string; type: string; result: string; error?: string; received_at: string; processed_at?: string | null };

const STATUS_META: Record<string, { label: string; className: string }> = {
  incomplete: { label: "待支付", className: "bg-gray-100 text-gray-500" },
  active: { label: "生效中", className: "bg-emerald-50 text-emerald-600" },
  suspended: { label: "已停用（续费失败）", className: "bg-red-50 text-red-600" },
  canceled: { label: "已取消（到期结束）", className: "bg-amber-50 text-amber-700" },
  expired: { label: "已结束", className: "bg-gray-100 text-gray-400" },
};

const EVENT_RESULT: Record<string, string> = { processed: "已处理", ignored: "已忽略", failed: "失败", pending: "处理中" };

function time(value?: string | null) {
  return value ? new Date(value).toLocaleString("zh-CN", { hour12: false }) : "-";
}

function StatusBadge({ status }: { status: string }) {
  const meta = STATUS_META[status] || { label: status, className: "bg-gray-100 text-gray-500" };
  return <span className={`rounded-full px-2 py-1 text-xs ${meta.className}`}>{meta.label}</span>;
}

export default function SubscriptionsPage() {
  const [items, setItems] = useState<Subscription[]>([]);
  const [status, setStatus] = useState("");
  const [page, setPage] = useState(1);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(true);
  const [message, setMessage] = useState("");
  const [detailID, setDetailID] = useState("");
  const pageSize = 20;

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const params = new URLSearchParams({ page: String(page), page_size: String(pageSize) });
      if (status) params.set("status", status);
      const result = await adminApi<{ items: Subscription[]; total: number }>(`/subscriptions?${params}`);
      setItems(result.items || []);
      setTotal(result.total || 0);
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "加载订阅失败");
    } finally {
      setLoading(false);
    }
  }, [page, status]);

  useEffect(() => { void load(); }, [load]);

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 className="text-2xl font-bold text-gray-950">订阅管理</h1>
          <p className="mt-1 max-w-3xl text-sm text-gray-500">订阅状态以 Stripe 为准，由 Webhook 同步；每小时会自动核对一次漏发的算力。退款和拒付不会自动处理，拒付的订阅会显示标记，需要人工跟进。</p>
        </div>
        <select value={status} onChange={(e) => { setPage(1); setStatus(e.target.value); }} className="h-10 rounded-xl border border-gray-200 bg-white px-3 text-sm">
          <option value="">全部状态</option>
          {Object.entries(STATUS_META).map(([value, meta]) => <option key={value} value={value}>{meta.label}</option>)}
        </select>
      </div>

      {message && <div className="rounded-xl bg-red-50 px-4 py-3 text-sm text-red-600">{message}</div>}

      <div className="overflow-x-auto rounded-2xl border border-gray-200 bg-white shadow-sm">
        <table className="w-full min-w-[900px] text-sm">
          <thead className="bg-gray-50 text-gray-500">
            <tr>
              <th className="px-4 py-3 text-left">用户</th>
              <th className="px-4 py-3 text-left">套餐</th>
              <th className="px-4 py-3 text-left">状态</th>
              <th className="px-4 py-3 text-left">币种</th>
              <th className="px-4 py-3 text-left">当期结束</th>
              <th className="px-4 py-3 text-left">创建时间</th>
              <th className="px-4 py-3 text-right">操作</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-gray-100">
            {items.map((s) => (
              <tr key={s.public_id} className="hover:bg-gray-50/70">
                <td className="px-4 py-3"><div className="font-medium text-gray-900">{s.user_nickname || "-"}</div><div className="font-mono text-xs text-gray-400">{s.user_public_id}</div></td>
                <td className="px-4 py-3">
                  <div>{s.plan.name} · {s.plan.interval === "year" ? "年付" : "月付"}</div>
                  {s.pending_plan && <div className="text-xs text-amber-600">下期变更为 {s.pending_plan.name}</div>}
                </td>
                <td className="px-4 py-3"><div className="flex flex-wrap items-center gap-1"><StatusBadge status={s.status} />{s.dispute_flag && <span className="rounded-full bg-red-600 px-2 py-1 text-xs text-white">拒付</span>}</div></td>
                <td className="px-4 py-3">{s.currency}</td>
                <td className="px-4 py-3 text-gray-500">{time(s.current_period_end)}</td>
                <td className="px-4 py-3 text-gray-500">{time(s.created_at)}</td>
                <td className="px-4 py-3 text-right"><button type="button" onClick={() => setDetailID(s.public_id)} className="rounded-lg border border-gray-200 px-3 py-1.5 text-xs text-gray-600 hover:bg-gray-50">详情</button></td>
              </tr>
            ))}
            {!loading && items.length === 0 && <tr><td colSpan={7} className="px-4 py-12 text-center text-gray-400">暂无订阅</td></tr>}
            {loading && <tr><td colSpan={7} className="px-4 py-12 text-center text-gray-400">加载中...</td></tr>}
          </tbody>
        </table>
      </div>

      {total > pageSize && (
        <div className="flex items-center justify-end gap-2 text-sm">
          <button type="button" disabled={page <= 1} onClick={() => setPage(page - 1)} className="rounded-lg border px-3 py-1.5 disabled:opacity-40">上一页</button>
          <span className="text-gray-500">{page} / {Math.ceil(total / pageSize)}</span>
          <button type="button" disabled={page * pageSize >= total} onClick={() => setPage(page + 1)} className="rounded-lg border px-3 py-1.5 disabled:opacity-40">下一页</button>
        </div>
      )}

      {detailID && <SubscriptionDetail publicID={detailID} onClose={() => setDetailID("")} onChanged={load} />}
    </div>
  );
}

function SubscriptionDetail({ publicID, onClose, onChanged }: { publicID: string; onClose: () => void; onChanged: () => void }) {
  const [sub, setSub] = useState<Subscription | null>(null);
  const [events, setEvents] = useState<StripeEvent[]>([]);
  const [syncing, setSyncing] = useState(false);
  const [notice, setNotice] = useState("");

  const load = useCallback(async () => {
    const result = await adminApi<{ subscription: Subscription; events: StripeEvent[] }>(`/subscriptions/${encodeURIComponent(publicID)}`);
    setSub(result.subscription);
    setEvents(result.events || []);
  }, [publicID]);

  useEffect(() => { load().catch((error) => setNotice(error instanceof Error ? error.message : "加载失败")); }, [load]);

  const resync = async () => {
    setSyncing(true);
    setNotice("");
    try {
      await adminApi(`/subscriptions/${encodeURIComponent(publicID)}/resync`, { method: "POST" });
      await load();
      onChanged();
      setNotice("已与 Stripe 同步，遗漏的算力已补发（不会重复发放）。");
    } catch (error) {
      setNotice(error instanceof Error ? error.message : "同步失败");
    } finally {
      setSyncing(false);
    }
  };

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/40 p-4" onClick={onClose}>
      <div className="max-h-[90vh] w-full max-w-4xl overflow-y-auto rounded-2xl bg-white p-6 shadow-2xl" onClick={(e) => e.stopPropagation()}>
        <div className="mb-4 flex items-center justify-between">
          <h2 className="font-semibold text-gray-950">订阅详情</h2>
          <div className="flex items-center gap-2">
            <button type="button" onClick={() => void resync()} disabled={syncing || !sub?.stripe_subscription_id} className="inline-flex h-9 items-center gap-1.5 rounded-xl border border-gray-200 px-3 text-sm text-gray-700 hover:bg-gray-50 disabled:opacity-50"><RefreshCw size={14} className={syncing ? "animate-spin" : ""} />重新同步</button>
            <button type="button" onClick={onClose} className="rounded-lg bg-gray-100 p-2 text-gray-500"><X size={16} /></button>
          </div>
        </div>
        {notice && <div className={`mb-4 rounded-xl px-4 py-3 text-sm ${notice.includes("失败") ? "bg-red-50 text-red-600" : "bg-emerald-50 text-emerald-700"}`}>{notice}</div>}
        {!sub ? (
          <div className="py-10 text-center text-sm text-gray-400">加载中...</div>
        ) : (
          <>
            <div className="grid gap-3 text-sm sm:grid-cols-3">
              <Info label="用户" value={`${sub.user_nickname || "-"}（${sub.user_public_id || "-"}）`} />
              <Info label="订阅 ID" value={sub.public_id} />
              <Info label="状态" value={STATUS_META[sub.status]?.label || sub.status} />
              <Info label="当前套餐" value={`${sub.plan.name} · ${sub.plan.interval === "year" ? "年付" : "月付"} · 每月 ${sub.plan.monthly_credits}`} />
              <Info label="待生效变更" value={sub.pending_plan ? `下期变更为 ${sub.pending_plan.name}` : "无"} />
              <Info label="币种 / 下次扣款" value={`${sub.currency}${sub.next_charge_amount != null ? ` / ${sub.next_charge_amount}` : ""}`} />
              <Info label="当期" value={`${time(sub.current_period_start)} – ${time(sub.current_period_end)}`} />
              <Info label="Stripe 客户" value={sub.stripe_customer_id || "-"} />
              <Info label="Stripe 订阅" value={sub.stripe_subscription_id || "-"} />
            </div>
            {sub.dispute_flag && <div className="mt-4 rounded-xl border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-700">拒付标记：{sub.dispute_note || "已收到拒付通知"}。系统不会自动收回算力，请在 Stripe 后台处理后，按需用余额调整功能人工处理。</div>}

            <div className="mt-6 mb-2 text-sm font-semibold text-gray-900">算力发放记录（{sub.grants.length}）</div>
            <div className="overflow-hidden rounded-xl border">
              <table className="w-full text-sm">
                <thead className="bg-gray-50 text-xs text-gray-500"><tr><th className="px-3 py-2 text-left">类型</th><th className="px-3 py-2 text-left">套餐</th><th className="px-3 py-2 text-right">算力</th><th className="px-3 py-2 text-left">有效期</th><th className="px-3 py-2 text-left">发放时间</th></tr></thead>
                <tbody className="divide-y">
                  {sub.grants.map((g) => (
                    <tr key={`${g.kind}-${g.window_start}-${g.created_at}`}>
                      <td className="px-3 py-2">{g.kind === "upgrade" ? "升级补发" : "每期发放"}</td>
                      <td className="px-3 py-2">{g.plan_name}</td>
                      <td className="px-3 py-2 text-right">{g.credits}</td>
                      <td className="px-3 py-2">{time(g.window_start)} – {time(g.window_end)}</td>
                      <td className="px-3 py-2">{time(g.created_at)}</td>
                    </tr>
                  ))}
                  {sub.grants.length === 0 && <tr><td colSpan={5} className="px-3 py-6 text-center text-xs text-gray-400">暂无发放记录</td></tr>}
                </tbody>
              </table>
            </div>

            <div className="mt-6 mb-2 text-sm font-semibold text-gray-900">Stripe 事件（最近 {events.length} 条）</div>
            <div className="overflow-hidden rounded-xl border">
              <table className="w-full text-sm">
                <thead className="bg-gray-50 text-xs text-gray-500"><tr><th className="px-3 py-2 text-left">事件</th><th className="px-3 py-2 text-left">结果</th><th className="px-3 py-2 text-left">收到时间</th><th className="px-3 py-2 text-left">说明</th></tr></thead>
                <tbody className="divide-y">
                  {events.map((e) => (
                    <tr key={e.event_id}>
                      <td className="px-3 py-2"><div>{e.type}</div><div className="font-mono text-[10px] text-gray-400">{e.event_id}</div></td>
                      <td className={`px-3 py-2 ${e.result === "failed" ? "text-red-600" : ""}`}>{EVENT_RESULT[e.result] || e.result}</td>
                      <td className="px-3 py-2">{time(e.received_at)}</td>
                      <td className="px-3 py-2 text-xs text-gray-500">{e.error || ""}</td>
                    </tr>
                  ))}
                  {events.length === 0 && <tr><td colSpan={4} className="px-3 py-6 text-center text-xs text-gray-400">暂无事件</td></tr>}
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
