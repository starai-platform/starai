"use client";

import { useEffect, useRef, useState } from "react";
import { api } from "@/lib/api";
import { RechargeModal } from "@/components/RechargeModal";
import { CreditLotsCard } from "@/components/wallet/CreditLotsCard";
import { withdrawalStatusLabel } from "@/lib/clientIssueFixes";
import { useI18n } from "@/i18n/I18nProvider";
import type { CashTransaction, ReferralChild, ReferralSummary, Wallet, WalletTransaction, WithdrawalRequest } from "@starai/shared-types";

type Tab = "compute" | "cash" | "withdrawals";

const TX_LABELS: Record<string, string> = {
  card_recharge: "卡密充值",
  online_recharge: "在线充值",
  admin_adjust: "管理员调整",
  daily_checkin: "每日签到",
  signup_bonus: "注册赠送",
  credit_expire: "算力过期",
  credit_void: "算力作废",
  subscription_grant: "包月套餐发放",
  subscription_upgrade: "套餐升级补发",
  referral_reward: "推荐奖励",
  withdrawal_refund: "提现退回",
  chat_usage: "对话消费",
  withdrawal: "提现",
};

const METHOD_LABELS: Record<string, string> = {
  bank: "银行卡",
  wechat: "微信",
  alipay: "支付宝",
  paypal: "PayPal",
};

const PAGE_SIZE = 20;

