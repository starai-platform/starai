"use client";

import { useCallback, useEffect, useState } from "react";
import QRCode from "qrcode";
import { api } from "@/lib/api";
import { useI18n } from "@/i18n/I18nProvider";
import { Badge, Card, Modal, Table, btnCls, inputCls, linkBtnCls } from "./ui";
import { partnerLink, shortTime, type PartnerCode } from "./types";

/** Lists and manages the codes of `target` (empty: the signed-in partner). */
export function Codes({ target, canEdit }: { target: string; canEdit: boolean }) {
  const { td, locale } = useI18n();
  const [items, setItems] = useState<PartnerCode[]>([]);
  const [code, setCode] = useState("");
  const [label, setLabel] = useState("");
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const [qr, setQr] = useState<{ code: string; url: string } | null>(null);
  const [editing, setEditing] = useState<{ id: number; label: string } | null>(null);

  const query = target ? `?partner=${encodeURIComponent(target)}` : "";
  const load = useCallback(() => {
    api<{ items: PartnerCode[] }>(`/api/partner/codes${query}`)
      .then((r) => setItems(r.items || []))
      .catch((err) => setMessage(err instanceof Error ? err.message : td("partner.loadFailed", "加载失败")));
  }, [query, td]);
  useEffect(load, [load]);

  const run = async (fn: () => Promise<unknown>) => {
    setBusy(true);
    setMessage("");
    try {
      await fn();
      load();
    } catch (err) {
      setMessage(err instanceof Error ? err.message : td("partner.actionFailed", "操作失败"));
    } finally {
      setBusy(false);
    }
  };

  const copy = async (text: string) => {
    try {
      await navigator.clipboard.writeText(text);
      setMessage(td("partner.copied", "已复制"));
    } catch {
      setMessage(text);
    }
  };

  const showQr = async (c: string) => {
    try {
      setQr({ code: c, url: await QRCode.toDataURL(partnerLink(c), { width: 320, margin: 1 }) });
    } catch {
      setMessage(td("partner.actionFailed", "操作失败"));
    }
  };

  return (
    <Card title={td("partner.tab.codes", "推广码")}>
      {canEdit && (
        <form
          className="mb-4 flex flex-wrap items-center gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            void run(async () => {
              await api("/api/partner/codes", { method: "POST", body: JSON.stringify({ partner: target, code, label }) });
              setCode("");
              setLabel("");
            });
          }}
        >
          <input className={`${inputCls} w-44 font-mono uppercase`} value={code} maxLength={16} placeholder={td("partner.codePlaceholder", "留空自动生成")} onChange={(e) => setCode(e.target.value.replace(/[^A-Za-z0-9]/g, "").toUpperCase())} />
          <input className={`${inputCls} w-56`} value={label} maxLength={64} placeholder={td("partner.labelPlaceholder", "渠道标签，如：抖音直播间")} onChange={(e) => setLabel(e.target.value)} />
          <button type="submit" disabled={busy} className={btnCls}>
            {td("partner.newCode", "新建推广码")}
          </button>
        </form>
      )}
      {message && <p className="mb-3 break-all text-sm text-gray-500">{message}</p>}
      <Table
        head={[td("partner.code", "推广码"), td("partner.label", "渠道标签"), td("partner.status", "状态"), td("partner.createdAt", "创建时间"), td("partner.actions", "操作")]}
        rows={items.map((c) => [
          <span key="c" className="font-mono font-semibold">{c.code}</span>,
          editing?.id === c.id ? (
            <span key="e" className="flex gap-2">
              <input className={`${inputCls} w-40`} value={editing.label} maxLength={64} onChange={(e) => setEditing({ id: c.id, label: e.target.value })} />
              <button type="button" className={linkBtnCls} disabled={busy} onClick={() => void run(async () => {
                await api(`/api/partner/codes/${c.id}`, { method: "PATCH", body: JSON.stringify({ label: editing.label }) });
                setEditing(null);
              })}>
                {td("partner.save", "保存")}
              </button>
            </span>
          ) : (
            c.label || "--"
          ),
          c.status === "active" ? <Badge key="s" tone="green">{td("partner.active", "启用")}</Badge> : <Badge key="s" tone="gray">{td("partner.disabled", "已停用")}</Badge>,
          shortTime(c.created_at, locale),
          c.status === "active" ? (
            <span key="a" className="flex gap-3">
              <button type="button" className={linkBtnCls} onClick={() => void copy(partnerLink(c.code))}>{td("partner.copyLink", "复制链接")}</button>
              <button type="button" className={linkBtnCls} onClick={() => void showQr(c.code)}>{td("partner.qr", "二维码")}</button>
              {canEdit && <button type="button" className={linkBtnCls} onClick={() => setEditing({ id: c.id, label: c.label })}>{td("partner.editLabel", "改标签")}</button>}
              {canEdit && (
                <button type="button" className="text-sm text-red-500 hover:underline" disabled={busy} onClick={() => {
                  if (window.confirm(td("partner.confirmDisableCode", "停用后该推广码不能再用于注册，已经带来的用户不受影响。确定停用吗？"))) void run(() => api(`/api/partner/codes/${c.id}/disable`, { method: "POST" }));
                }}>
                  {td("partner.disable", "停用")}
                </button>
              )}
            </span>
          ) : (
            "--"
          ),
        ])}
      />
      {qr && (
        <Modal title={qr.code} onClose={() => setQr(null)}>
          <div className="flex flex-col items-center gap-3">
            {/* eslint-disable-next-line @next/next/no-img-element */}
            <img src={qr.url} alt={qr.code} className="h-64 w-64" />
            <p className="break-all text-center text-xs text-gray-500">{partnerLink(qr.code)}</p>
            <a href={qr.url} download={`${qr.code}.png`} className={btnCls}>
              {td("partner.downloadQr", "下载二维码")}
            </a>
          </div>
        </Modal>
      )}
    </Card>
  );
}
