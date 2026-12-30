"use client";

import { useEffect, useState } from "react";
import { adminApi } from "@/lib/api";

type Settings = { default_rate_percent: number; settlement_day: number; statement_requires_approval: boolean };

/** Partner (代理) settlement settings, saved through their own endpoint and validation. */
export function PartnerSettingsSection() {
  const [s, setS] = useState<Settings | null>(null);
  const [rate, setRate] = useState("");
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");

  useEffect(() => {
    adminApi<Settings>("/partner-settings")
      .then((v) => {
        setS(v);
        setRate(String(v.default_rate_percent));
      })
      .catch((err) => setMessage(err instanceof Error ? err.message : "加载代理配置失败"));
  }, []);

  const save = async () => {
    if (!s) return;
    setBusy(true);
    setMessage("");
    try {
      await adminApi("/partner-settings", { method: "PUT", body: JSON.stringify({ ...s, default_rate_percent: Number(rate) }) });
      setMessage("已保存，从下一次结算开始生效");
    } catch (err) {
      setMessage(err instanceof Error ? err.message : "保存失败");
    } finally {
      setBusy(false);
    }
  };

  return (
    <section className="rounded-2xl border border-gray-200 bg-white p-6 shadow-sm shadow-gray-950/5">
      <div className="mb-1 text-sm font-semibold text-gray-900">代理结算</div>
      <p className="mb-4 text-xs leading-relaxed text-gray-400">
        每月到结算日（UTC）生成上个月的对账单并转入代理佣金余额。结算日往后推可以给月底订单留出登记退款的时间。默认比例只用于开通一级代理时预填。
      </p>
      {s && (
        <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
          <label className="block text-sm">
            <span className="mb-1 block text-gray-700">每月结算日（1～28 号）</span>
            <select value={s.settlement_day} onChange={(e) => setS({ ...s, settlement_day: Number(e.target.value) })} className="h-10 w-full rounded-xl border border-gray-200 px-3">
              {Array.from({ length: 28 }, (_, i) => i + 1).map((d) => (
                <option key={d} value={d}>
                  每月 {d} 号
                </option>
              ))}
            </select>
          </label>
          <label className="block text-sm">
            <span className="mb-1 block text-gray-700">一级代理默认比例（%）</span>
            <input value={rate} inputMode="decimal" onChange={(e) => setRate(e.target.value.replace(/[^0-9.]/g, ""))} className="h-10 w-full rounded-xl border border-gray-200 px-3" />
          </label>
          <label className="flex items-center gap-2 text-sm text-gray-700 md:col-span-2">
            <input type="checkbox" checked={s.statement_requires_approval} onChange={(e) => setS({ ...s, statement_requires_approval: e.target.checked })} />
            对账单需要管理员确认后才入账
          </label>
        </div>
      )}
      <div className="mt-5 flex items-center gap-3">
        <button type="button" disabled={busy || !s} onClick={() => void save()} className="rounded-xl bg-gray-950 px-4 py-2 text-sm font-medium text-white disabled:opacity-50">
          {busy ? "保存中..." : "保存代理结算配置"}
        </button>
        {message && <span className="text-sm text-gray-500">{message}</span>}
      </div>
    </section>
  );
}