export default function WalletPage() {
  const { ts, td, locale } = useI18n();
  const [wallet, setWallet] = useState<Wallet | null>(null);
  const [summary, setSummary] = useState<ReferralSummary | null>(null);
  const [transactions, setTransactions] = useState<WalletTransaction[]>([]);
  const [cashTransactions, setCashTransactions] = useState<CashTransaction[]>([]);
  const [withdrawals, setWithdrawals] = useState<WithdrawalRequest[]>([]);
  const [showRecharge, setShowRecharge] = useState(false);
  const [tab, setTab] = useState<Tab>("compute");
  const [withdrawOpen, setWithdrawOpen] = useState(false);
  const [childrenOpen, setChildrenOpen] = useState(false);
  const [editingChild, setEditingChild] = useState<ReferralChild | null>(null);
  const [noteDraft, setNoteDraft] = useState("");
  const [noteSaving, setNoteSaving] = useState(false);
  const [noteError, setNoteError] = useState("");
  const [method, setMethod] = useState<"bank" | "wechat" | "alipay" | "paypal">("alipay");
  const [amount, setAmount] = useState("");
  const [accountName, setAccountName] = useState("");
  const [accountNo, setAccountNo] = useState("");
  const [bankName, setBankName] = useState("");
  const [message, setMessage] = useState("");
  const [withdrawError, setWithdrawError] = useState("");
  const [page, setPage] = useState(1);
  const [totals, setTotals] = useState({ compute: 0, cash: 0, withdrawals: 0 });
  const [creditsKey, setCreditsKey] = useState(0);

  const load = (nextPage = page) => {
    api<Wallet>("/api/wallet").then(setWallet);
    setCreditsKey((key) => key + 1);
    api<{ items: WalletTransaction[]; total?: number }>(`/api/wallet/transactions?page=${nextPage}&page_size=${PAGE_SIZE}`).then((r) => {
      setTransactions(r.items || []);
      setTotals((current) => ({ ...current, compute: r.total || 0 }));
    });
    api<{ items: CashTransaction[]; total?: number }>(`/api/wallet/cash-transactions?page=${nextPage}&page_size=${PAGE_SIZE}`).then((r) => {
      setCashTransactions(r.items || []);
      setTotals((current) => ({ ...current, cash: r.total || 0 }));
    });
    api<{ items: WithdrawalRequest[]; total?: number }>(`/api/wallet/withdrawals?page=${nextPage}&page_size=${PAGE_SIZE}`).then((r) => {
      setWithdrawals(r.items || []);
      setTotals((current) => ({ ...current, withdrawals: r.total || 0 }));
    });
    api<ReferralSummary>("/api/referrals/summary").then(setSummary).catch(() => setSummary(null));
  };

  const pageReady = useRef(false);
  useEffect(() => {
    if (!pageReady.current) {
      pageReady.current = true;
      return;
    }
    load(page);
  }, [page]);

  useEffect(() => {
    load();
    const query = new URLSearchParams(window.location.search);
    const paymentState = query.get("payment");
    const orderNo = query.get("order");
    if (paymentState === "cancel") {
      setMessage(ts("支付已取消，订单不会入账。"));
      return;
    }
    if (paymentState !== "success" || !orderNo) return;
    let cancelled = false;
    let timer: ReturnType<typeof setTimeout> | undefined;
    let attempts = 0;
    const poll = async () => {
      attempts += 1;
      try {
        const order = await api<{ status: string; compute_credited: number }>(`/api/payment/orders/${encodeURIComponent(orderNo)}`);
        if (cancelled) return;
        if (order.status === "paid") {
          setMessage(td("wallet.paymentSuccess", "Payment successful. {amount} compute credits have been added.", { amount: order.compute_credited.toFixed(2) }));
          load();
          return;
        }
        if (order.status === "failed" || order.status === "expired") {
          setMessage(ts("支付订单未完成。如已扣款，请联系客服核对订单。"));
          return;
        }
        setMessage(ts("支付结果确认中，请稍候……"));
      } catch {
        if (!cancelled) setMessage(ts("暂时无法查询支付结果，请稍后刷新钱包。"));
      }
      if (!cancelled && attempts < 30) timer = setTimeout(poll, 1500);
    };
    void poll();
    return () => {
      cancelled = true;
      if (timer) clearTimeout(timer);
    };
  }, [td, ts]);

  const submitWithdrawal = async (e: React.FormEvent) => {
    e.preventDefault();
    setMessage("");
    try {
      await api("/api/wallet/withdrawals", {
        method: "POST",
        body: JSON.stringify({
          method,
          amount: Number(amount),
          account_info: { name: accountName.trim(), account: accountNo.trim(), bank_name: bankName.trim() },
        }),
      });
      setAmount("");
      setAccountName("");
      setAccountNo("");
      setBankName("");
      setWithdrawOpen(false);
      setWithdrawError("");
      setMessage(ts("提现申请已提交"));
      load();
    } catch (err) {
      setWithdrawError(err instanceof Error ? err.message : ts("提现申请提交失败"));
    }
  };

  const startEditingNote = (child: ReferralChild) => {
    setEditingChild(child);
    setNoteDraft(child.note || "");
    setNoteError("");
  };

  const saveReferralNote = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!editingChild || noteSaving) return;
    setNoteSaving(true);
    setNoteError("");
    try {
      const result = await api<{ note: string }>(`/api/referrals/${encodeURIComponent(editingChild.public_id)}/note`, {
        method: "PATCH",
        body: JSON.stringify({ note: noteDraft }),
      });
      setSummary((current) => current ? {
        ...current,
        children: current.children?.map((child) => child.public_id === editingChild.public_id ? { ...child, note: result.note } : child),
      } : current);
      setEditingChild(null);
      setNoteDraft("");
    } catch (err) {
      setNoteError(err instanceof Error ? err.message : ts("备注保存失败"));
    } finally {
      setNoteSaving(false);
    }
  };

  return (
    <div className="page-container page-padding max-w-4xl flex-1 overflow-y-auto py-6 sm:py-8">
      <div className="mb-6 flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <h1 className="text-2xl font-bold">{ts("钱包")}</h1>
        <div className="flex gap-2">
          <button onClick={() => setShowRecharge(true)} className="rounded-xl bg-primary px-5 py-2 text-sm font-semibold text-dark hover:bg-primary/90">
            {ts("充值算力")}
          </button>
          <button onClick={() => { setWithdrawError(""); setWithdrawOpen(true); }} className="rounded-xl border border-gray-200 bg-white px-5 py-2 text-sm font-semibold text-gray-700 hover:bg-gray-50">
            {ts("申请提现")}
          </button>
        </div>
      </div>

      <div className="mb-6 grid gap-4 md:grid-cols-2">
        <div className="soft-card bg-dark p-6 text-white">
          <div className="mb-1 text-sm text-white/60">{ts("算力余额")}</div>
          <div className="text-4xl font-bold text-primary">{wallet?.compute_balance?.toFixed(2) ?? "--"}</div>
          {!!wallet?.frozen_compute && <div className="mt-2 text-sm text-white/50">{td("wallet.frozen", "Frozen: {amount}", { amount: wallet.frozen_compute.toFixed(2) })}</div>}
        </div>
        <div className="soft-card p-6">
          <div className="mb-1 text-sm text-gray-500">{ts("现金余额")}</div>
          <div className="text-4xl font-bold text-gray-900">¥{wallet?.cash_balance?.toFixed(2) ?? "--"}</div>
          <div className="mt-2 text-sm text-gray-500">{ts("可以申请提现")}</div>
        </div>
      </div>

      <CreditLotsCard refreshKey={creditsKey} />

      <div className="soft-card mb-6 p-5">
        <div className="mb-3 flex items-center justify-between gap-3">
          <div>
            <div className="text-sm font-semibold text-gray-900">{ts("推荐信息")}</div>
            <div className="mt-1 text-xs text-gray-400">{ts("新用户注册时填写你的推荐码，充值成功后会得到奖励。")}</div>
          </div>
          <div className="rounded-xl bg-gray-100 px-4 py-2 font-mono text-lg font-bold text-gray-900">{summary?.referral_code || "--"}</div>
        </div>
        <div className="grid gap-3 text-sm sm:grid-cols-4">
          <button type="button" onClick={() => setChildrenOpen(true)} className="rounded-xl bg-gray-50 px-3 py-2 text-left transition hover:bg-gray-100 dark:bg-white/5 dark:hover:bg-white/10">
            <div className="text-[11px] text-gray-400">{ts("直属下级")}</div>
            <div className="mt-0.5 truncate text-gray-900 dark:text-gray-100">{td("wallet.people", "{count} people", { count: summary?.direct_count ?? 0 })}</div>
          </button>
          <Info label={ts("算力奖励")} value={(summary?.reward_compute ?? 0).toFixed(2)} />
          <Info label={ts("现金奖励")} value={`¥${(summary?.reward_cash ?? 0).toFixed(2)}`} />
          <Info label={ts("我的上级")} value={summary?.referrer_name || ts("无")} />
        </div>
      </div>

      {message && <div className="mb-4 rounded-xl border border-amber-100 bg-amber-50 px-4 py-3 text-sm text-amber-700">{message}</div>}

      <div className="mb-4 flex gap-2">
        {[
          ["compute", ts("算力流水")],
          ["cash", ts("现金流水")],
          ["withdrawals", ts("提现记录")],
        ].map(([key, label]) => (
          <button key={key} onClick={() => { setPage(1); setTab(key as Tab); }} className={`rounded-xl px-4 py-2 text-sm font-medium transition ${tab === key ? "bg-gray-900 text-white" : "border border-gray-100 bg-white text-gray-500"}`}>
            {label}
          </button>
        ))}
      </div>

      {tab === "compute" && <TransactionList items={transactions} />}
      {tab === "cash" && <TransactionList items={cashTransactions} cash />}
      {tab === "withdrawals" && <WithdrawalList items={withdrawals} locale={locale} />}
      <ListPager page={page} total={tab === "compute" ? totals.compute : tab === "cash" ? totals.cash : totals.withdrawals} pageSize={PAGE_SIZE} onPage={(next) => { setPage(next); }} />

      {childrenOpen && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/45 p-3 sm:p-4" onClick={() => setChildrenOpen(false)}>
          <div role="dialog" aria-modal="true" aria-labelledby="referral-children-title" className="flex max-h-[86vh] w-full max-w-5xl flex-col overflow-hidden rounded-2xl bg-white text-gray-900 shadow-xl dark:border dark:border-white/10 dark:bg-gray-950 dark:text-gray-100" onClick={(e) => e.stopPropagation()}>
            <div className="flex items-center justify-between border-b border-gray-100 px-5 py-4 dark:border-white/10">
              <div className="min-w-0">
                <div className="flex items-center gap-2">
                  <h3 id="referral-children-title" className="font-semibold">{ts("直属下级")}</h3>
                  <span className="rounded-full bg-gray-100 px-2 py-0.5 text-xs text-gray-500 dark:bg-white/10 dark:text-gray-300">{summary?.direct_count ?? 0}</span>
                </div>
                <p className="mt-1 text-xs text-gray-400">{ts("累计充值金额会随被推荐人后续充值自动累加。")}</p>
              </div>
              <button type="button" onClick={() => setChildrenOpen(false)} className="shrink-0 rounded-lg px-2 py-1 text-sm text-gray-400 transition hover:bg-gray-100 hover:text-gray-700 dark:hover:bg-white/10 dark:hover:text-gray-200">{ts("关闭")}</button>
            </div>
            <div className="min-h-0 flex-1 overflow-auto">
              {!summary?.children?.length ? (
                <div className="px-5 py-10 text-center text-sm text-gray-400">{ts("暂无直属下级")}</div>
              ) : (
                <table className="w-full min-w-[920px] text-sm">
                  <thead className="sticky top-0 bg-gray-50 text-xs text-gray-500 dark:bg-gray-900 dark:text-gray-400">
                    <tr>
                      <th className="px-4 py-3 text-left">{ts("用户")}</th>
                      <th className="px-4 py-3 text-left">{ts("邮箱")}</th>
                      <th className="px-4 py-3 text-right">{ts("累计充值")}</th>
                      <th className="px-4 py-3 text-left">{ts("注册时间")}</th>
                      <th className="w-64 px-4 py-3 text-left">{ts("备注")}</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-gray-100 dark:divide-white/10">
                    {summary.children.map((child) => (
                      <tr key={child.id} className="transition-colors hover:bg-gray-50/70 dark:hover:bg-white/[0.03]">
                        <td className="px-4 py-3">
                          <div className="font-medium">{child.nickname || ts("未设置昵称")}</div>
                          <div className="mt-0.5 font-mono text-xs text-gray-400">{child.public_id}</div>
                        </td>
                        <td className="px-4 py-3 text-gray-500 dark:text-gray-300">{child.email || "-"}</td>
                        <td className="px-4 py-3 text-right font-mono">¥{(child.recharge_amount || 0).toFixed(2)}</td>
                        <td className="whitespace-nowrap px-4 py-3 text-xs text-gray-500">{new Date(child.created_at).toLocaleString("zh-CN", { hour12: false })}</td>
                        <td className="px-4 py-3">
                          {editingChild?.public_id === child.public_id ? (
                            <form onSubmit={saveReferralNote} className="min-w-56">
                              <label htmlFor={`referral-note-${child.public_id}`} className="sr-only">{ts("请输入备注信息")}</label>
                              <input
                                id={`referral-note-${child.public_id}`}
                                autoFocus
                                maxLength={200}
                                value={noteDraft}
                                onChange={(e) => setNoteDraft(e.target.value)}
                                placeholder={ts("请输入备注信息")}
                                className="w-full rounded-lg border border-gray-200 bg-white px-3 py-2 text-sm text-gray-900 outline-none placeholder:text-gray-400 focus:border-primary dark:border-white/15 dark:bg-gray-900 dark:text-gray-100"
                              />
                              {noteError && <p className="mt-1 text-xs text-red-500">{noteError}</p>}
                              <div className="mt-2 flex items-center gap-2">
                                <button type="submit" disabled={noteSaving} className="rounded-lg bg-primary px-3 py-1.5 text-xs font-semibold text-dark disabled:opacity-50">{noteSaving ? ts("保存中...") : ts("保存")}</button>
                                <button type="button" onClick={() => { setEditingChild(null); setNoteError(""); }} className="rounded-lg px-3 py-1.5 text-xs text-gray-500 hover:bg-gray-100 dark:hover:bg-white/10">{ts("取消")}</button>
                                <span className="ml-auto text-[11px] tabular-nums text-gray-400">{Array.from(noteDraft).length}/200</span>
                              </div>
                            </form>
                          ) : (
                            <button type="button" onClick={() => startEditingNote(child)} className="group block w-full min-w-48 rounded-lg px-2 py-1.5 text-left transition hover:bg-gray-100 dark:hover:bg-white/10">
                              <span className={`block truncate ${child.note ? "text-gray-700 dark:text-gray-200" : "text-primary"}`}>{child.note || ts("添加备注")}</span>
                              {child.note && <span className="mt-0.5 block text-[11px] text-gray-400 group-hover:text-gray-500">{ts("点击编辑备注")}</span>}
                            </button>
                          )}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              )}
            </div>
          </div>
        </div>
      )}

      {withdrawOpen && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/40 p-4" onClick={() => { setWithdrawOpen(false); setWithdrawError(""); }}>
          <form onSubmit={submitWithdrawal} className="w-full max-w-md rounded-2xl bg-white p-6 text-gray-900 shadow-xl dark:border dark:border-white/10 dark:bg-gray-950 dark:text-gray-100" onClick={(e) => e.stopPropagation()}>
            <h3 className="mb-4 font-semibold">{ts("申请提现")}</h3>
            <div className="space-y-3">
              <select value={method} onChange={(e) => setMethod(e.target.value as typeof method)} className="w-full rounded-xl border border-gray-200 bg-white px-3 py-2.5 text-sm text-gray-900 outline-none focus:border-primary dark:border-white/10 dark:bg-gray-900 dark:text-gray-100 dark:[color-scheme:dark]">
                <option value="alipay">{ts("支付宝")}</option>
                <option value="wechat">{ts("微信")}</option>
                <option value="bank">{ts("银行卡")}</option>
                <option value="paypal">PayPal</option>
              </select>
              <input type="number" min="0.01" step="0.01" value={amount} onChange={(e) => setAmount(e.target.value)} placeholder={ts("提现金额")} required className="w-full rounded-xl border border-gray-200 bg-white px-3 py-2.5 text-sm text-gray-900 outline-none placeholder:text-gray-400 focus:border-primary dark:border-white/10 dark:bg-gray-900 dark:text-gray-100 dark:placeholder:text-gray-500" />
              <input value={accountName} onChange={(e) => setAccountName(e.target.value)} placeholder={ts("收款人姓名")} required className="w-full rounded-xl border border-gray-200 bg-white px-3 py-2.5 text-sm text-gray-900 outline-none placeholder:text-gray-400 focus:border-primary dark:border-white/10 dark:bg-gray-900 dark:text-gray-100 dark:placeholder:text-gray-500" />
              <input value={accountNo} onChange={(e) => setAccountNo(e.target.value)} placeholder={ts("账号 / 手机号 / PayPal 邮箱")} required className="w-full rounded-xl border border-gray-200 bg-white px-3 py-2.5 text-sm text-gray-900 outline-none placeholder:text-gray-400 focus:border-primary dark:border-white/10 dark:bg-gray-900 dark:text-gray-100 dark:placeholder:text-gray-500" />
              {method === "bank" && <input value={bankName} onChange={(e) => setBankName(e.target.value)} placeholder={ts("开户行")} className="w-full rounded-xl border border-gray-200 bg-white px-3 py-2.5 text-sm text-gray-900 outline-none placeholder:text-gray-400 focus:border-primary dark:border-white/10 dark:bg-gray-900 dark:text-gray-100 dark:placeholder:text-gray-500" />}
              {withdrawError && <p className="rounded-xl bg-red-50 px-3 py-2 text-sm text-red-600 dark:bg-red-500/10 dark:text-red-300">{withdrawError}</p>}
            </div>
            <div className="mt-5 flex gap-2">
              <button type="submit" className="flex-1 rounded-xl bg-primary py-2.5 text-sm font-semibold text-dark">{ts("提交")}</button>
              <button type="button" onClick={() => { setWithdrawOpen(false); setWithdrawError(""); }} className="flex-1 rounded-xl border border-gray-200 py-2.5 text-sm text-gray-700 hover:bg-gray-50 dark:border-white/10 dark:text-gray-200 dark:hover:bg-white/5">{ts("取消")}</button>
            </div>
          </form>
        </div>
      )}

      <RechargeModal open={showRecharge} onClose={() => setShowRecharge(false)} onSuccess={load} />
    </div>
  );
}

