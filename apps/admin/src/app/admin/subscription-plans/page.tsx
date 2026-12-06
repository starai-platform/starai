"use client";

import { useEffect, useState } from "react";
import { Pencil, Plus, X } from "lucide-react";
import { adminApi } from "@/lib/api";

type PlanPrice = { currency: "JPY" | "USD"; stripe_price_id: string; unit_amount: number; tax_behavior?: string };

type SubscriptionPlan = {
  code: string;
  name: string;
  description: string;
  tier_rank: number;
  interval: "month" | "year";
  monthly_credits: number;
  is_enabled: boolean;
  sort_order: number;
  prices: PlanPrice[];
};

type PlanForm = {
  code: string;
  name: string;
  description: string;
  tier_rank: number;
  interval: "month" | "year";
  monthly_credits: string;
  is_enabled: boolean;
  sort_order: number;
  price_jpy: string;
  price_usd: string;
};

const EMPTY: PlanForm = { code: "", name: "", description: "", tier_rank: 1, interval: "month", monthly_credits: "", is_enabled: true, sort_order: 10, price_jpy: "", price_usd: "" };

function priceOf(plan: SubscriptionPlan, currency: "JPY" | "USD") {
  return plan.prices.find((p) => p.currency === currency);
}

function formatAmount(price?: PlanPrice) {
  if (!price) return "—";
  const amount = price.currency === "JPY" ? `¥${price.unit_amount.toLocaleString()}` : `$${price.unit_amount.toFixed(2)}`;
  const tax = price.tax_behavior === "inclusive" ? "含税" : price.tax_behavior === "exclusive" ? "不含税" : "";
  return tax ? `${amount}（${tax}）` : amount;
}

