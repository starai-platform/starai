"use client";

import { useEffect, useState } from "react";
import { api } from "@/lib/api";
import { useI18n } from "@/i18n/I18nProvider";
import { normalizeSignupCode } from "@/lib/partnerCode";
import { btnCls, inputCls } from "./ui";
import { shortTime } from "./types";

/** Shown in settings only while the user may still enter a partner code after signing up. */
export function BackfillCard() {
  const { td, locale } = useI18n();
  const [status, setStatus] = useState<{ eligible: boolean; deadline?: string } | null>(null);
  const [code, setCode] = useState("");
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const [done, setDone] = useState(false);

  useEffect(() => {
    api<{ eligible: boolean; deadline?: string }>("/api/partner/backfill")
      .then(setStatus)
      .catch(() => setStatus(null));
  }, []);

  if (!status?.eligible && !done) return null;

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setMessage("");
    try {
      await api("/api/partner/backfill", { method: "POST", body: JSON.stringify({ code }) });
      setDone(true);
    } catch (err) {
      setMessage(err instanceof Error ? err.message : td("partner.actionFailed", "操作失败"));
    } finally {
      setBusy(false);
    }
  };

  return (
    <section className="rounded-2xl border border-gray-200 bg-white p-5 dark:border-white/10 dark:bg-white/[0.03]">
      <h2 className="mb-1 text-base font-semibold text-gray-900 dark:text-gray-100">{td("partner.backfill.title", "填写推广码")}</h2>
      {done ? (
        <p className="text-sm text-green-600">{td("partner.backfill.done", "推广码已填写")}</p>
      ) : (
        <>
          <p className="mb-3 text-sm text-gray-500">{td("partner.backfill.desc", "如果你是通过代理或主播推荐来的，可以在首次付费前补填一次推广码，截止 {time}。", { time: shortTime(status?.deadline, locale) })}</p>
          <form onSubmit={submit} className="flex flex-wrap gap-2">
            <input className={`${inputCls} w-48 font-mono uppercase`} value={code} maxLength={16} required onChange={(e) => setCode(normalizeSignupCode(e.target.value))} />
            <button type="submit" className={btnCls} disabled={busy || code.length < 4}>
              {td("partner.backfill.submit", "提交")}
            </button>
          </form>
          {message && <p className="mt-2 text-sm text-red-500">{message}</p>}
        </>
      )}
    </section>
  );
}