function Info({ label, value }: { label: string; value: string }) {
  return (
    <div className="rounded-xl bg-gray-50 px-3 py-2">
      <div className="text-[11px] text-gray-400">{label}</div>
      <div className="mt-0.5 truncate text-gray-900">{value}</div>
    </div>
  );
}

function TransactionList({ items, cash }: { items: WalletTransaction[]; cash?: boolean }) {
  const { ts, td, locale } = useI18n();
  const isZh = locale.toLowerCase().startsWith("zh");
  return (
    <div className="soft-card divide-y">
      {items.length === 0 ? (
        <div className="p-6 text-center text-sm text-gray-400">{ts("暂无记录")}</div>
      ) : (
        items.map((tx) => {
          const localizedType = TX_LABELS[tx.type] ? td(`wallet.tx.${tx.type}`, ts(TX_LABELS[tx.type])) : "";
          const label = tx.display_name || (!isZh && localizedType ? localizedType : tx.remark || localizedType || tx.type);
          return (
          <div key={tx.id} className="flex items-center justify-between gap-3 px-5 py-4">
            <div className="min-w-0 flex-1">
              <div className="break-words text-sm font-medium">{label}</div>
              <div className="mt-0.5 text-xs text-gray-400">{new Date(tx.created_at).toLocaleString(locale, { hour12: false })}</div>
            </div>
            <div className={`text-sm font-semibold ${tx.direction === "in" ? "text-primary" : "text-gray-700"}`}>
              {tx.direction === "in" ? "+" : "-"}
              {cash ? "¥" : ""}
              {tx.amount.toFixed(cash ? 2 : 4)}
            </div>
          </div>
          );
        })
      )}
    </div>
  );
}

