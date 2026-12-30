"use client";

import { useCallback, useEffect, useState } from "react";
import Link from "next/link";
import { useParams } from "next/navigation";
import { adminApi } from "@/lib/api";
import { AdminPagination } from "@/components/AdminPagination";
import { Modal, PartnerStatus, Table, ghostBtn, inputCls, primaryBtn, time, usd, type AdminPartner, type PartnerCode } from "@/components/partner/shared";

type Detail = {
  partner: AdminPartner;
  codes: PartnerCode[];
  subs: AdminPartner[];
  balance: { balance: number; unsettled: number; frozen: boolean; total: number; transactions: { amount: number; balance_after: number; remark: string; created_at: string }[] };
};

type AttributedUser = { user: string; user_public_id?: string; registered_at: string; code: string; partner_name: string; paid: boolean; paid_total: number; source: string; flagged?: boolean; signup_ip?: string };

type StatsRow = { key: string; label: string; registrations: number; paying_users: number; paid_amount: number; commission: number; my_commission?: number };

export default function PartnerDetailPage() {
  const params = useParams<{ id: string }>();
  const id = decodeURIComponent(String(params?.id || ""));
  const [detail, setDetail] = useState<Detail | null>(null);
  const [stats, setStats] = useState<{ totals: StatsRow; partners?: StatsRow[] } | null>(null);
  const [message, setMessage] = useState("");
  const [dialog, setDialog] = useState<"" | "rate" | "stop" | "adjust">("");

  const load = useCallback(async () => {
    try {
      setDetail(await adminApi<Detail>(`/partners/${encodeURIComponent(id)}`));
      const to = new Date();
      const from = new Date(to.getTime() - 29 * 86400000);
      setStats(await adminApi(`/partners/${encodeURIComponent(id)}/stats?from=${from.toISOString().slice(0, 10)}&to=${to.toISOString().slice(0, 10)}&granularity=month`));
      setMessage("");
    } catch (err) {
      setMessage(err instanceof Error ? err.message : "加载失败");
    }
  }, [id]);

  useEffect(() => {
    void load();
  }, [load]);

  if (!detail) return <div className="text-sm text-gray-500">{message || "加载中..."}</div>;
  const p = detail.partner;
  const active = p.status === "active";

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <Link href="/admin/partners" className="text-sm text-gray-500 hover:underline">
            ← 代理列表
          </Link>
          <h1 className="mt-1 flex items-center gap-3 text-2xl font-bold text-gray-950">
            {p.name} <PartnerStatus p={p} />
          </h1>
          <p className="mt-1 text-sm text-gray-500">
            {p.level === 1 ? "一级代理" : `二级代理 · 所属 ${p.parent_name || "-"}`} · 比例 {p.rate_percent}% · 账号 {p.user_label || "未绑定"}
            {p.user_public_id ? `（${p.user_public_id}）` : ""} · 开通 {time(p.created_at)}
            {p.stopped_at ? ` · 停用 ${time(p.stopped_at)}` : ""}
          </p>
        </div>
        <div className="flex flex-wrap gap-2">
          <Link href={`/admin/partner-commissions?partner=${encodeURIComponent(p.public_id)}&partner_name=${encodeURIComponent(p.name)}`} className={ghostBtn}>
            分成明细
          </Link>
          <Link href={`/admin/partner-statements?partner=${encodeURIComponent(p.public_id)}&partner_name=${encodeURIComponent(p.name)}`} className={ghostBtn}>
            对账单
          </Link>
          {active && (
            <button type="button" className={ghostBtn} onClick={() => setDialog("rate")}>
              改比例
            </button>
          )}
          <button type="button" className={ghostBtn} onClick={() => setDialog("adjust")}>
            手工调账
          </button>
          {active && (
            <button type="button" className="rounded-xl border border-red-200 px-3 py-1.5 text-sm text-red-600 hover:bg-red-50" onClick={() => setDialog("stop")}>
              停用
            </button>
          )}
        </div>
      </div>
      {message && <p className="text-sm text-red-500">{message}</p>}

      <div className="grid gap-3 md:grid-cols-4">
        {[
          ["佣金余额", usd(detail.balance.balance) + (detail.balance.frozen ? "（已冻结）" : "")],
          ["未结算", usd(detail.balance.unsettled)],
          ["近 30 天注册", String(stats?.totals.registrations ?? "-")],
          ["近 30 天分成", usd(stats?.totals.commission)],
        ].map(([label, value]) => (
          <div key={label} className="rounded-2xl border border-gray-200 bg-white p-4">
            <div className="text-xs text-gray-500">{label}</div>
            <div className="mt-1 text-xl font-semibold text-gray-950">{value}</div>
          </div>
        ))}
      </div>

      {p.level === 1 && stats?.partners && (
        <section className="space-y-2">
          <h2 className="font-semibold text-gray-900">近 30 天按代理</h2>
          <Table
            head={["名称", "注册数", "付费人数", "付费金额", "该代理分成", "一级代理从中分成"]}
            rows={stats.partners.map((r) => [r.label, r.registrations, r.paying_users, usd(r.paid_amount), usd(r.commission), r.my_commission === undefined ? "-" : usd(r.my_commission)])}
          />
        </section>
      )}

      <section className="space-y-2">
        <h2 className="font-semibold text-gray-900">推广码</h2>
        <Table head={["推广码", "渠道标签", "状态", "创建时间"]} rows={detail.codes.map((c) => [<span key="c" className="font-mono">{c.code}</span>, c.label || "-", c.status === "active" ? "启用" : "已停用", time(c.created_at)])} />
      </section>

      {p.level === 1 && (
        <section className="space-y-2">
          <h2 className="font-semibold text-gray-900">二级代理</h2>
          <Table
            head={["名称", "比例", "绑定账号", "状态", "开通时间", ""]}
            rows={detail.subs.map((s) => [
              s.name,
              `${s.rate_percent}%`,
              s.user_label || <span key="u" className="text-amber-600">未绑定</span>,
              <PartnerStatus key="s" p={s} />,
              time(s.created_at),
              <Link key="d" href={`/admin/partners/${encodeURIComponent(s.public_id)}`} className="text-sm text-blue-600 hover:underline">
                详情
              </Link>,
            ])}
          />
        </section>
      )}

      <AttributedUsers id={p.public_id} />

      <section className="space-y-2">
        <h2 className="font-semibold text-gray-900">余额流水（最近 20 条）</h2>
        <Table head={["时间", "金额", "变动后余额", "说明"]} rows={detail.balance.transactions.map((t) => [time(t.created_at), usd(t.amount), usd(t.balance_after), t.remark])} />
      </section>

      {dialog === "rate" && <RateDialog partner={p} onClose={() => setDialog("")} onDone={() => { setDialog(""); void load(); }} />}
      {dialog === "stop" && <StopDialog partner={p} onClose={() => setDialog("")} onDone={() => { setDialog(""); void load(); }} />}
      {dialog === "adjust" && <AdjustDialog partner={p} onClose={() => setDialog("")} onDone={() => { setDialog(""); void load(); }} />}
    </div>
  );
}