export default function SubscriptionPlansPage() {
  const [items, setItems] = useState<SubscriptionPlan[]>([]);
  const [editing, setEditing] = useState<SubscriptionPlan | null | undefined>(undefined);
  const [form, setForm] = useState<PlanForm>(EMPTY);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [message, setMessage] = useState("");
  const [formError, setFormError] = useState("");

  const load = async () => {
    setLoading(true);
    try {
      const result = await adminApi<{ items: SubscriptionPlan[] }>("/subscription-plans");
      setItems(result.items || []);
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "加载订阅套餐失败");
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => { void load(); }, []);

  const openCreate = () => {
    setEditing(null);
    setForm({ ...EMPTY, sort_order: (items.at(-1)?.sort_order || 0) + 10 });
    setFormError("");
    setMessage("");
  };

  const openEdit = (plan: SubscriptionPlan) => {
    setEditing(plan);
    setForm({
      code: plan.code, name: plan.name, description: plan.description || "", tier_rank: plan.tier_rank, interval: plan.interval,
      monthly_credits: String(plan.monthly_credits), is_enabled: plan.is_enabled, sort_order: plan.sort_order,
      price_jpy: priceOf(plan, "JPY")?.stripe_price_id || "", price_usd: priceOf(plan, "USD")?.stripe_price_id || "",
    });
    setFormError("");
    setMessage("");
  };

  const credits = Number(form.monthly_credits);
  const valid = form.code.trim() !== "" && form.name.trim() !== "" && credits > 0 && (form.price_jpy.trim() !== "" || form.price_usd.trim() !== "");

  const save = async () => {
    if (saving || !valid) return;
    setSaving(true);
    setFormError("");
    try {
      await adminApi("/subscription-plans", {
        method: "POST",
        body: JSON.stringify({
          code: form.code.trim(), name: form.name.trim(), description: form.description.trim(), tier_rank: form.tier_rank,
          interval: form.interval, monthly_credits: credits, is_enabled: form.is_enabled, sort_order: form.sort_order,
          stripe_prices: { JPY: form.price_jpy.trim(), USD: form.price_usd.trim() },
        }),
      });
      setEditing(undefined);
      await load();
      setMessage("订阅套餐已保存。修改每月算力只影响之后的发放，已发放的算力不变。");
    } catch (error) {
      // Stripe price validation errors are shown in the form so they can be corrected.
      setFormError(error instanceof Error ? error.message : "保存失败");
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 className="text-2xl font-bold text-gray-950">订阅套餐</h1>
          <p className="mt-1 max-w-3xl text-sm text-gray-500">价格在 Stripe 后台创建（JPY 建议含税、USD 不含税），这里填写 Price ID；保存时会向 Stripe 校验币种、计费周期和循环计费类型，并读回金额。每月算力在这里配置，年付套餐按月发放。</p>
        </div>
        <button type="button" onClick={openCreate} className="inline-flex h-10 items-center gap-2 rounded-xl bg-primary px-4 text-sm font-semibold text-dark"><Plus size={16} />新增套餐</button>
      </div>

      {message && <div className={`rounded-xl px-4 py-3 text-sm ${message.includes("失败") ? "bg-red-50 text-red-600" : "bg-emerald-50 text-emerald-700"}`}>{message}</div>}

      <div className="overflow-x-auto rounded-2xl border border-gray-200 bg-white shadow-sm">
        <table className="w-full min-w-[860px] text-sm">
          <thead className="bg-gray-50 text-gray-500">
            <tr>
              <th className="px-4 py-3 text-left">套餐</th>
              <th className="px-4 py-3 text-left">周期</th>
              <th className="px-4 py-3 text-left">档位</th>
              <th className="px-4 py-3 text-left">每月算力</th>
              <th className="px-4 py-3 text-left">JPY</th>
              <th className="px-4 py-3 text-left">USD</th>
              <th className="px-4 py-3 text-left">状态</th>
              <th className="px-4 py-3 text-right">操作</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-gray-100">
            {items.map((plan) => (
              <tr key={plan.code} className="hover:bg-gray-50/70">
                <td className="px-4 py-3"><div className="font-medium text-gray-900">{plan.name}</div><div className="font-mono text-xs text-gray-400">{plan.code}</div></td>
                <td className="px-4 py-3">{plan.interval === "year" ? "年付" : "月付"}</td>
                <td className="px-4 py-3 text-gray-500">{plan.tier_rank}</td>
                <td className="px-4 py-3 font-semibold text-emerald-600">{plan.monthly_credits.toLocaleString()}</td>
                <td className="px-4 py-3"><div>{formatAmount(priceOf(plan, "JPY"))}</div><div className="font-mono text-[10px] text-gray-400">{priceOf(plan, "JPY")?.stripe_price_id || ""}</div></td>
                <td className="px-4 py-3"><div>{formatAmount(priceOf(plan, "USD"))}</div><div className="font-mono text-[10px] text-gray-400">{priceOf(plan, "USD")?.stripe_price_id || ""}</div></td>
                <td className="px-4 py-3"><span className={`rounded-full px-2 py-1 text-xs ${plan.is_enabled ? "bg-emerald-50 text-emerald-600" : "bg-gray-100 text-gray-400"}`}>{plan.is_enabled ? "上架" : "已下架"}</span></td>
                <td className="px-4 py-3 text-right"><button type="button" onClick={() => openEdit(plan)} className="inline-flex items-center gap-1 rounded-lg border border-gray-200 px-3 py-1.5 text-xs text-gray-600 hover:bg-gray-50"><Pencil size={13} />编辑</button></td>
              </tr>
            ))}
            {!loading && items.length === 0 && <tr><td colSpan={8} className="px-4 py-12 text-center text-gray-400">暂无订阅套餐，请点击右上角新增。</td></tr>}
            {loading && <tr><td colSpan={8} className="px-4 py-12 text-center text-gray-400">加载中...</td></tr>}
          </tbody>
        </table>
      </div>

      {editing !== undefined && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/40 p-4" onClick={() => setEditing(undefined)}>
          <div className="max-h-[90vh] w-full max-w-xl overflow-y-auto rounded-2xl bg-white p-5 shadow-2xl" onClick={(event) => event.stopPropagation()}>
            <div className="mb-4 flex items-center justify-between">
              <div><h2 className="font-semibold text-gray-950">{editing ? "编辑订阅套餐" : "新增订阅套餐"}</h2><p className="mt-1 text-xs text-gray-400">下架后不能再被新购买，已订阅用户照常续费。</p></div>
              <button type="button" onClick={() => setEditing(undefined)} className="rounded-lg bg-gray-100 p-2 text-gray-500"><X size={16} /></button>
            </div>
            <div className="grid gap-4 sm:grid-cols-2">
              <label><span className="mb-1.5 block text-xs text-gray-500">套餐编码</span><input value={form.code} disabled={!!editing} maxLength={64} onChange={(e) => setForm({ ...form, code: e.target.value })} placeholder="例如：standard-month" className="admin-input disabled:bg-gray-50" /></label>
              <label><span className="mb-1.5 block text-xs text-gray-500">名称</span><input value={form.name} maxLength={128} onChange={(e) => setForm({ ...form, name: e.target.value })} placeholder="例如：Standard" className="admin-input" /></label>
              <label className="sm:col-span-2"><span className="mb-1.5 block text-xs text-gray-500">说明（可选）</span><input value={form.description} onChange={(e) => setForm({ ...form, description: e.target.value })} className="admin-input" /></label>
              <label><span className="mb-1.5 block text-xs text-gray-500">计费周期</span><select value={form.interval} disabled={!!editing} onChange={(e) => setForm({ ...form, interval: e.target.value as "month" | "year" })} className="admin-input disabled:bg-gray-50"><option value="month">月付</option><option value="year">年付</option></select></label>
              <label><span className="mb-1.5 block text-xs text-gray-500">档位（数字越大越高，用于区分升级和降级）</span><input type="number" value={form.tier_rank} onChange={(e) => setForm({ ...form, tier_rank: Number(e.target.value) || 0 })} className="admin-input" /></label>
              <label><span className="mb-1.5 block text-xs text-gray-500">每月发放算力</span><input type="number" min="1" value={form.monthly_credits} onChange={(e) => setForm({ ...form, monthly_credits: e.target.value })} placeholder="例如：3000" className="admin-input" /><span className="mt-1 block text-[10px] text-gray-400">年付套餐每月发放一次，共 12 次。修改只影响之后的发放。</span></label>
              <label><span className="mb-1.5 block text-xs text-gray-500">排序</span><input type="number" value={form.sort_order} onChange={(e) => setForm({ ...form, sort_order: Number(e.target.value) || 0 })} className="admin-input" /></label>
              <label><span className="mb-1.5 block text-xs text-gray-500">JPY Stripe Price ID</span><input value={form.price_jpy} onChange={(e) => setForm({ ...form, price_jpy: e.target.value })} placeholder="price_..." className="admin-input font-mono" /></label>
              <label><span className="mb-1.5 block text-xs text-gray-500">USD Stripe Price ID</span><input value={form.price_usd} onChange={(e) => setForm({ ...form, price_usd: e.target.value })} placeholder="price_..." className="admin-input font-mono" /></label>
              <label className="sm:col-span-2 flex items-center gap-2 rounded-xl border border-gray-100 bg-gray-50 px-3 py-3 text-sm text-gray-700"><input type="checkbox" checked={form.is_enabled} onChange={(e) => setForm({ ...form, is_enabled: e.target.checked })} />上架（在前台订阅套餐页显示）</label>
            </div>
            {formError && <div className="mt-4 rounded-xl bg-red-50 px-3 py-2 text-sm text-red-600" data-testid="plan-form-error">{formError}</div>}
            <div className="mt-5 flex justify-end gap-3">
              <button type="button" onClick={() => setEditing(undefined)} className="h-10 rounded-xl border border-gray-200 px-4 text-sm text-gray-600">取消</button>
              <button type="button" disabled={saving || !valid} onClick={() => void save()} className="h-10 rounded-xl bg-primary px-5 text-sm font-semibold text-dark disabled:opacity-50">{saving ? "校验并保存中..." : "保存"}</button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
