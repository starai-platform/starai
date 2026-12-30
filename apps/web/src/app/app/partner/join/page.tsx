"use client";

import { useEffect, useState } from "react";
import Link from "next/link";
import { api } from "@/lib/api";
import { useI18n } from "@/i18n/I18nProvider";
import { btnCls } from "@/components/partner/ui";

type InviteInfo = { partner_name: string; parent_name: string; rate_percent: number };

export default function PartnerJoinPage() {
  const { td } = useI18n();
  const [token, setToken] = useState("");
  const [info, setInfo] = useState<InviteInfo | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [done, setDone] = useState(false);

  useEffect(() => {
    const t = new URLSearchParams(window.location.search).get("token") || "";
    setToken(t);
    if (!t) {
      setError(td("partner.join.invalid", "邀请链接无效或已失效"));
      return;
    }
    api<InviteInfo>(`/api/partner/invites/${encodeURIComponent(t)}`)
      .then(setInfo)
      .catch((err) => setError(err instanceof Error ? err.message : td("partner.join.invalid", "邀请链接无效或已失效")));
  }, [td]);

  const accept = async () => {
    setBusy(true);
    setError("");
    try {
      await api("/api/partner/invites/accept", { method: "POST", body: JSON.stringify({ token }) });
      setDone(true);
    } catch (err) {
      setError(err instanceof Error ? err.message : td("partner.actionFailed", "操作失败"));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="mx-auto max-w-lg p-6">
      <div className="rounded-2xl border border-gray-200 bg-white p-6 dark:border-white/10 dark:bg-white/[0.03]">
        <h1 className="mb-3 text-lg font-semibold text-gray-900 dark:text-gray-100">{td("partner.join.title", "绑定代理身份")}</h1>
        {info && !done && (
          <>
            <p className="mb-2 text-sm text-gray-600 dark:text-gray-300">
              {td("partner.join.desc", "你被邀请成为「{parent}」名下的二级代理「{name}」，分成比例 {rate}%。", { parent: info.parent_name, name: info.partner_name, rate: info.rate_percent })}
            </p>
            <p className="mb-5 text-xs text-gray-500">{td("partner.join.note", "绑定后当前账号即成为该二级代理，不能解绑或转到其他代理。")}</p>
            <button type="button" className={btnCls} disabled={busy} onClick={() => void accept()}>
              {td("partner.join.accept", "确认绑定")}
            </button>
          </>
        )}
        {done && (
          <>
            <p className="mb-4 text-sm text-green-600">{td("partner.join.done", "绑定成功")}</p>
            <Link href="/app/partner" className={btnCls}>
              {td("partner.join.goCenter", "进入推广中心")}
            </Link>
          </>
        )}
        {error && <p className="mt-3 text-sm text-red-500">{error}</p>}
      </div>
    </div>
  );
}