function AttributedUsers({ id }: { id: string }) {
  const [items, setItems] = useState<AttributedUser[]>([]);
  const [total, setTotal] = useState(0);
  const [page, setPage] = useState(1);
  const [flagged, setFlagged] = useState(false);
  useEffect(() => {
    adminApi<{ items: AttributedUser[]; total: number }>(`/partners/${encodeURIComponent(id)}/users?page=${page}&page_size=20${flagged ? "&flagged=1" : ""}`)
      .then((r) => {
        setItems(r.items || []);
        setTotal(r.total || 0);
      })
      .catch(() => setItems([]));
  }, [id, page, flagged]);
  return (
    <section className="space-y-2">
      <div className="flex items-center justify-between">
        <h2 className="font-semibold text-gray-900">归属用户</h2>
        <label className="flex items-center gap-2 text-sm text-gray-600">
          <input type="checkbox" checked={flagged} onChange={(e) => { setPage(1); setFlagged(e.target.checked); }} />
          只看异常（同一推广码 24 小时内同一 IP 注册超过 3 个）
        </label>
      </div>
      <Table
        head={["用户", "用户 ID", "注册时间", "推广码", "所属代理", "来源", "注册 IP", "累计付费", "异常"]}
        rows={items.map((u) => [
          u.user,
          <span key="i" className="font-mono text-xs">{u.user_public_id}</span>,
          time(u.registered_at),
          <span key="c" className="font-mono">{u.code}</span>,
          u.partner_name,
          u.source === "backfill" ? "补填" : "注册",
          u.signup_ip || "-",
          usd(u.paid_total),
          u.flagged ? <span key="f" className="rounded-full bg-red-50 px-2 py-1 text-xs text-red-600">异常</span> : "-",
        ])}
      />
      <AdminPagination page={page} total={total} pageSize={20} onPageChange={setPage} />
    </section>
  );
}

function useSubmit(onDone: () => void) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const submit = async (fn: () => Promise<unknown>) => {
    setBusy(true);
    setError("");
    try {
      await fn();
      onDone();
    } catch (err) {
      setError(err instanceof Error ? err.message : "操作失败");
    } finally {
      setBusy(false);
    }
  };
  return { busy, error, submit };
}

