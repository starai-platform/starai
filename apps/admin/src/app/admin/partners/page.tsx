"use client";

import { useCallback, useEffect, useState } from "react";
import Link from "next/link";
import { Search } from "lucide-react";
import { adminApi } from "@/lib/api";
import { AdminPagination } from "@/components/AdminPagination";
import { Modal, PartnerStatus, Table, ghostBtn, inputCls, primaryBtn, time, usd, type AdminPartner } from "@/components/partner/shared";

export default function PartnersPage() {
  const [items, setItems] = useState<AdminPartner[]>([]);
  const [total, setTotal] = useState(0);
  const [page, setPage] = useState(1);
  const [level, setLevel] = useState("");
  const [status, setStatus] = useState("");
  const [query, setQuery] = useState("");
  const [search, setSearch] = useState("");
  const [ready, setReady] = useState(false);
  const [message, setMessage] = useState("");
  const [creating, setCreating] = useState(false);
  const pageSize = 20;

  useEffect(() => {
    const q = new URLSearchParams(window.location.search);
    const s = q.get("search") || "";
    const lv = q.get("level") || "";
    const st = q.get("status") || "";
    const pg = Number(q.get("page") || "1");
    setQuery(s);
    setSearch(s);
    setLevel(lv === "1" || lv === "2" ? lv : "");
    setStatus(st === "active" || st === "stopped" ? st : "");
    if (Number.isFinite(pg) && pg > 1) setPage(pg);
    setReady(true);
  }, []);

  const syncUrl = useCallback((next: { page: number; level: string; status: string; search: string }) => {
    const u = new URL(window.location.href);
    const params = u.searchParams;
    if (next.search) params.set("search", next.search);
    else params.delete("search");
    if (next.level) params.set("level", next.level);
    else params.delete("level");
    if (next.status) params.set("status", next.status);
    else params.delete("status");
    if (next.page > 1) params.set("page", String(next.page));
    else params.delete("page");
    const qs = params.toString();
    window.history.replaceState(null, "", u.pathname + (qs ? `?${qs}` : ""));
  }, []);

  const load = useCallback(async () => {
    if (!ready) return;
    try {
      const params = new URLSearchParams({ page: String(page), page_size: String(pageSize) });
      if (level) params.set("level", level);
      if (status) params.set("status", status);
      if (search) params.set("search", search);
      const r = await adminApi<{ items: AdminPartner[]; total: number }>(`/partners?${params}`);
      setItems(r.items || []);
      setTotal(r.total || 0);
      setMessage("");
    } catch (err) {
      setMessage(err instanceof Error ? err.message : "加载失败");
    }
  }, [ready, page, level, status, search]);

  useEffect(() => {
    void load();
  }, [load]);

  useEffect(() => {
    if (!ready) return;
    syncUrl({ page, level, status, search });
  }, [ready, page, level, status, search, syncUrl]);

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 className="text-2xl font-bold text-gray-950">代理列表</h1>
          <p className="mt-1 max-w-3xl text-sm text-gray-500">
            一级代理由管理员在已有用户账号上开通；二级代理由一级代理在推广中心创建。用户注册时按推广码永久归属代理，分成终身有效。累计数据为开通以来的合计（付费金额已扣除登记的退款）。
          </p>
        </div>
        <button type="button" className={primaryBtn} onClick={() => setCreating(true)}>
          开通一级代理
        </button>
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
          <input value={query} onChange={(e) => setQuery(e.target.value)} placeholder="名称 / 用户 ID / 邮箱 / 推广码" className="w-56 text-sm outline-none" />
        </form>
        <select className={inputCls} value={level} onChange={(e) => { setPage(1); setLevel(e.target.value); }}>
          <option value="">全部级别</option>
          <option value="1">一级代理</option>
          <option value="2">二级代理</option>
        </select>
        <select className={inputCls} value={status} onChange={(e) => { setPage(1); setStatus(e.target.value); }}>
          <option value="">全部状态</option>
          <option value="active">启用</option>
          <option value="stopped">已停用</option>
        </select>
      </div>
      {message && <p className="text-sm text-red-500">{message}</p>}
      <Table
        head={["名称", "级别", "所属一级", "绑定账号", "比例", "推广码", "二级代理", "注册用户", "累计付费", "累计分成", "佣金余额", "异常归属", "状态", "开通时间", ""]}
        rows={items.map((p) => [
          p.name,
          p.level === 1 ? "一级" : "二级",
          p.parent_name || "-",
          p.user_label || <span key="u" className="text-amber-600">未绑定</span>,
          `${p.rate_percent}%`,
          p.codes ?? 0,
          p.level === 1 ? p.subs ?? 0 : "-",
          p.registrations ?? 0,
          usd(p.paid_amount),
          usd(p.commission_total),
          usd(p.balance),
          p.flagged ? <span key="f" className="text-red-600">{p.flagged}</span> : 0,
          <PartnerStatus key="s" p={p} />,
          time(p.created_at),
          <Link key="d" href={`/admin/partners/${encodeURIComponent(p.public_id)}`} className="text-sm text-blue-600 hover:underline">
            详情
          </Link>,
        ])}
      />
      <AdminPagination page={page} total={total} pageSize={pageSize} onPageChange={setPage} />
      {creating && <CreateDialog onClose={() => setCreating(false)} onCreated={() => { setCreating(false); void load(); }} />}
    </div>
  );
}

function CreateDialog({ onClose, onCreated }: { onClose: () => void; onCreated: () => void }) {
  const [account, setAccount] = useState("");
  const [name, setName] = useState("");
  const [rate, setRate] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    adminApi<{ default_rate_percent: number }>("/partner-settings")
      .then((s) => setRate(String(s.default_rate_percent)))
      .catch(() => setRate("30"));
  }, []);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      await adminApi("/partners", { method: "POST", body: JSON.stringify({ account, name, rate_percent: Number(rate) }) });
      onCreated();
    } catch (err) {
      setError(err instanceof Error ? err.message : "开通失败");
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal title="开通一级代理" onClose={onClose}>
      <form onSubmit={submit} className="space-y-4 text-sm">
        <label className="block">
          <span className="mb-1 block text-gray-600">用户账号（用户 ID 或注册邮箱）</span>
          <input className={`${inputCls} w-full`} value={account} required onChange={(e) => setAccount(e.target.value)} placeholder="usr_xxx 或 name@example.com" />
        </label>
        <label className="block">
          <span className="mb-1 block text-gray-600">代理名称</span>
          <input className={`${inputCls} w-full`} value={name} required maxLength={64} onChange={(e) => setName(e.target.value)} />
        </label>
        <label className="block">
          <span className="mb-1 block text-gray-600">分成比例（%，按用户实付金额计算）</span>
          <input className={`${inputCls} w-32`} value={rate} required inputMode="decimal" onChange={(e) => setRate(e.target.value.replace(/[^0-9.]/g, ""))} />
          <span className="ml-2 text-xs text-gray-400">已预填默认比例，可修改；之后修改默认比例不影响已开通的代理。</span>
        </label>
        <p className="text-xs text-gray-400">一个账号一生只能绑定一次代理身份，停用后也不能再开通。</p>
        {error && <p className="text-red-500">{error}</p>}
        <div className="flex justify-end gap-2">
          <button type="button" className={ghostBtn} onClick={onClose}>
            取消
          </button>
          <button type="submit" className={primaryBtn} disabled={busy}>
            开通
          </button>
        </div>
      </form>
    </Modal>
  );
}
