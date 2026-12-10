"use client";

import { useEffect, useState } from "react";
import { Pencil, Plus, X } from "lucide-react";
import { adminApi } from "@/lib/api";

type SubscriptionPlan = {
  code: string;
  name: string;
  description: string;
  tier_rank: number;
  monthly_credits: number;
  monthly_price: number;
  annual_price: number | null;
  annual_saving_percent: number;
  is_enabled: boolean;
  sort_order: number;
  entitlements?: {
    max_resolution: string;
    watermark_required: boolean;
    commercial_use: boolean;
    max_concurrent_jobs: number;
    queue_priority: string;
    allowed_model_codes?: string[];
  };
};

type PlanForm = {
  code: string;
  name: string;
  description: string;
  tier_rank: number;
  monthly_credits: string;
  monthly_price: string;
  annual_price: string;
  is_enabled: boolean;
  sort_order: number;
  max_resolution: string;
  watermark_required: boolean;
  commercial_use: boolean;
  max_concurrent_jobs: string;
  queue_priority: string;
  allowed_model_codes: string;
};

const EMPTY: PlanForm = {
  code: "", name: "", description: "", tier_rank: 1, monthly_credits: "", monthly_price: "", annual_price: "",
  is_enabled: true, sort_order: 10, max_resolution: "720p", watermark_required: false, commercial_use: true,
  max_concurrent_jobs: "1", queue_priority: "normal", allowed_model_codes: "",
};

function money(amount: number, currency: string) {
  try {
    return new Intl.NumberFormat("zh-CN", { style: "currency", currency, maximumFractionDigits: currency === "JPY" ? 0 : 2 }).format(amount);
  } catch {
    return `${amount} ${currency}`;
  }
}