function RateDialog({ partner, onClose, onDone }: { partner: AdminPartner; onClose: () => void; onDone: () => void }) {
  const [rate, setRate] = useState(String(partner.rate_percent));
  const { busy, error, submit } = useSubmit(onDone);
  return (
    <Modal title={`修改 ${partner.name} 的比例`} onClose={onClose}>
      <form className="space-y-3 text-sm" onSubmit={(e) => { e.preventDefault(); void submit(() => adminApi(`/partners/${encodeURIComponent(partner.public_id)}/rate`, { method: "PATCH", body: JSON.stringify({ rate_percent: Number(rate) }) })); }}>
        <input className={`${inputCls} w-32`} value={rate} inputMode="decimal" onChange={(e) => setRate(e.target.value.replace(/[^0-9.]/g, ""))} /> %
        <p className="text-xs text-gray-500">只影响之后的订单。{partner.level === 1 ? "调低后，比例高于新比例的二级代理会自动降到新比例，并通知该一级代理。" : "不能超过所属一级代理的比例。"}</p>
        {error && <p className="text-red-500">{error}</p>}
        <div className="flex justify-end gap-2">
          <button type="button" className={ghostBtn} onClick={onClose}>取消</button>
          <button type="submit" className={primaryBtn} disabled={busy}>保存</button>
        </div>
      </form>
    </Modal>
  );
}

function StopDialog({ partner, onClose, onDone }: { partner: AdminPartner; onClose: () => void; onDone: () => void }) {
  const [type, setType] = useState("normal");
  const { busy, error, submit } = useSubmit(onDone);
  return (
    <Modal title={`停用 ${partner.name}`} onClose={onClose}>
      <form className="space-y-3 text-sm" onSubmit={(e) => { e.preventDefault(); if (window.confirm("停用后不能恢复，确定停用吗？")) void submit(() => adminApi(`/partners/${encodeURIComponent(partner.public_id)}/stop`, { method: "POST", body: JSON.stringify({ stop_type: type }) })); }}>
        <label className="flex items-start gap-2">
          <input type="radio" checked={type === "normal"} onChange={() => setType("normal")} className="mt-1" />
          <span>
            <b>正常停用</b>（合作结束）：推广码失效，不再有新用户归属；已归属用户之后的付款继续分成，未结算的分成正常结算。
          </span>
        </label>
        <label className="flex items-start gap-2">
          <input type="radio" checked={type === "violation"} onChange={() => setType("violation")} className="mt-1" />
          <span>
            <b>违规停用</b>（刷单、作弊）：推广码失效，停止所有分成，取消未结算的分成，余额冻结，之后的对账单不入账。
          </span>
        </label>
        {partner.level === 1 && <p className="text-xs text-amber-600">名下的二级代理会按同一类型一并停用。</p>}
        {error && <p className="text-red-500">{error}</p>}
        <div className="flex justify-end gap-2">
          <button type="button" className={ghostBtn} onClick={onClose}>取消</button>
          <button type="submit" className="rounded-xl bg-red-600 px-4 py-2 text-sm font-medium text-white disabled:opacity-50" disabled={busy}>停用</button>
        </div>
      </form>
    </Modal>
  );
}

function AdjustDialog({ partner, onClose, onDone }: { partner: AdminPartner; onClose: () => void; onDone: () => void }) {
  const [amount, setAmount] = useState("");
  const [reason, setReason] = useState("");
  const { busy, error, submit } = useSubmit(onDone);
  return (
    <Modal title={`给 ${partner.name} 调账`} onClose={onClose}>
      <form className="space-y-3 text-sm" onSubmit={(e) => { e.preventDefault(); void submit(() => adminApi(`/partners/${encodeURIComponent(partner.public_id)}/adjustments`, { method: "POST", body: JSON.stringify({ amount: Number(amount), reason }) })); }}>
        <label className="block">
          <span className="mb-1 block text-gray-600">金额（USD，负数为扣减）</span>
          <input className={`${inputCls} w-40`} value={amount} required inputMode="decimal" onChange={(e) => setAmount(e.target.value.replace(/[^0-9.-]/g, ""))} />
        </label>
        <label className="block">
          <span className="mb-1 block text-gray-600">原因（必填，代理可在对账单中看到）</span>
          <input className={`${inputCls} w-full`} value={reason} required onChange={(e) => setReason(e.target.value)} />
        </label>
        <p className="text-xs text-gray-500">调账计入下一期对账单，入账后才会改变佣金余额。</p>
        {error && <p className="text-red-500">{error}</p>}
        <div className="flex justify-end gap-2">
          <button type="button" className={ghostBtn} onClick={onClose}>取消</button>
          <button type="submit" className={primaryBtn} disabled={busy}>提交</button>
        </div>
      </form>
    </Modal>
  );
}