function ListPager({ page, total, pageSize, onPage }: { page: number; total: number; pageSize: number; onPage: (page: number) => void }) {
  const { ts } = useI18n();
  const pages = Math.max(1, Math.ceil(total / pageSize));
  if (pages <= 1) return null;
  return (
    <div className="mt-3 flex items-center justify-end gap-2 text-sm">
      <button type="button" disabled={page <= 1} onClick={() => onPage(page - 1)} className="rounded-lg border px-3 py-1 disabled:opacity-40">{ts("上一页")}</button>
      <span className="text-gray-500">{page} / {pages}</span>
      <button type="button" disabled={page >= pages} onClick={() => onPage(page + 1)} className="rounded-lg border px-3 py-1 disabled:opacity-40">{ts("下一页")}</button>
    </div>
  );
}

function WithdrawalList({ items, locale }: { items: WithdrawalRequest[]; locale: string }) {
  const { ts } = useI18n();
  return (
    <div className="soft-card divide-y">
      {items.length === 0 ? (
        <div className="p-6 text-center text-sm text-gray-400">{ts("暂无提现记录")}</div>
      ) : (
        items.map((w) => (
          <div key={w.id} className="flex items-center justify-between gap-3 px-5 py-4">
            <div>
              <div className="text-sm font-medium">{ts(METHOD_LABELS[w.method] || w.method)} · ¥{w.amount.toFixed(2)}</div>
              <div className="mt-0.5 text-xs text-gray-400">{new Date(w.created_at).toLocaleString(locale, { hour12: false })}</div>
              {w.admin_note && <div className="mt-1 text-xs text-gray-500">{w.admin_note}</div>}
            </div>
            <span className="whitespace-nowrap rounded-full bg-gray-100 px-2 py-1 text-xs text-gray-600">{withdrawalStatusLabel(w.status, locale)}</span>
          </div>
        ))
      )}
    </div>
  );
}
