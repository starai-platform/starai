"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { Search } from "lucide-react";
import { adminApi } from "@/lib/api";
import { AdminPagination } from "@/components/AdminPagination";
import { Badge, COMMISSION_STATUS, Modal, ORDER_TYPE, Table, ghostBtn, inputCls, primaryBtn, time, usd, type Commission } from "@/components/partner/shared";

export default function PartnerCommissionsPage() {
  const [items, setItems] = useState<Commission[]>([]);
  const [total, setTotal] = useState(0);
  const [page, setPage] = useState(1);
  const [status, setStatus] = useState("");
  const [partnerQuery, setPartnerQuery] = useState("");
  const [partner, setPartner] = useState("");
  const [partnerName, setPartnerName] = useState("");
  const [orderQuery, setOrderQuery] = useState("");
  const [orderNo, setOrderNo] = useState("");
  const [ready, setReady] = useState(false);
  const [message, setMessage] = useState("");
  const [refundOrder, setRefundOrder] = useState("");
  const reqIdRef = useRef(0);
  const pageSize = 20;

  useEffect(() => {
    const q = new URLSearchParams(window.location.search);
    const p = q.get("partner") || "";
    const pn = q.get("partner_name") || "";
    const o = q.get("order_no") || "";
    setPartner(p);
    setPartnerName(pn);
    setPartnerQuery(pn || p);
    setOrderNo(o);
    setOrderQuery(o);
    setReady(true);
  }, []);

  const clearPartnerUrl = () => {
    const u = new URL(window.location.href);
    u.searchParams.delete("partner");
    u.searchParams.delete("partner_name");
    window.history.replaceState(null, "", u.pathname + (u.search ? u.search : ""));
  };

  const load = useCallback(async () => {
    if (!ready) return;
    const reqId = ++reqIdRef.current;
    try {
      const params = new URLSearchParams({ page: String(page), page_size: String(pageSize) });
      if (status) params.set("status", status);
      if (partner) params.set("partner", partner);
      if (orderNo) params.set("order_no", orderNo);
      const r = await adminApi<{ items: Commission[]; total: number }>(`/partner-commissions?${params}`);
      if (reqId !== reqIdRef.current) return;
      const list = r.items || [];
      setItems(list);
      setTotal(r.total || 0);
      if (partner && list.length > 0 && partner.startsWith("ptn_")) {
        setPartnerName((prev) => prev || list[0].partner_name);
      }
      setMessage("");
    } catch (err) {
      if (reqId !== reqIdRef.current) return;
      setMessage(err instanceof Error ? err.message : "加载失败");
    }
  }, [ready, page, status, partner, orderNo]);

  useEffect(() => {
    void load();
  }, [load]);

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 className="text-2xl font-bold text-gray-950">分成明细</h1>
          <p className="mt-1 max-w-3xl text-sm text-gray-500">
            归属代理的用户每笔真实付款（充值、套餐购买和升级）生成分成，一级、二级各一行。平台没有自动退款流程：在支付渠道退款后，请在这里登记退款金额，系统按比例冲减分成——未结算的直接减少，已结算的在下一期对账单扣回。
          </p>
        </div>
        <button type="button" className={primaryBtn} onClick={() => setRefundOrder(orderNo || " ")}>
          登记退款
        </button>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <form
          onSubmit={(e) => {
            e.preventDefault();
            setPage(1);
            setOrderNo(orderQuery.trim());
          }}
          className="flex h-10 items-center gap-2 rounded-xl border border-gray-200 bg-white px-3"
        >
          <Search size={14} className="text-gray-400" />
          <input value={orderQuery} onChange={(e) => setOrderQuery(e.target.value)} placeholder="订单号" className="w-56 text-sm outline-none" />
        </form>
        <form
          onSubmit={(e) => {
            e.preventDefault();
            const q = partnerQuery.trim();
            setPage(1);
            setPartner(q);
            setPartnerName("");
            if (!q) clearPartnerUrl();
          }}
          className="flex h-10 items-center gap-2 rounded-xl border border-gray-200 bg-white px-3"
        >
          <Search size={14} className="text-gray-400" />
          <input value={partnerQuery} onChange={(e) => setPartnerQuery(e.target.value)} placeholder="代理名称 / ID" className="w-44 text-sm outline-none" />
        </form>
        <select className={inputCls} value={status} onChange={(e) => { setPage(1); setStatus(e.target.value); }}>
          <option value="">全部状态</option>
          {Object.entries(COMMISSION_STATUS).map(([k, v]) => (
            <option key={k} value={k}>
              {v.label}
            </option>
          ))}
        </select>
        {partner && (
          <button
            type="button"
            className={ghostBtn}
            onClick={() => {
              setPage(1);
              setPartner("");
              setPartnerName("");
              setPartnerQuery("");
              clearPartnerUrl();
            }}
          >
            只看代理 {partnerName || partner} ✕
          </button>
        )}
      </div>
      {message && <p className="text-sm text-red-500">{message}</p>}
      <Table
        head={["付款时间", "订单号", "用户", "代理", "份额", "类型", "订单金额", "比例", "分成", "已冲减", "净额", "状态", "对账单", ""]}
        rows={items.map((c) => [
          time(c.earned_at),
          <span key="o" className="font-mono text-xs">{c.order_no}</span>,
          c.user,
          c.partner_name,
          c.share_level === 1 ? "一级" : "二级",
          ORDER_TYPE[c.order_type] || c.order_type,
          usd(c.order_amount),
          `${c.rate_percent}%`,
          usd(c.amount),
          usd(c.refunded),
          usd(c.net),
          <Badge key="s" meta={COMMISSION_STATUS[c.status]} />,
          c.statement_id ? <span key="st" className="font-mono text-xs">{c.statement_id}</span> : "-",
          <button key="r" type="button" className="text-sm text-blue-600 hover:underline" onClick={() => setRefundOrder(c.order_no)}>
            登记退款
          </button>,
        ])}
      />
      <AdminPagination page={page} total={total} pageSize={pageSize} onPageChange={setPage} />
      {refundOrder && <RefundDialog initialOrder={refundOrder.trim()} onClose={() => setRefundOrder("")} onDone={() => { setRefundOrder(""); void load(); }} />}
    </div>
  );
}

