"use client";

import type { ReactNode } from "react";
import { useI18n } from "@/i18n/I18nProvider";

export function Card({ title, actions, children }: { title?: ReactNode; actions?: ReactNode; children: ReactNode }) {
  return (
    <section className="rounded-2xl border border-gray-200 bg-white p-5 dark:border-white/10 dark:bg-white/[0.03]">
      {(title || actions) && (
        <div className="mb-4 flex flex-wrap items-center justify-between gap-2">
          {title ? <h2 className="text-base font-semibold text-gray-900 dark:text-gray-100">{title}</h2> : <span />}
          {actions}
        </div>
      )}
      {children}
    </section>
  );
}

export function Table({ head, rows, empty }: { head: ReactNode[]; rows: ReactNode[][]; empty?: string }) {
  const { td } = useI18n();
  return (
    <div className="overflow-x-auto">
      <table className="w-full min-w-[560px] text-left text-sm">
        <thead>
          <tr className="border-b border-gray-100 text-xs text-gray-500 dark:border-white/10 dark:text-gray-400">
            {head.map((h, i) => (
              <th key={i} className="whitespace-nowrap px-3 py-2 font-medium">
                {h}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.length === 0 ? (
            <tr>
              <td colSpan={head.length} className="px-3 py-8 text-center text-gray-400">
                {empty || td("partner.empty", "暂无数据")}
              </td>
            </tr>
          ) : (
            rows.map((cells, i) => (
              <tr key={i} className="border-b border-gray-50 last:border-0 dark:border-white/5">
                {cells.map((c, j) => (
                  <td key={j} className="whitespace-nowrap px-3 py-2.5 text-gray-700 dark:text-gray-200">
                    {c}
                  </td>
                ))}
              </tr>
            ))
          )}
        </tbody>
      </table>
    </div>
  );
}

export function Pager({ page, pageSize, total, onPage }: { page: number; pageSize: number; total: number; onPage: (p: number) => void }) {
  const { td } = useI18n();
  const pages = Math.max(1, Math.ceil(total / pageSize));
  if (pages <= 1) return null;
  return (
    <div className="mt-3 flex items-center justify-end gap-2 text-sm text-gray-500">
      <button type="button" disabled={page <= 1} onClick={() => onPage(page - 1)} className="rounded-lg border px-3 py-1 disabled:opacity-40 dark:border-white/10">
        {td("partner.prev", "上一页")}
      </button>
      <span>
        {page} / {pages}
      </span>
      <button type="button" disabled={page >= pages} onClick={() => onPage(page + 1)} className="rounded-lg border px-3 py-1 disabled:opacity-40 dark:border-white/10">
        {td("partner.next", "下一页")}
      </button>
    </div>
  );
}

export function Badge({ tone, children }: { tone: "green" | "gray" | "amber" | "red" | "blue"; children: ReactNode }) {
  const cls = {
    green: "bg-green-50 text-green-600 dark:bg-green-500/10 dark:text-green-300",
    gray: "bg-gray-100 text-gray-500 dark:bg-white/10 dark:text-gray-400",
    amber: "bg-amber-50 text-amber-600 dark:bg-amber-500/10 dark:text-amber-300",
    red: "bg-red-50 text-red-600 dark:bg-red-500/10 dark:text-red-300",
    blue: "bg-blue-50 text-blue-600 dark:bg-blue-500/10 dark:text-blue-300",
  }[tone];
  return <span className={`inline-block rounded-full px-2 py-0.5 text-xs ${cls}`}>{children}</span>;
}

export function Modal({ title, onClose, children, wide }: { title: ReactNode; onClose: () => void; children: ReactNode; wide?: boolean }) {
  const { td } = useI18n();
  return (
    <div role="dialog" aria-modal="true" className="fixed inset-0 z-50 flex items-center justify-center bg-black/40 p-4" onClick={onClose}>
      <div
        className={`flex max-h-[86vh] w-full ${wide ? "max-w-5xl" : "max-w-md"} flex-col overflow-hidden rounded-2xl bg-white text-gray-900 shadow-xl dark:border dark:border-white/10 dark:bg-gray-950 dark:text-gray-100`}
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-center justify-between border-b border-gray-100 px-5 py-3 dark:border-white/10">
          <h3 className="font-semibold">{title}</h3>
          <button type="button" onClick={onClose} className="text-sm text-gray-500 hover:text-gray-800 dark:hover:text-gray-200">
            {td("partner.close", "关闭")}
          </button>
        </div>
        <div className="overflow-y-auto p-5">{children}</div>
      </div>
    </div>
  );
}

export const inputCls = "rounded-xl border border-gray-200 bg-white px-3 py-2 text-sm focus:border-primary focus:outline-none dark:border-white/10 dark:bg-white/5";
export const btnCls = "rounded-xl bg-primary px-4 py-2 text-sm font-medium text-white disabled:opacity-50";
export const linkBtnCls = "text-sm text-primary hover:underline disabled:opacity-40";
