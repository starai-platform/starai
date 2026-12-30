"use client";

import { useCallback, useEffect, useState } from "react";
import { api } from "@/lib/api";
import { useI18n } from "@/i18n/I18nProvider";
import { Badge, Card, Modal, Table, btnCls, inputCls, linkBtnCls } from "./ui";
import type { PartnerDTO } from "./types";
import { Codes } from "./Codes";

/** Level-2 partners of the signed-in level-1 partner. */
export function Subs({ myRate, canEdit, onChanged }: { myRate: number; canEdit: boolean; onChanged: () => void }) {
  const { td } = useI18n();
  const [items, setItems] = useState<PartnerDTO[]>([]);
  const [name, setName] = useState("");
  const [rate, setRate] = useState("");
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const [invite, setInvite] = useState<{ name: string; link: string } | null>(null);
  const [editing, setEditing] = useState<{ id: string; rate: string } | null>(null);
  const [codesOf, setCodesOf] = useState<PartnerDTO | null>(null);

  const load = useCallback(() => {
    api<{ items: PartnerDTO[] }>("/api/partner/subs")
      .then((r) => setItems(r.items || []))
      .catch((err) => setMessage(err instanceof Error ? err.message : td("partner.loadFailed", "加载失败")));
  }, [td]);
  useEffect(load, [load]);

  const run = async (fn: () => Promise<unknown>) => {
    setBusy(true);
    setMessage("");
    try {
      await fn();
      load();
      onChanged();
    } catch (err) {
      setMessage(err instanceof Error ? err.message : td("partner.actionFailed", "操作失败"));
    } finally {
      setBusy(false);
    }
  };

  const makeInvite = (p: PartnerDTO) =>
    run(async () => {
      const r = await api<{ path: string }>(`/api/partner/subs/${encodeURIComponent(p.public_id)}/invite`, { method: "POST" });
      setInvite({ name: p.name, link: window.location.origin + r.path });
    });

  return (
    <Card title={td("partner.tab.subs", "二级代理")}>
      {canEdit && (
        <form
          className="mb-2 flex flex-wrap items-center gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            void run(async () => {
              await api("/api/partner/subs", { method: "POST", body: JSON.stringify({ name, rate_percent: Number(rate) }) });
              setName("");
              setRate("");
            });
          }}
        >
          <input className={`${inputCls} w-48`} value={name} maxLength={64} required placeholder={td("partner.subName", "名称，如主播昵称或公会名")} onChange={(e) => setName(e.target.value)} />
          <input className={`${inputCls} w-28`} value={rate} required inputMode="decimal" placeholder={td("partner.ratePercent", "比例 %")} onChange={(e) => setRate(e.target.value.replace(/[^0-9.]/g, ""))} />
          <button type="submit" disabled={busy} className={btnCls}>
            {td("partner.newSub", "新建二级代理")}
          </button>
        </form>
      )}
      <p className="mb-4 text-xs text-gray-500">{td("partner.subRateHint", "二级代理的比例按用户付款金额计算，不能超过你的比例 {rate}%，从你的分成中划出。", { rate: myRate })}</p>
      {message && <p className="mb-3 text-sm text-red-500">{message}</p>}
      <Table
        head={[td("partner.name", "名称"), td("partner.rate", "分成比例"), td("partner.account", "账号"), td("partner.status", "状态"), td("partner.actions", "操作")]}
        rows={items.map((p) => {
          const active = p.status === "active";
          return [
            p.name,
            editing?.id === p.public_id ? (
              <span key="r" className="flex items-center gap-2">
                <input className={`${inputCls} w-20`} value={editing.rate} inputMode="decimal" onChange={(e) => setEditing({ id: p.public_id, rate: e.target.value.replace(/[^0-9.]/g, "") })} />
                <button type="button" className={linkBtnCls} disabled={busy} onClick={() => void run(async () => {
                  await api(`/api/partner/subs/${encodeURIComponent(p.public_id)}`, { method: "PATCH", body: JSON.stringify({ rate_percent: Number(editing.rate) }) });
                  setEditing(null);
                })}>
                  {td("partner.save", "保存")}
                </button>
              </span>
            ) : (
              `${p.rate_percent}%`
            ),
            p.bound ? p.user_label || td("partner.bound", "已绑定") : <Badge key="b" tone="amber">{td("partner.unbound", "未绑定账号")}</Badge>,
            active ? <Badge key="s" tone="green">{td("partner.active", "启用")}</Badge> : <Badge key="s" tone="gray">{td("partner.stopped", "已停用")}</Badge>,
            <span key="a" className="flex gap-3">
              <button type="button" className={linkBtnCls} onClick={() => setCodesOf(p)}>{td("partner.tab.codes", "推广码")}</button>
              {active && canEdit && <button type="button" className={linkBtnCls} onClick={() => setEditing({ id: p.public_id, rate: String(p.rate_percent) })}>{td("partner.editRate", "改比例")}</button>}
              {active && canEdit && !p.bound && <button type="button" className={linkBtnCls} disabled={busy} onClick={() => void makeInvite(p)}>{td("partner.invite", "生成绑定链接")}</button>}
              {active && canEdit && (
                <button type="button" className="text-sm text-red-500 hover:underline" disabled={busy} onClick={() => {
                  if (window.confirm(td("partner.confirmStopSub", "停用后该二级代理的推广码全部失效，已经带来的用户仍归属他，且不能恢复。确定停用吗？"))) void run(() => api(`/api/partner/subs/${encodeURIComponent(p.public_id)}/stop`, { method: "POST" }));
                }}>
                  {td("partner.disable", "停用")}
                </button>
              )}
            </span>,
          ];
        })}
      />
      {invite && (
        <Modal title={td("partner.inviteTitle", "{name} 的绑定链接", { name: invite.name })} onClose={() => setInvite(null)}>
          <p className="mb-3 text-sm text-gray-600 dark:text-gray-300">{td("partner.inviteHint", "把链接发给对方，对方登录自己的账号后打开即可绑定。链接只能使用一次，重新生成后旧链接失效。")}</p>
          <p className="mb-4 break-all rounded-xl bg-gray-100 p-3 font-mono text-xs dark:bg-white/10">{invite.link}</p>
          <button type="button" className={btnCls} onClick={() => void navigator.clipboard?.writeText(invite.link)}>
            {td("partner.copyLink", "复制链接")}
          </button>
        </Modal>
      )}
      {codesOf && (
        <Modal wide title={codesOf.name} onClose={() => setCodesOf(null)}>
          <Codes target={codesOf.public_id} canEdit={canEdit && codesOf.status === "active"} />
        </Modal>
      )}
    </Card>
  );
}
