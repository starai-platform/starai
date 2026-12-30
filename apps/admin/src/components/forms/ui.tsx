import { useEffect, useRef, useState } from "react";
import { X } from "lucide-react";
import { adminApi } from "@/lib/api";

export const panel = "rounded-2xl border border-gray-200 bg-white shadow-sm";
export const input =
  "min-w-0 w-full rounded-xl border border-gray-200 bg-white px-3 py-2 text-sm font-normal text-gray-900 focus:border-primary focus:outline-none focus:ring-2 focus:ring-primary/15 disabled:bg-gray-50 disabled:text-gray-500";
const base =
  "inline-flex items-center justify-center gap-1.5 whitespace-nowrap rounded-xl px-3 py-2 text-sm font-medium transition disabled:cursor-not-allowed disabled:opacity-40";
export const primary = base + " bg-gray-950 text-white hover:bg-gray-800";
export const secondary = base + " border border-gray-200 bg-white text-gray-700 hover:bg-gray-50";
export const action =
  "inline-flex items-center gap-1 whitespace-nowrap text-xs font-medium text-emerald-700 hover:underline disabled:opacity-40 disabled:no-underline";
export const iconButton = "rounded-lg p-1.5 text-gray-500 hover:bg-gray-100 hover:text-gray-950 disabled:opacity-30";
export const message = (e: unknown) => (e instanceof Error ? e.message : "操作失败，请稍后再试");
export const formatTime = (s?: string | null) =>
  s ? new Date(s).toLocaleString("zh-CN", { hour12: false, dateStyle: "short", timeStyle: "short" }) : "—";

export function Feedback({ error, note }: { error?: string; note?: string }) {
  if (error)
    return (
      <p role="alert" className="rounded-xl bg-rose-50 px-3 py-2 text-sm text-rose-700">
        {error}
      </p>
    );
  if (note)
    return (
      <p role="status" className="rounded-xl bg-emerald-50 px-3 py-2 text-sm text-emerald-800">
        {note}
      </p>
    );
  return null;
}

export function Field({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <label className="grid min-w-0 gap-1.5 text-xs font-medium text-gray-600">
      {title}
      {children}
    </label>
  );
}

export function Toggle({
  label,
  checked,
  onChange,
  disabled,
}: {
  label: string;
  checked?: boolean;
  onChange: (v: boolean) => void;
  disabled?: boolean;
}) {
  return (
    <label className="flex items-center gap-2 text-sm text-gray-700">
      <input
        className="size-4 shrink-0 accent-emerald-600"
        type="checkbox"
        disabled={disabled}
        checked={!!checked}
        onChange={(e) => onChange(e.target.checked)}
      />
      {label}
    </label>
  );
}

export function Modal({ title, children, close }: { title: string; children: React.ReactNode; close: () => void }) {
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const el = ref.current!;
    el.showModal();
    return () => el.close();
  }, []);
  return (
    <dialog
      aria-label={title}
      ref={ref}
      onCancel={close}
      className="max-h-[90dvh] w-[min(800px,94vw)] max-w-none rounded-2xl bg-white text-gray-900 shadow-xl backdrop:bg-gray-950/45"
    >
      <div className="sticky top-0 z-10 flex items-center justify-between border-b border-gray-100 bg-white px-5 py-3">
        <h2 className="font-semibold">{title}</h2>
        <button className={iconButton} type="button" onClick={close} aria-label="关闭">
          <X size={18} />
        </button>
      </div>
      {children}
    </dialog>
  );
}

export function useRequest<T>(path: string, refresh = 0): { data?: T; error?: string; loading?: boolean } {
  const [result, setResult] = useState<{ key: string; data?: T; error?: string }>();
  const key = path + "#" + refresh;
  useEffect(() => {
    if (!path) return;
    const ac = new AbortController();
    adminApi<T>(path, { signal: ac.signal, cache: "no-store" }).then(
      (data) => {
        if (!ac.signal.aborted) setResult({ key, data });
      },
      (e) => {
        if (!ac.signal.aborted) setResult({ key, error: message(e) });
      },
    );
    return () => ac.abort();
  }, [path, key]);
  return result?.key === key ? result : { loading: !!path };
}
