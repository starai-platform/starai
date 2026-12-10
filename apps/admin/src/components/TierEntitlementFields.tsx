"use client";

import { useEffect, useState } from "react";
import { adminApi } from "@/lib/api";

export type TierForm = {
  max_resolution: string;
  watermark_required: boolean;
  commercial_use: boolean;
  max_concurrent_jobs: string;
  queue_priority: string;
  allowed_model_codes: string;
};

const DEFAULT_FREE: TierForm = {
  max_resolution: "720p",
  watermark_required: true,
  commercial_use: false,
  max_concurrent_jobs: "1",
  queue_priority: "normal",
  allowed_model_codes: "",
};

const DEFAULT_RECHARGE: TierForm = {
  ...DEFAULT_FREE,
  watermark_required: false,
  commercial_use: true,
};

function asForm(value: unknown, fallback: TierForm): TierForm {
  if (!value || typeof value !== "object") return fallback;
  const raw = value as Record<string, unknown>;
  const codes = Array.isArray(raw.allowed_model_codes) ? raw.allowed_model_codes.map(String) : [];
  return {
    max_resolution: typeof raw.max_resolution === "string" ? raw.max_resolution : fallback.max_resolution,
    watermark_required: raw.watermark_required === true,
    commercial_use: raw.commercial_use === true,
    max_concurrent_jobs: String(Number(raw.max_concurrent_jobs) || fallback.max_concurrent_jobs),
    queue_priority: raw.queue_priority === "high" ? "high" : "normal",
    allowed_model_codes: codes.join(","),
  };
}

function toPayload(form: TierForm) {
  const jobs = Number(form.max_concurrent_jobs);
  if (!Number.isInteger(jobs) || jobs < 1) {
    throw new Error("同时进行任务数必须是大于 0 的整数");
  }
  return {
    max_resolution: form.max_resolution,
    watermark_required: form.watermark_required,
    commercial_use: form.commercial_use,
    max_concurrent_jobs: jobs,
    queue_priority: form.queue_priority,
    allowed_model_codes: form.allowed_model_codes.split(",").map((item) => item.trim()).filter(Boolean),
  };
}

function Fields({ title, form, onChange }: { title: string; form: TierForm; onChange: (next: TierForm) => void }) {
  return (
    <div className="rounded-2xl border border-gray-100 bg-gray-50 p-4">
      <div className="mb-3 text-sm font-semibold text-gray-900">{title}</div>
      <div className="grid gap-3 sm:grid-cols-2">
        <label className="text-xs text-gray-500">
          最高分辨率
          <select value={form.max_resolution} onChange={(e) => onChange({ ...form, max_resolution: e.target.value })} className="admin-input mt-1">
            <option value="480p">480p</option>
            <option value="720p">720p</option>
            <option value="1080p">1080p</option>
          </select>
        </label>
        <label className="text-xs text-gray-500">
          同时进行任务数
          <input type="number" min="1" value={form.max_concurrent_jobs} onChange={(e) => onChange({ ...form, max_concurrent_jobs: e.target.value })} className="admin-input mt-1" />
        </label>
        <label className="text-xs text-gray-500">
          排队优先级
          <select value={form.queue_priority} onChange={(e) => onChange({ ...form, queue_priority: e.target.value })} className="admin-input mt-1">
            <option value="normal">普通</option>
            <option value="high">优先处理</option>
          </select>
        </label>
        <label className="text-xs text-gray-500 sm:col-span-2">
          可用型号（逗号分隔，留空表示全部）
          <input value={form.allowed_model_codes} onChange={(e) => onChange({ ...form, allowed_model_codes: e.target.value })} placeholder="例如：video_sd2_0" className="admin-input mt-1" />
        </label>
        <label className="flex items-center gap-2 text-sm text-gray-700">
          <input type="checkbox" checked={form.watermark_required} onChange={(e) => onChange({ ...form, watermark_required: e.target.checked })} />
          作品需要水印
        </label>
        <label className="flex items-center gap-2 text-sm text-gray-700">
          <input type="checkbox" checked={form.commercial_use} onChange={(e) => onChange({ ...form, commercial_use: e.target.checked })} />
          允许商用
        </label>
      </div>
    </div>
  );
}

export function TierEntitlementConfig({
  enabled,
  free,
  recharge,
}: {
  enabled: boolean;
  free: unknown;
  recharge: unknown;
}) {
  const [flag, setFlag] = useState(enabled);
  const [freeForm, setFreeForm] = useState(() => asForm(free, DEFAULT_FREE));
  const [rechargeForm, setRechargeForm] = useState(() => asForm(recharge, DEFAULT_RECHARGE));
  const [saving, setSaving] = useState(false);
  const [message, setMessage] = useState("");
  const [error, setError] = useState("");

  useEffect(() => {
    setFlag(enabled);
    setFreeForm(asForm(free, DEFAULT_FREE));
    setRechargeForm(asForm(recharge, DEFAULT_RECHARGE));
  }, [enabled, free, recharge]);

  const save = async () => {
    setSaving(true);
    setError("");
    setMessage("");
    try {
      await adminApi("/system-configs", {
        method: "PATCH",
        body: JSON.stringify({
          tier_entitlements_enabled: flag,
          tier_entitlements_free: toPayload(freeForm),
          tier_entitlements_recharge: toPayload(rechargeForm),
        }),
      });
      setMessage("免费档和充值用户档已保存，新提交的任务会按新配置解析。");
    } catch (err) {
      setError(err instanceof Error ? err.message : "保存失败");
    } finally {
      setSaving(false);
    }
  };

  return (
    <section className="mb-6 rounded-2xl border border-gray-200 bg-white p-5 shadow-sm" data-testid="tier-config">
      <div className="mb-4 flex flex-wrap items-start justify-between gap-3">
        <div>
          <h2 className="text-lg font-semibold text-gray-950">档位权益</h2>
          <p className="mt-1 text-xs text-gray-400">免费档和充值用户档存在系统配置里。包月套餐的权益在「包月套餐」页单独配置。</p>
        </div>
        <label className="flex items-center gap-2 text-sm text-gray-700">
          <input type="checkbox" checked={flag} onChange={(e) => setFlag(e.target.checked)} />
          启用档位权益
        </label>
      </div>
      <div className="grid gap-4 lg:grid-cols-2">
        <Fields title="免费档" form={freeForm} onChange={setFreeForm} />
        <Fields title="充值用户档" form={rechargeForm} onChange={setRechargeForm} />
      </div>
      {error ? <div className="mt-3 rounded-xl bg-red-50 px-3 py-2 text-sm text-red-600">{error}</div> : null}
      {message ? <div className="mt-3 rounded-xl bg-emerald-50 px-3 py-2 text-sm text-emerald-700">{message}</div> : null}
      <div className="mt-4 flex justify-end">
        <button type="button" disabled={saving} onClick={() => void save()} className="h-10 rounded-xl bg-primary px-5 text-sm font-semibold text-dark disabled:opacity-50">
          {saving ? "保存中..." : "保存档位配置"}
        </button>
      </div>
    </section>
  );
}
