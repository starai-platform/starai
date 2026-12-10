"use client";

import { useCallback, useEffect, useState } from "react";
import { adminApi } from "@/lib/api";

type EntitlementView = {
  tier_code: string;
  tier_source: string;
  plan_name?: string;
  entitlements: {
    max_resolution: string;
    watermark: boolean;
    commercial_use: boolean;
    max_concurrent_jobs: number;
    queue_priority: string;
  };
  usage: { active_jobs: number; max_concurrent_jobs: number };
  override: { tier_code: string; expires_at: string; reason?: string } | null;
};

const SOURCE_LABEL: Record<string, string> = {
  free: "没有生效套餐，也没有成功充值订单",
  recharge: "有成功的充值订单，且当前没有更高的生效套餐",
  subscription: "当前有生效中的套餐",
  admin_override: "管理员手动指定，且尚未到期",
  disabled: "档位权益开关已关闭",
};

const TIER_LABEL: Record<string, string> = {
  free: "免费",
  recharge: "充值用户",
  basic: "Basic",
  standard: "Standard",
  pro: "Pro",
};

function localInputValue(date: Date) {
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

export function UserTierPanel({ userID }: { userID: number }) {
  const [data, setData] = useState<EntitlementView | null>(null);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [tierCode, setTierCode] = useState("free");
  const [expiresAt, setExpiresAt] = useState(() => localInputValue(new Date(Date.now() + 7 * 24 * 3600 * 1000)));
  const [reason, setReason] = useState("");
  const [saving, setSaving] = useState(false);

  const load = useCallback(async () => {
    try {
      const next = await adminApi<EntitlementView>(`/users/${userID}/entitlements`);
      setData(next);
      setError("");
    } catch (err) {
      setError(err instanceof Error ? err.message : "读取档位失败");
    }
  }, [userID]);

  useEffect(() => {
    void load();
  }, [load]);

  const save = async () => {
    const expires = new Date(expiresAt);
    if (Number.isNaN(expires.getTime())) {
      setError("截止时间无效");
      return;
    }
    setSaving(true);
    setError("");
    setNotice("");
    try {
      await adminApi(`/users/${userID}/tier-override`, {
        method: "PUT",
        body: JSON.stringify({ tier_code: tierCode, expires_at: expires.toISOString(), reason }),
      });
      setNotice("已指定档位，操作已写入审计日志。");
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : "指定档位失败");
    } finally {
      setSaving(false);
    }
  };

  const clear = async () => {
    setSaving(true);
    setError("");
    setNotice("");
    try {
      await adminApi(`/users/${userID}/tier-override`, { method: "DELETE" });
      setNotice("已取消手动指定，用户按套餐、充值或免费档重新判定。");
      await load();
    } catch (err) {
      setError(err instanceof Error ? err.message : "取消指定失败");
    } finally {
      setSaving(false);
    }
  };

  const tierName = data ? TIER_LABEL[data.tier_code] || data.plan_name || data.tier_code : "读取中";

  return (
    <section className="mb-5 rounded-2xl border border-gray-100 bg-gray-50 p-4" data-testid="user-tier">
      <div className="text-sm font-semibold text-gray-900">档位权益</div>
      {data && (
        <div className="mt-2 space-y-1 text-sm text-gray-600">
          <div>当前档位：{tierName}{data.plan_name ? `（${data.plan_name}）` : ""}</div>
          <div>判定原因：{SOURCE_LABEL[data.tier_source] || data.tier_source}</div>
          <div>
            最高 {data.entitlements.max_resolution}
            {" · "}
            {data.entitlements.watermark ? "含水印" : "无水印"}
            {" · "}
            {data.entitlements.commercial_use ? "可商用" : "仅限个人非商业用途"}
            {" · "}
            进行中 {data.usage.active_jobs}/{data.usage.max_concurrent_jobs}
            {" · "}
            {data.entitlements.queue_priority === "high" ? "优先处理" : "普通排队"}
          </div>
          {data.override && (
            <div className="text-xs text-amber-700">
              手动指定至 {new Date(data.override.expires_at).toLocaleString("zh-CN", { hour12: false })}
              {data.override.reason ? `，原因：${data.override.reason}` : ""}
            </div>
          )}
        </div>
      )}
      <div className="mt-3 grid gap-2 sm:grid-cols-4">
        <select value={tierCode} onChange={(e) => setTierCode(e.target.value)} className="rounded-xl border bg-white px-3 py-2 text-sm">
          <option value="free">免费</option>
          <option value="recharge">充值用户</option>
          <option value="basic">Basic</option>
          <option value="standard">Standard</option>
          <option value="pro">Pro</option>
        </select>
        <input type="datetime-local" value={expiresAt} onChange={(e) => setExpiresAt(e.target.value)} className="rounded-xl border bg-white px-3 py-2 text-sm" />
        <input value={reason} onChange={(e) => setReason(e.target.value)} placeholder="原因（写入审计日志）" className="rounded-xl border bg-white px-3 py-2 text-sm" />
        <div className="flex gap-2">
          <button type="button" disabled={saving} onClick={() => void save()} className="rounded-xl bg-gray-950 px-3 py-2 text-sm font-medium text-white disabled:opacity-50">指定</button>
          <button type="button" disabled={saving || !data?.override} onClick={() => void clear()} className="rounded-xl border bg-white px-3 py-2 text-sm text-gray-600 disabled:opacity-40">取消指定</button>
        </div>
      </div>
      {error ? <div className="mt-2 text-sm text-red-600">{error}</div> : null}
      {notice ? <div className="mt-2 text-sm text-emerald-700">{notice}</div> : null}
    </section>
  );
}