export default function SubscriptionPlansPage() {
  const [items, setItems] = useState<SubscriptionPlan[]>([]);
  const [currency, setCurrency] = useState("USD");
  const [editing, setEditing] = useState<SubscriptionPlan | null | undefined>(undefined);
  const [form, setForm] = useState<PlanForm>(EMPTY);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [message, setMessage] = useState("");
  const [formError, setFormError] = useState("");

  const load = async () => {
    setLoading(true);
    try {
      const result = await adminApi<{ items: SubscriptionPlan[]; currency: string }>("/subscription-plans");
      setItems(result.items || []);
      setCurrency(result.currency || "USD");
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "加载包月套餐失败");
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    void load();
  }, []);

  const openCreate = () => {
    setEditing(null);
    setForm({ ...EMPTY, sort_order: (items.at(-1)?.sort_order || 0) + 10 });
    setFormError("");
    setMessage("");
  };

  const openEdit = (plan: SubscriptionPlan) => {
    setEditing(plan);
    setForm({
      code: plan.code,
      name: plan.name,
      description: plan.description || "",
      tier_rank: plan.tier_rank,
      monthly_credits: String(plan.monthly_credits),
      monthly_price: String(plan.monthly_price),
      annual_price: plan.annual_price == null ? "" : String(plan.annual_price),
      is_enabled: plan.is_enabled,
      sort_order: plan.sort_order,
      max_resolution: plan.entitlements?.max_resolution || "720p",
      watermark_required: !!plan.entitlements?.watermark_required,
      commercial_use: plan.entitlements?.commercial_use !== false,
      max_concurrent_jobs: String(plan.entitlements?.max_concurrent_jobs || 1),
      queue_priority: plan.entitlements?.queue_priority || "normal",
      allowed_model_codes: (plan.entitlements?.allowed_model_codes || []).join(","),
    });
    setFormError("");
    setMessage("");
  };

  const credits = Number(form.monthly_credits);
  const monthly = Number(form.monthly_price);
  const annual = form.annual_price.trim() === "" ? null : Number(form.annual_price);
  const saving12 = annual != null && monthly > 0 && annual < monthly * 12 ? Math.round(((monthly * 12 - annual) / (monthly * 12)) * 100) : 0;
  const valid = form.code.trim() !== "" && form.name.trim() !== "" && credits > 0 && monthly > 0 && (annual == null || annual > 0);

  const save = async () => {
    if (saving || !valid) return;
    setSaving(true);
    setFormError("");
    try {
      await adminApi("/subscription-plans", {
        method: "POST",
        body: JSON.stringify({
          code: form.code.trim(),
          name: form.name.trim(),
          description: form.description.trim(),
          tier_rank: form.tier_rank,
          monthly_credits: credits,
          monthly_price: monthly,
          annual_price: annual,
          is_enabled: form.is_enabled,
          sort_order: form.sort_order,
          entitlements: {
            max_resolution: form.max_resolution,
            watermark_required: form.watermark_required,
            commercial_use: form.commercial_use,
            max_concurrent_jobs: Number(form.max_concurrent_jobs) || 1,
            queue_priority: form.queue_priority,
            allowed_model_codes: form.allowed_model_codes.split(",").map((item) => item.trim()).filter(Boolean),
          },
        }),
      });
      setEditing(undefined);
      await load();
      setMessage("包月套餐已保存。修改价格或每月算力只影响之后的购买，已购买的月份不变。");
    } catch (error) {
      setFormError(error instanceof Error ? error.message : "保存失败");
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 className="text-2xl font-bold text-gray-950">包月套餐</h1>
          <p className="mt-1 max-w-3xl text-sm text-gray-500">
            价格使用平台支付币种（当前为 {currency}），用户通过现有的在线支付购买，不会自动续费。年付一次购买 12 个月，算力按月发放；年付价格留空表示不提供年付。档位数字越大越高，用户只能升级到更高档位。
          </p>
        </div>
        <button type="button" onClick={openCreate} className="inline-flex h-10 items-center gap-2 rounded-xl bg-primary px-4 text-sm font-semibold text-dark">
          <Plus size={16} />
          新增套餐
        </button>
      </div>

      {message && <div className={`rounded-xl px-4 py-3 text-sm ${message.includes("失败") ? "bg-red-50 text-red-600" : "bg-emerald-50 text-emerald-700"}`}>{message}</div>}

      <div className="overflow-x-auto rounded-2xl border border-gray-200 bg-white shadow-sm">
        <table className="w-full min-w-[860px] text-sm">
          <thead className="bg-gray-50 text-gray-500">
            <tr>
              <th className="px-4 py-3 text-left">套餐</th>
              <th className="px-4 py-3 text-left">档位</th>
              <th className="px-4 py-3 text-left">每月算力</th>
              <th className="px-4 py-3 text-left">月付价格</th>
              <th className="px-4 py-3 text-left">年付价格</th>
              <th className="px-4 py-3 text-left">状态</th>
              <th className="px-4 py-3 text-right">操作</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-gray-100">
            {items.map((plan) => (
              <tr key={plan.code} className="hover:bg-gray-50/70">
                <td className="px-4 py-3">
                  <div className="font-medium text-gray-900">{plan.name}</div>
                  <div className="font-mono text-xs text-gray-400">{plan.code}</div>
                </td>
                <td className="px-4 py-3 text-gray-500">{plan.tier_rank}</td>
                <td className="px-4 py-3 font-semibold text-emerald-600">{plan.monthly_credits.toLocaleString()}</td>
                <td className="px-4 py-3">{money(plan.monthly_price, currency)}</td>
                <td className="px-4 py-3">
                  {plan.annual_price == null ? (
                    <span className="text-gray-400">不提供</span>
                  ) : (
                    <>
                      <div>{money(plan.annual_price, currency)}</div>
                      {plan.annual_saving_percent > 0 && <div className="text-xs text-emerald-600">比按月购买省 {plan.annual_saving_percent}%</div>}
                    </>
                  )}
                </td>
                <td className="px-4 py-3">
                  <span className={`rounded-full px-2 py-1 text-xs ${plan.is_enabled ? "bg-emerald-50 text-emerald-600" : "bg-gray-100 text-gray-400"}`}>{plan.is_enabled ? "上架" : "已下架"}</span>
                </td>
                <td className="px-4 py-3 text-right">
                  <button type="button" onClick={() => openEdit(plan)} className="inline-flex items-center gap-1 rounded-lg border border-gray-200 px-3 py-1.5 text-xs text-gray-600 hover:bg-gray-50">
                    <Pencil size={13} />
                    编辑
                  </button>
                </td>
              </tr>
            ))}
            {!loading && items.length === 0 && (
              <tr>
                <td colSpan={7} className="px-4 py-12 text-center text-gray-400">
                  暂无包月套餐，请点击右上角新增。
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

      {editing !== undefined && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/40 p-4" onClick={() => setEditing(undefined)}>
          <div className="max-h-[90vh] w-full max-w-xl overflow-y-auto rounded-2xl bg-white p-5 shadow-2xl" onClick={(event) => event.stopPropagation()}>
            <div className="mb-4 flex items-center justify-between">
              <div>
                <h2 className="font-semibold text-gray-950">{editing ? "编辑包月套餐" : "新增包月套餐"}</h2>
                <p className="mt-1 text-xs text-gray-400">下架后不能再被购买或升级；已购买的用户按原计划继续发放。</p>
              </div>
              <button type="button" onClick={() => setEditing(undefined)} className="rounded-lg bg-gray-100 p-2 text-gray-500">
                <X size={16} />
              </button>
            </div>
            <div className="grid gap-4 sm:grid-cols-2">
              <label>
                <span className="mb-1.5 block text-xs text-gray-500">套餐编码</span>
                <input value={form.code} disabled={!!editing} maxLength={64} onChange={(e) => setForm({ ...form, code: e.target.value })} placeholder="例如：standard" className="admin-input disabled:bg-gray-50" />
              </label>
              <label>
                <span className="mb-1.5 block text-xs text-gray-500">名称</span>
                <input value={form.name} maxLength={128} onChange={(e) => setForm({ ...form, name: e.target.value })} placeholder="例如：Standard" className="admin-input" />
              </label>
              <label className="sm:col-span-2">
                <span className="mb-1.5 block text-xs text-gray-500">说明（可选）</span>
                <input value={form.description} onChange={(e) => setForm({ ...form, description: e.target.value })} className="admin-input" />
              </label>
              <label>
                <span className="mb-1.5 block text-xs text-gray-500">档位（数字越大越高）</span>
                <input type="number" value={form.tier_rank} onChange={(e) => setForm({ ...form, tier_rank: Number(e.target.value) || 0 })} className="admin-input" />
              </label>
              <label>
                <span className="mb-1.5 block text-xs text-gray-500">每月发放算力</span>
                <input type="number" min="1" value={form.monthly_credits} onChange={(e) => setForm({ ...form, monthly_credits: e.target.value })} placeholder="例如：3000" className="admin-input" />
              </label>
              <label>
                <span className="mb-1.5 block text-xs text-gray-500">月付价格（{currency}）</span>
                <input type="number" min="0" step="0.01" value={form.monthly_price} onChange={(e) => setForm({ ...form, monthly_price: e.target.value })} className="admin-input" />
              </label>
              <label>
                <span className="mb-1.5 block text-xs text-gray-500">年付价格（{currency}，可留空）</span>
                <input type="number" min="0" step="0.01" value={form.annual_price} onChange={(e) => setForm({ ...form, annual_price: e.target.value })} placeholder="留空表示不提供年付" className="admin-input" />
                <span className="mt-1 block text-[10px] text-gray-400">{saving12 > 0 ? `比按月购买 12 个月省 ${saving12}%` : "一次购买 12 个月，算力按月发放"}</span>
              </label>
              <label>
                <span className="mb-1.5 block text-xs text-gray-500">排序</span>
                <input type="number" value={form.sort_order} onChange={(e) => setForm({ ...form, sort_order: Number(e.target.value) || 0 })} className="admin-input" />
              </label>
              <label>
                <span className="mb-1.5 block text-xs text-gray-500">最高分辨率</span>
                <select value={form.max_resolution} onChange={(e) => setForm({ ...form, max_resolution: e.target.value })} className="admin-input">
                  <option value="480p">480p</option>
                  <option value="720p">720p</option>
                  <option value="1080p">1080p</option>
                </select>
              </label>
              <label>
                <span className="mb-1.5 block text-xs text-gray-500">同时进行任务数</span>
                <input type="number" min="1" value={form.max_concurrent_jobs} onChange={(e) => setForm({ ...form, max_concurrent_jobs: e.target.value })} className="admin-input" />
              </label>
              <label>
                <span className="mb-1.5 block text-xs text-gray-500">排队优先级</span>
                <select value={form.queue_priority} onChange={(e) => setForm({ ...form, queue_priority: e.target.value })} className="admin-input">
                  <option value="normal">普通</option>
                  <option value="high">优先处理</option>
                </select>
              </label>
              <label className="sm:col-span-2">
                <span className="mb-1.5 block text-xs text-gray-500">可用型号（逗号分隔，留空表示全部）</span>
                <input value={form.allowed_model_codes} onChange={(e) => setForm({ ...form, allowed_model_codes: e.target.value })} placeholder="例如：video_sd2_0" className="admin-input" />
              </label>
              <label className="flex items-center gap-2 rounded-xl border border-gray-100 bg-gray-50 px-3 py-3 text-sm text-gray-700">
                <input type="checkbox" checked={form.watermark_required} onChange={(e) => setForm({ ...form, watermark_required: e.target.checked })} />
                作品需要水印
              </label>
              <label className="flex items-center gap-2 rounded-xl border border-gray-100 bg-gray-50 px-3 py-3 text-sm text-gray-700">
                <input type="checkbox" checked={form.commercial_use} onChange={(e) => setForm({ ...form, commercial_use: e.target.checked })} />
                允许商用
              </label>
              <label className="flex items-center gap-2 rounded-xl border border-gray-100 bg-gray-50 px-3 py-3 text-sm text-gray-700 sm:col-span-2">
                <input type="checkbox" checked={form.is_enabled} onChange={(e) => setForm({ ...form, is_enabled: e.target.checked })} />
                上架（在前台包月套餐页显示）
              </label>
            </div>
            {formError && (
              <div className="mt-4 rounded-xl bg-red-50 px-3 py-2 text-sm text-red-600" data-testid="plan-form-error">
                {formError}
              </div>
            )}
            <div className="mt-5 flex justify-end gap-3">
              <button type="button" onClick={() => setEditing(undefined)} className="h-10 rounded-xl border border-gray-200 px-4 text-sm text-gray-600">
                取消
              </button>
              <button type="button" disabled={saving || !valid} onClick={() => void save()} className="h-10 rounded-xl bg-primary px-5 text-sm font-semibold text-dark disabled:opacity-50">
                {saving ? "保存中..." : "保存"}
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
