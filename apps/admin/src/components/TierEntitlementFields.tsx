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

const RESOLUTIONS = ["480p", "720p", "1080p"] as const;
const PRIORITIES = [
  { value: "normal", label: "普通排队" },
  { value: "high", label: "优先处理" },
] as const;

function asForm(value: unknown, fallback: TierForm): TierForm {
  let raw: Record<string, unknown> | null = null;
  if (typeof value === "string") {
    try {
      const parsed = JSON.parse(value);
      if (parsed && typeof parsed === "object") raw = parsed as Record<string, unknown>;
    } catch {
      return fallback;
    }
  } else if (value && typeof value === "object") {
    raw = value as Record<string, unknown>;
  }
  if (!raw) return fallback;

  const codes = Array.isArray(raw.allowed_model_codes) ? raw.allowed_model_codes.map(String) : [];
  const jobs = Number(raw.max_concurrent_jobs);
  return {
    max_resolution: typeof raw.max_resolution === "string" && RESOLUTIONS.includes(raw.max_resolution as (typeof RESOLUTIONS)[number])
      ? raw.max_resolution
      : fallback.max_resolution,
    watermark_required: raw.watermark_required === true || raw.watermark === true,
    commercial_use: raw.commercial_use === true,
    max_concurrent_jobs: Number.isFinite(jobs) && jobs >= 1 ? String(Math.trunc(jobs)) : fallback.max_concurrent_jobs,
    queue_priority: raw.queue_priority === "high" ? "high" : "normal",
    allowed_model_codes: codes.join(", "),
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

function summaryChips(form: TierForm) {
  return [
    form.max_resolution,
    `同时 ${form.max_concurrent_jobs || "—"} 个`,
    form.queue_priority === "high" ? "优先处理" : "普通排队",
    form.watermark_required ? "含水印" : "无水印",
    form.commercial_use ? "可商用" : "仅限个人",
    form.allowed_model_codes.trim() ? "限定型号" : "全部型号",
  ];
}

function Segmented({
  value,
  options,
  onChange,
}: {
  value: string;
  options: ReadonlyArray<{ value: string; label: string }>;
  onChange: (value: string) => void;
}) {
  return (
    <div className="flex flex-wrap gap-2">
      {options.map((option) => {
        const active = value === option.value;
        return (
          <button
            key={option.value}
            type="button"
            onClick={() => onChange(option.value)}
            className={`h-10 min-w-[4.5rem] rounded-xl border px-3 text-sm transition ${
              active
                ? "border-gray-900 bg-gray-900 text-white"
                : "border-gray-200 bg-white text-gray-600 hover:border-gray-300 hover:bg-gray-50"
            }`}
          >
            {option.label}
          </button>
        );
      })}
    </div>
  );
}

function ToggleRow({
  checked,
  title,
  description,
  onChange,
}: {
  checked: boolean;
  title: string;
  description: string;
  onChange: (checked: boolean) => void;
}) {
  return (
    <button
      type="button"
      onClick={() => onChange(!checked)}
      className={`flex w-full items-center justify-between gap-4 rounded-2xl border px-4 py-3 text-left transition ${
        checked ? "border-emerald-200 bg-emerald-50/70" : "border-gray-200 bg-white hover:bg-gray-50"
      }`}
    >
      <div>
        <div className="text-sm font-medium text-gray-900">{title}</div>
        <div className="mt-0.5 text-xs text-gray-500">{description}</div>
      </div>
      <span
        className={`relative inline-flex h-6 w-11 shrink-0 items-center rounded-full transition ${
          checked ? "bg-emerald-500" : "bg-gray-300"
        }`}
        aria-hidden
      >
        <span
          className={`inline-block h-5 w-5 rounded-full bg-white shadow transition ${
            checked ? "translate-x-5" : "translate-x-0.5"
          }`}
        />
      </span>
    </button>
  );
}

function Fields({
  title,
  hint,
  form,
  onChange,
}: {
  title: string;
  hint: string;
  form: TierForm;
  onChange: (next: TierForm) => void;
}) {
  return (
    <div className="rounded-2xl border border-gray-200 bg-white p-5">
      <div className="mb-4 flex flex-wrap items-start justify-between gap-3 border-b border-gray-100 pb-4">
        <div>
          <div className="text-base font-semibold text-gray-950">{title}</div>
          <p className="mt-1 text-xs leading-5 text-gray-500">{hint}</p>
        </div>
        <div className="flex flex-wrap gap-1.5">
          {summaryChips(form).map((chip) => (
            <span key={chip} className="rounded-full bg-gray-100 px-2.5 py-1 text-[11px] font-medium text-gray-600">
              {chip}
            </span>
          ))}
        </div>
      </div>

      <div className="space-y-4">
        <div>
          <div className="mb-1.5 text-xs text-gray-500">最高分辨率</div>
          <Segmented
            value={form.max_resolution}
            options={RESOLUTIONS.map((item) => ({ value: item, label: item }))}
            onChange={(max_resolution) => onChange({ ...form, max_resolution })}
          />
        </div>

        <div className="grid gap-4 sm:grid-cols-2">
          <label>
            <span className="mb-1.5 block text-xs text-gray-500">同时进行任务数</span>
            <input
              type="number"
              min="1"
              value={form.max_concurrent_jobs}
              onChange={(e) => onChange({ ...form, max_concurrent_jobs: e.target.value })}
              className="admin-input"
            />
          </label>
          <div>
            <div className="mb-1.5 text-xs text-gray-500">排队优先级</div>
            <Segmented
              value={form.queue_priority}
              options={PRIORITIES}
              onChange={(queue_priority) => onChange({ ...form, queue_priority })}
            />
          </div>
        </div>

        <label>
          <span className="mb-1.5 block text-xs text-gray-500">可用模型编码</span>
          <input
            value={form.allowed_model_codes}
            onChange={(e) => onChange({ ...form, allowed_model_codes: e.target.value })}
            placeholder="留空表示全部模型可用；多个编码用英文逗号分隔"
            className="admin-input"
          />
          <span className="mt-1 block text-[11px] text-gray-400">填写模型管理里的 code，例如 video_sd2_0</span>
        </label>

        <div className="grid gap-3 sm:grid-cols-2">
          <ToggleRow
            checked={form.watermark_required}
            title="作品需要水印"
            description="免费档通常打开，提交后的视频会叠加平台水印"
            onChange={(watermark_required) => onChange({ ...form, watermark_required })}
          />
          <ToggleRow
            checked={form.commercial_use}
            title="允许商用"
            description="关闭后作品仅限个人非商业用途"
            onChange={(commercial_use) => onChange({ ...form, commercial_use })}
          />
        </div>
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
    <section className="mb-6 rounded-2xl border border-gray-200 bg-white p-6 shadow-sm shadow-gray-950/5" data-testid="tier-config">
      <div className="mb-5 flex flex-wrap items-start justify-between gap-4">
        <div>
          <h2 className="text-lg font-semibold text-gray-950">档位权益</h2>
          <p className="mt-1 max-w-2xl text-sm text-gray-500">
            配置没有包月套餐时的默认权益。包月套餐的分辨率、并发和排队在「包月套餐」页单独设置。
          </p>
        </div>
        <button
          type="button"
          onClick={() => setFlag((prev) => !prev)}
          className={`inline-flex items-center gap-3 rounded-2xl border px-4 py-3 text-left transition ${
            flag ? "border-emerald-200 bg-emerald-50" : "border-gray-200 bg-gray-50"
          }`}
        >
          <span>
            <span className="block text-sm font-medium text-gray-900">启用档位权益</span>
            <span className="mt-0.5 block text-xs text-gray-500">{flag ? "提交任务时按档位限制" : "关闭后不做档位限制"}</span>
          </span>
          <span
            className={`relative inline-flex h-6 w-11 shrink-0 items-center rounded-full transition ${
              flag ? "bg-emerald-500" : "bg-gray-300"
            }`}
            aria-hidden
          >
            <span
              className={`inline-block h-5 w-5 rounded-full bg-white shadow transition ${
                flag ? "translate-x-5" : "translate-x-0.5"
              }`}
            />
          </span>
        </button>
      </div>

      <div className={`grid gap-4 xl:grid-cols-2 ${flag ? "" : "opacity-55"}`}>
        <Fields
          title="免费档"
          hint="没有生效套餐，也没有成功充值订单的用户"
          form={freeForm}
          onChange={setFreeForm}
        />
        <Fields
          title="充值用户档"
          hint="没有生效套餐，但成功付过至少一笔在线充值或卡密充值的用户"
          form={rechargeForm}
          onChange={setRechargeForm}
        />
      </div>

      {error ? <div className="mt-4 rounded-xl bg-red-50 px-3 py-2 text-sm text-red-600">{error}</div> : null}
      {message ? <div className="mt-4 rounded-xl bg-emerald-50 px-3 py-2 text-sm text-emerald-700">{message}</div> : null}

      <div className="mt-5 flex flex-wrap items-center justify-between gap-3 border-t border-gray-100 pt-4">
        <p className="text-xs text-gray-400">只保存这三项配置，不会改动品牌、支付等其它系统配置。</p>
        <button
          type="button"
          disabled={saving}
          onClick={() => void save()}
          className="h-10 rounded-xl bg-primary px-5 text-sm font-semibold text-dark disabled:opacity-50"
        >
          {saving ? "保存中..." : "保存档位配置"}
        </button>
      </div>
    </section>
  );
}