function RefundDialog({ initialOrder, onClose, onDone }: { initialOrder: string; onClose: () => void; onDone: () => void }) {
  const [orderNo, setOrderNo] = useState(initialOrder);
  const [info, setInfo] = useState<{ order_amount: number; items: { amount: number; note: string; created_at: string }[] } | null>(null);
  const [amount, setAmount] = useState("");
  const [note, setNote] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const lookup = useCallback(async (no: string) => {
    if (!no) return;
    try {
      setInfo(await adminApi(`/partner-refunds?order_no=${encodeURIComponent(no)}`));
      setError("");
    } catch (err) {
      setInfo(null);
      setError(err instanceof Error ? err.message : "查询失败");
    }
  }, []);
  useEffect(() => {
    void lookup(initialOrder);
  }, [initialOrder, lookup]);

  const refunded = (info?.items || []).reduce((s, r) => s + r.amount, 0);
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!window.confirm(`确认登记订单 ${orderNo} 退款 US$${Number(amount).toFixed(2)}？登记后不能撤销。`)) return;
    setBusy(true);
    setError("");
    try {
      await adminApi("/partner-refunds", { method: "POST", body: JSON.stringify({ order_no: orderNo, amount: Number(amount), note }) });
      onDone();
    } catch (err) {
      setError(err instanceof Error ? err.message : "登记失败");
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal title="登记退款" onClose={onClose}>
      <form onSubmit={submit} className="space-y-3 text-sm">
        <div className="flex gap-2">
          <input className={`${inputCls} flex-1 font-mono`} value={orderNo} required placeholder="订单号" onChange={(e) => setOrderNo(e.target.value.trim())} />
          <button type="button" className={ghostBtn} onClick={() => void lookup(orderNo)}>
            查询
          </button>
        </div>
        {info && (
          <div className="rounded-xl bg-gray-50 p-3 text-gray-600">
            订单金额 {usd(info.order_amount)}，已登记退款 {usd(refunded)}，最多还可登记 {usd(info.order_amount - refunded)}。
            {info.items.map((r, i) => (
              <div key={i} className="mt-1 text-xs text-gray-400">
                {time(r.created_at)} 退款 {usd(r.amount)} {r.note}
              </div>
            ))}
          </div>
        )}
        <label className="block">
          <span className="mb-1 block text-gray-600">本次退款金额（USD，按支付渠道实际退款填写）</span>
          <input className={`${inputCls} w-40`} value={amount} required inputMode="decimal" onChange={(e) => setAmount(e.target.value.replace(/[^0-9.]/g, ""))} />
        </label>
        <label className="block">
          <span className="mb-1 block text-gray-600">备注</span>
          <input className={`${inputCls} w-full`} value={note} onChange={(e) => setNote(e.target.value)} placeholder="如：Stripe 退款单号" />
        </label>
        <p className="text-xs text-gray-500">只冲减代理分成，不处理用户的算力；算力请在用户管理中用余额调整人工处理。</p>
        {error && <p className="text-red-500">{error}</p>}
        <div className="flex justify-end gap-2">
          <button type="button" className={ghostBtn} onClick={onClose}>
            取消
          </button>
          <button type="submit" className={primaryBtn} disabled={busy || !info}>
            登记
          </button>
        </div>
      </form>
    </Modal>
  );
}
