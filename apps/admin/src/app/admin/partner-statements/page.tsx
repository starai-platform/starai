"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { Search } from "lucide-react";
import { adminApi } from "@/lib/api";
import { AdminPagination } from "@/components/AdminPagination";
import { Badge, Modal, STATEMENT_STATUS, StatementView, Table, downloadStatementCSV, ghostBtn, inputCls, primaryBtn, time, usd, type Statement, type StatementDetail } from "@/components/partner/shared";

export default function PartnerStatementsPage() {
  const [items, setItems] = useState<Statement[]>([]);
  const [total, setTotal] = useState(0);
  const [page, setPage] = useState(1);
  const [status, setStatus] = useState("");
  const [period, setPeriod] = useState("");
  const [partnerQuery, setPartnerQuery] = useState("");
  const [partner, setPartner] = useState("");
  const [partnerName, setPartnerName] = useState("");
  const [ready, setReady] = useState(false);
  const [message, setMessage] = useState("");
  const [detail, setDetail] = useState<StatementDetail | null>(null);
  const [busy, setBusy] = useState(false);
  const reqIdRef = useRef(0);
  const pageSize = 20;

  useEffect(() => {
    const q = new URLSearchParams(window.location.search);
    const p = q.get("partner") || "";
    const pn = q.get("partner_name") || "";
    setPartner(p);
    setPartnerName(pn);
    setPartnerQuery(pn || p);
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
      if (period) params.set("period", period);
      if (partner) params.set("partner", partner);
      const r = await adminApi<{ items: Statement[]; total: number }>(`/partner-statements?${params}`);
      if (reqId !== reqIdRef.current) return;
      const list = r.items || [];
      setItems(list);
      setTotal(r.total || 0);
      if (partner && list.length > 0 && partner.startsWith("ptn_")) {
        setPartnerName((prev) => prev || list[0].partner_name);
      }
    } catch (err) {
      if (reqId !== reqIdRef.current) return;
      setMessage(err instanceof Error ? err.message : "加载失败");
    }
  }, [ready, page, status, period, partner]);

  useEffect(() => {
    void load();
  }, [load]);

  const act = async (fn: () => Promise<unknown>, done?: string) => {
    setBusy(true);
    setMessage("");
    try {
      await fn();
      if (done) setMessage(done);
      await load();
    } catch (err) {
      setMessage(err instanceof Error ? err.message : "操作失败");
    } finally {
      setBusy(false);
    }
  };

  const open = (id: string) => act(async () => setDetail(await adminApi<StatementDetail>(`/partner-statements/${encodeURIComponent(id)}`)));
  const approve = (id: string) =>
    window.confirm("确认后结算金额会转入代理的佣金余额，不能撤销。确认入账吗？") &&
    act(async () => {
      await adminApi(`/partner-statements/${encodeURIComponent(id)}/approve`, { method: "POST" });
      setDetail(null);
    }, "已确认入账");

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 className="text-2xl font-bold text-gray-950">代理对账单</h1>
          <p className="mt-1 max-w-3xl text-sm text-gray-500">
            每月到达结算日（系统配置中设置，UTC）后，系统自动为每个代理生成上个月的对账单：包含上月及以前未结算的分成、尚未入账的退款扣回和调账。不需要确认时自动入账；需要确认时，请在这里确认后入账。违规停用的代理的对账单不入账。
          </p>
        </div>
        <button
          type="button"
          className={primaryBtn}
          disabled={busy}
          onClick={() => void act(async () => {
            const r = await adminApi<{ created: number }>("/partner-statements/run", { method: "POST" });
            setMessage(r.created > 0 ? `已生成 ${r.created} 张对账单` : "没有需要生成的对账单（未到结算日，或上月已结算）");
          })}
        >
          立即运行结算
        </button>
      </div>
      <div className="flex flex-wrap items-center gap-2">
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
        <input className={`${inputCls} w-32`} value={period} placeholder="账期 YYYY-MM" onChange={(e) => { setPage(1); setPeriod(e.target.value.trim()); }} />
        <select className={inputCls} value={status} onChange={(e) => { setPage(1); setStatus(e.target.value); }}>
          <option value="">全部状态</option>
          {Object.entries(STATEMENT_STATUS).map(([k, v]) => (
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
      {message && <p className="text-sm text-gray-600">{message}</p>}
      <Table
        head={["账期", "代理", "级别", "本期分成", "退款扣回", "调账", "本期结算", "状态", "生成时间", "入账时间", ""]}
        rows={items.map((s) => [
          s.period,
          s.partner_name,
          s.partner_level === 1 ? "一级" : "二级",
          usd(s.commission_total),
          usd(s.clawback_total),
          usd(s.adjustment_total),
          <b key="t">{usd(s.settle_amount)}</b>,
          <Badge key="s" meta={STATEMENT_STATUS[s.status]} />,
          time(s.created_at),
          time(s.posted_at),
          <span key="a" className="flex gap-3">
            <button type="button" className="text-sm text-blue-600 hover:underline" onClick={() => void open(s.public_id)}>
              详情
            </button>
            <button type="button" className="text-sm text-blue-600 hover:underline" onClick={() => void act(() => downloadStatementCSV(s.public_id))}>
              导出
            </button>
            {s.status === "pending_approval" && (
              <button type="button" className="text-sm text-emerald-600 hover:underline" disabled={busy} onClick={() => void approve(s.public_id)}>
                确认入账
              </button>
            )}
          </span>,
        ])}
      />
      <AdminPagination page={page} total={total} pageSize={pageSize} onPageChange={setPage} />
      {detail && (
        <Modal wide title={`${detail.statement.partner_name} · ${detail.statement.period}`} onClose={() => setDetail(null)}>
          <StatementView detail={detail} />
          <div className="mt-4 flex justify-end gap-2">
            <button type="button" className={ghostBtn} onClick={() => void act(() => downloadStatementCSV(detail.statement.public_id))}>
              导出 CSV
            </button>
            {detail.statement.status === "pending_approval" && (
              <button type="button" className={primaryBtn} disabled={busy} onClick={() => void approve(detail.statement.public_id)}>
                确认入账
              </button>
            )}
          </div>
        </Modal>
      )}
    </div>
  );
}
