"use client";

import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { ArrowRight, BellRing, ChevronRight, Megaphone, Pencil, Send, Trash2, X } from "lucide-react";
import {
  bannerPalette,
  bindBannerTitle,
  safeAnnouncementHref,
  validBannerColor,
  type Announcement,
  type BannerStyle,
  type UniversalForm,
} from "@starai/shared-types";
import { adminApi } from "@/lib/api";
import { AdminPagination } from "@/components/AdminPagination";
import {
  action,
  Field,
  Feedback,
  formatTime,
  input,
  message,
  panel,
  primary,
  secondary,
  Toggle,
  useRequest,
} from "@/components/forms/ui";
import { localTime } from "@/lib/forms";

type Editor = Omit<Announcement, "id" | "created_at" | "is_published">;
const empty: Editor = {
  title: "",
  content: "",
  kind: "normal",
  target_type: "none",
  level: "info",
  open_mode: "auto",
  placements: ["home", "workbench"],
  priority: 0,
  banner_style: {},
};
const kinds = { normal: "普通公告", forced: "强制弹窗", banner: "横幅广告" };
const levels = { info: "信息", success: "成功", warning: "警告" };
const availability = {
  draft: "草稿",
  upcoming: "未开始",
  open: "报名中",
  ended: "已截止",
  full: "已满额",
  paused: "暂停",
  archived: "已归档",
};
const colors = { start: "起始背景", end: "结束背景", text: "正文", button: "按钮", button_text: "按钮文字" };
const pageSize = 10;

function status(a: Announcement) {
  if (!a.is_published) return "未发布";
  if (a.delivery_paused) return "已停投";
  if (a.starts_at && Date.parse(a.starts_at) > Date.now()) return "待开始";
  if (a.ends_at && Date.parse(a.ends_at) <= Date.now()) return "已结束";
  return a.kind === "banner" ? "投放中" : "已发布";
}

function BannerEditor({ form, update }: { form: Editor; update: (patch: Partial<Editor>) => void }) {
  const [dark, setDark] = useState(false);
  const [mobile, setMobile] = useState(false);
  const title = useRef<HTMLSpanElement>(null);
  useLayoutEffect(() => {
    if (title.current) return bindBannerTitle(title.current).disconnect;
  }, [form.title]);
  const style = form.banner_style || {};
  const palette = bannerPalette(style, dark);
  const customize = (key: keyof BannerStyle, value?: string) => {
    const copy = { ...style, [key]: value };
    if (!value) delete copy[key];
    update({ banner_style: copy });
  };
  const colorInput = (key: keyof BannerStyle, label: string, fallback: string) => (
    <div key={key} className="flex flex-wrap items-center gap-2">
      <label className="flex items-center gap-2 text-xs text-gray-600">
        {label}
        <input
          aria-label={label + "取色"}
          type="color"
          className="h-8 w-10 cursor-pointer rounded-lg border bg-white p-1"
          value={validBannerColor(style[key]) ? style[key] : fallback}
          onChange={(e) => customize(key, e.target.value)}
        />
      </label>
      <input
        className={input + " max-w-28 font-mono"}
        aria-label={label + "色值"}
        placeholder="自动"
        maxLength={7}
        value={style[key] || ""}
        onChange={(e) => customize(key, e.target.value)}
      />
      {style[key] && (
        <button type="button" className={action} onClick={() => customize(key)}>
          自动
        </button>
      )}
    </div>
  );
  return (
    <div className="space-y-4 rounded-2xl border border-gray-200 p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="font-medium">横幅预览</span>
        <div className="flex gap-4">
          <Toggle label="深色" checked={dark} onChange={setDark} />
          <Toggle label="手机" checked={mobile} onChange={setMobile} />
        </div>
      </div>
      <div className={"rounded-xl p-3 " + (dark ? "bg-gray-950" : "bg-[#EEF1F6]")}>
        <div
          className={
            "mx-auto flex min-h-11 items-center gap-3 border-b px-3 py-1 text-sm " + (mobile ? "max-w-[375px]" : "")
          }
          style={{ background: palette.background, color: palette.text, borderColor: palette.border }}
        >
          <Megaphone size={16} className="shrink-0" />
          <div className="flex min-w-0 flex-1 items-center justify-center gap-2">
            <span className="min-w-0 overflow-hidden whitespace-nowrap font-medium leading-[18px] motion-reduce:overflow-x-auto">
              <span className="block w-max" ref={title}>{form.title || "在上方填写横幅文案"}</span>
            </span>
            {form.target_type !== "none" && (
              <span
                className="inline-flex max-w-[42%] shrink-0 items-center rounded-full px-2 py-1 text-xs font-semibold"
                style={{ background: palette.button, color: palette.buttonText }}
              >
                <span className="truncate">
                  {form.action_label || (form.target_type === "form" && !form.form_closed ? "立即报名" : "查看详情")}
                </span>
                <ChevronRight size={14} />
              </span>
            )}
          </div>
          <X className="shrink-0" size={16} />
        </div>
      </div>
      {palette.adjusted && (
        <p className="text-xs text-amber-700">所选颜色对比度不足，已自动调整文字或背景，前台使用预览效果。</p>
      )}
      <div className="flex flex-wrap items-center gap-3">
        {["#12D6A3", "#4F7CFF", "#FFB020", "#A78BFA", "#FB7185"].map((accent) => (
          <button
            key={accent}
            type="button"
            aria-label={"使用 " + accent}
            className={
              "size-6 rounded-full ring-offset-2 " +
              ((style.accent || "#12D6A3") === accent ? "ring-2 ring-gray-800" : "")
            }
            style={{ background: accent }}
            onClick={() => update({ banner_style: { accent } })}
          />
        ))}
        {colorInput("accent", "主题色", "#12D6A3")}
        <button type="button" className={action} onClick={() => update({ banner_style: {} })}>
          恢复站点默认色
        </button>
      </div>
      <details>
        <summary className="cursor-pointer text-sm text-gray-600">高级配色</summary>
        <div className="mt-3 grid gap-3 xl:grid-cols-2">
          {(Object.keys(colors) as (keyof typeof colors)[]).map((key) =>
            colorInput(
              key,
              colors[key],
              key === "text" || key === "button_text" ? "#111827" : key === "button" ? "#12D6A3" : "#EEF1F6",
            ),
          )}
        </div>
      </details>
    </div>
  );
}

function FormPicker({ form, update }: { form: Editor; update: (patch: Partial<Editor>) => void }) {
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState("");
  useEffect(() => {
    const t = setTimeout(() => setFilter(query), 200);
    return () => clearTimeout(t);
  }, [query]);
  const list = useRequest<{ items: UniversalForm[] }>("/forms?page_size=100&q=" + encodeURIComponent(filter));
  const selected = useRequest<UniversalForm>(form.form_id ? "/forms/" + form.form_id : "");
  const options = (list.data?.items || []).filter((o) => o.version > 0 && o.status !== "archived");
  if (selected.data && !options.some((o) => o.id === selected.data?.id)) options.unshift(selected.data);
  const f = selected.data;
  return (
    <div className="space-y-2">
      <div className="grid gap-2 xl:grid-cols-[minmax(120px,1fr)_2fr]">
        <input
          className={input}
          type="search"
          placeholder="搜索表单"
          aria-label="搜索表单"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
        />
        <select
          className={input}
          aria-label="选择已发布表单"
          value={form.form_id || ""}
          onChange={(e) => {
            const row = options.find((o) => o.id === Number(e.target.value));
            update({
              form_id: row?.id,
              form_closed: row?.availability !== "open",
              title: form.title || row?.title || "",
            });
          }}
        >
          <option value="">请选择已发布表单</option>
          {options.map((o) => (
            <option key={o.id} value={o.id}>
              {o.title} · {availability[o.availability]} · {o.submission_count}/{o.capacity || "不限"}
            </option>
          ))}
        </select>
      </div>
      <Feedback error={selected.error || list.error} />
      {f && (
        <div className="flex flex-wrap gap-3 text-xs text-gray-500">
          <span>/f/{f.code}</span>
          <span>{availability[f.availability]}</span>
          {f.ends_at && <span>截止 {formatTime(f.ends_at)}</span>}
          {form.kind === "banner" && f.ends_at && (
            <button type="button" className={action} onClick={() => update({ ends_at: f.ends_at })}>
              采用报名截止时间
            </button>
          )}
        </div>
      )}
    </div>
  );
}

export default function AnnouncementsPage() {
  const [version, setVersion] = useState(0);
  const { data, error: loadError, loading } = useRequest<{ items: Announcement[] }>("/announcements", version);
  const [form, setForm] = useState<Editor>(empty);
  const [editing, setEditing] = useState<number>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [note, setNote] = useState("");
  const [kind, setKind] = useState("");
  const [page, setPage] = useState(1);
  const update = (patch: Partial<Editor>) => setForm((prev) => ({ ...prev, ...patch }));
  const reset = () => {
    setForm(empty);
    setEditing(undefined);
  };
  const banner = form.kind === "banner";
  const items = (data?.items || []).filter((a) => !kind || a.kind === kind);
  const current = Math.min(page, Math.max(1, Math.ceil(items.length / pageSize)));
  useEffect(() => {
    const id = Number(new URLSearchParams(window.location.search).get("form_id"));
    if (!id) return;
    const ac = new AbortController();
    adminApi<UniversalForm>("/forms/" + id, { signal: ac.signal })
      .then((f) => {
        if (!ac.signal.aborted)
          setForm({
            ...empty,
            kind: "banner",
            title: f.title + "开放报名",
            target_type: "form",
            form_id: f.id,
            form_closed: f.availability !== "open",
          });
      })
      .catch((e) => {
        if (!ac.signal.aborted) setError(message(e));
      });
    return () => ac.abort();
  }, []);

  async function mutate(path: string, method: string, body: unknown, success: string, clear = false) {
    if (busy) return;
    setBusy(true);
    setError("");
    setNote("");
    try {
      await adminApi("/announcements" + path, { method, body: body === undefined ? undefined : JSON.stringify(body) });
      setVersion((v) => v + 1);
      setNote(success);
      if (clear) {
        reset();
        setKind("");
        setPage(1);
        window.history.replaceState(null, "", "/admin/announcements");
      }
    } catch (e) {
      setError(message(e));
    } finally {
      setBusy(false);
    }
  }

  function save(publish: boolean) {
    setError("");
    setNote("");
    if (!form.title.trim() || (!banner && !form.content.trim())) return setError("请填写标题和必要的正文");
    if (form.target_type === "form" && !form.form_id) return setError("请选择关联表单");
    if (form.target_type === "url" && !safeAnnouncementHref(form.target_url?.trim()))
      return setError("请输入站内绝对路径或 HTTPS 地址");
    if (banner && !form.placements?.length) return setError("至少选择一个投放位置");
    if (banner && Object.values(form.banner_style || {}).some((color) => !validBannerColor(color)))
      return setError("颜色格式应为 #RRGGBB");
    if (banner && form.starts_at && form.ends_at && Date.parse(form.starts_at) >= Date.parse(form.ends_at))
      return setError("投放结束时间必须晚于开始时间");
    const paused = !!(publish && banner && form.delivery_paused);
    const payload = {
      ...form,
      is_published: publish,
      is_forced: form.kind === "forced",
      delivery_paused: paused,
      starts_at: (banner && form.starts_at) || null,
      ends_at: (banner && form.ends_at) || null,
    };
    void mutate(
      editing ? "/" + editing : "",
      editing ? "PATCH" : "POST",
      payload,
      paused ? "已保存，横幅仍处于停投状态" : publish ? "已保存并发布" : "已保存为草稿",
      true,
    );
  }

  return (
    <div className="space-y-5">
      <div>
        <h1 className="text-2xl font-bold text-gray-950">公告管理</h1>
        <p className="mt-1 text-sm text-gray-500">管理平台公告、登录后的弹窗与首页或工作台的活动横幅。</p>
      </div>
      <section className={panel + " space-y-5 p-5"}>
        <h2 className="flex items-center gap-2 font-semibold">
          <Megaphone size={18} />
          {editing ? "编辑公告" : "新建公告"}
        </h2>
        <div className="flex flex-wrap gap-2">
          {(Object.keys(kinds) as Editor["kind"][]).map((k) => (
            <button
              type="button"
              key={k}
              aria-pressed={k === form.kind}
              className={k === form.kind ? primary : secondary}
              onClick={() => update({ kind: k })}
            >
              {k === "forced" && <BellRing size={15} />}
              {kinds[k]}
            </button>
          ))}
        </div>
        <div className="grid gap-5 xl:grid-cols-[minmax(0,1fr)_280px]">
          <div className="min-w-0 space-y-4">
            <Field title={banner ? "横幅文案（必填）" : "公告标题（必填）"}>
              <input
                className={input}
                maxLength={256}
                value={form.title}
                onChange={(e) => update({ title: e.target.value })}
                placeholder={banner ? "建议 32 字以内，超出一行时自动向左滚动" : "公告标题"}
              />
            </Field>
            <Field title={banner ? "活动说明（选填，展示在公告列表）" : "公告正文（必填）"}>
              <textarea
                className={input}
                rows={banner ? 2 : 5}
                value={form.content}
                onChange={(e) => update({ content: e.target.value })}
              />
            </Field>
            <Field title="跳转目标">
              <select
                className={input}
                value={form.target_type}
                onChange={(e) => update({ target_type: e.target.value as Editor["target_type"] })}
              >
                <option value="none">不跳转</option>
                <option value="form">关联万能表单</option>
                <option value="url">指定 URL</option>
              </select>
            </Field>
            {form.target_type === "form" && <FormPicker form={form} update={update} />}
            {form.target_type === "url" && (
              <input
                className={input}
                aria-label="指定 URL"
                placeholder="/app/gallery 或 https://example.com"
                value={form.target_url || ""}
                onChange={(e) => update({ target_url: e.target.value })}
              />
            )}
            {form.target_type !== "none" && (
              <div className="grid gap-3 md:grid-cols-2">
                <Field title="行动文字">
                  <input
                    className={input}
                    maxLength={32}
                    placeholder={form.target_type === "form" ? "立即报名" : "查看详情"}
                    value={form.action_label || ""}
                    onChange={(e) => update({ action_label: e.target.value })}
                  />
                </Field>
                <Field title="打开方式">
                  <select
                    className={input}
                    value={form.open_mode}
                    onChange={(e) => update({ open_mode: e.target.value as Editor["open_mode"] })}
                  >
                    <option value="auto">自动（工作台和外链新窗口）</option>
                    <option value="same">当前窗口</option>
                    <option value="new">新窗口</option>
                  </select>
                </Field>
              </div>
            )}
            {banner && <BannerEditor form={form} update={update} />}
          </div>
          <aside className="space-y-4 rounded-2xl bg-gray-50 p-4">
            <Field title="公告级别">
              <select
                className={input}
                value={form.level}
                onChange={(e) => update({ level: e.target.value as Editor["level"] })}
              >
                {Object.entries(levels).map(([k, v]) => (
                  <option key={k} value={k}>
                    {v}
                  </option>
                ))}
              </select>
            </Field>
            {banner ? (
              <>
                <div className="flex flex-wrap gap-3">
                  {(["home", "workbench"] as const).map((p) => (
                    <Toggle
                      key={p}
                      label={p === "home" ? "首页" : "工作台"}
                      checked={form.placements?.includes(p)}
                      onChange={(on) =>
                        update({
                          placements: on ? [...(form.placements || []), p] : form.placements?.filter((v) => v !== p),
                        })
                      }
                    />
                  ))}
                </div>
                <Field title="优先级（数字越大越靠前）">
                  <input
                    type="number"
                    className={input}
                    min={0}
                    max={9999}
                    value={form.priority ?? 0}
                    onChange={(e) => update({ priority: Number(e.target.value) })}
                  />
                </Field>
                {(["starts_at", "ends_at"] as const).map((k) => (
                  <Field key={k} title={k === "starts_at" ? "投放开始（默认立即）" : "投放结束（默认不限）"}>
                    <input
                      type="datetime-local"
                      className={input}
                      value={localTime(form[k])}
                      onChange={(e) =>
                        update({ [k]: e.target.value ? new Date(e.target.value).toISOString() : undefined })
                      }
                    />
                  </Field>
                ))}
                <p className="text-xs leading-5 text-gray-500">
                  时间按 {Intl.DateTimeFormat().resolvedOptions().timeZone}{" "}
                  设置。用户关闭仅本次访问有效，重新打开站点后仍会展示。表单截止不会自动停投。
                </p>
                <p className="rounded-xl bg-emerald-50 p-3 text-xs leading-5 text-emerald-800">
                  发布横幅不会自动推送到通知铃铛。多条横幅每 5 秒自动轮换，长文案滚动完再切换。
                </p>
              </>
            ) : (
              <p className="text-sm leading-6 text-gray-600">
                {form.kind === "forced" ? "发布后自动弹窗，用户确认后不再重复展示。" : "发布后展示在用户公告列表。"}
                首次发布会同步推送到通知铃铛。
              </p>
            )}
          </aside>
        </div>
        <div className="flex flex-wrap gap-3 border-t pt-4">
          <button className={primary} disabled={busy} onClick={() => save(true)}>
            <Send size={15} />
            {editing
              ? banner && form.delivery_paused
                ? "保存并保持停投"
                : "保存并发布"
              : banner
                ? "发布横幅"
                : "发布公告"}
          </button>
          <button className={secondary} disabled={busy} onClick={() => save(false)}>
            存为草稿
          </button>
          {editing && (
            <button className={secondary} onClick={reset}>
              取消编辑
            </button>
          )}
        </div>
      </section>
      <Feedback error={error || loadError} note={note} />
      <section className={panel + " overflow-hidden p-5"}>
        <div className="mb-4 flex items-center justify-between gap-3">
          <h2 className="font-semibold">公告列表</h2>
          <select
            className={input + " max-w-40"}
            aria-label="筛选公告类型"
            value={kind}
            onChange={(e) => {
              setKind(e.target.value);
              setPage(1);
            }}
          >
            <option value="">全部类型</option>
            {Object.entries(kinds).map(([key, v]) => (
              <option key={key} value={key}>
                {v}
              </option>
            ))}
          </select>
        </div>
        <div className="overflow-x-auto">
          <table className="w-full text-left text-sm">
            <thead className="whitespace-nowrap bg-gray-50 text-gray-500">
              <tr>
                {["标题与目标", "类型", "状态", "创建时间", "操作"].map((v) => (
                  <th key={v} className="px-3 py-3">
                    {v}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody className="divide-y">
              {items.slice((current - 1) * pageSize, current * pageSize).map((a) => {
                const active = ["投放中", "已发布"].includes(status(a));
                const change = (patch: Partial<Announcement>) =>
                  void mutate("/" + a.id, "PATCH", patch, "状态已更新", a.id === editing);
                return (
                  <tr key={a.id} className="hover:bg-gray-50/70">
                    <td className="max-w-[300px] p-3">
                      <div className="line-clamp-2 break-words font-medium">{a.title}</div>
                      <div className="mt-1 flex items-center gap-1 truncate text-xs text-gray-500">
                        {a.target_type !== "none" && <ArrowRight size={13} />}
                        <span className="truncate">{a.form_title || a.target_url || a.content}</span>
                      </div>
                      {a.form_closed && <div className="mt-1 text-xs text-amber-700">关联表单当前不可报名</div>}
                    </td>
                    <td className="whitespace-nowrap p-3">{kinds[a.kind]}</td>
                    <td className="whitespace-nowrap p-3">
                      <span className={active ? "text-emerald-700" : "text-gray-500"}>{status(a)}</span>
                    </td>
                    <td className="whitespace-nowrap p-3 text-xs text-gray-500">{formatTime(a.created_at)}</td>
                    <td className="min-w-48 p-3">
                      <div className="flex flex-wrap gap-3">
                        <button
                          className={action}
                          disabled={busy}
                          onClick={() => {
                            setForm(a);
                            setEditing(a.id);
                            setError("");
                            setNote("");
                            window.scrollTo({ top: 0 });
                          }}
                        >
                          <Pencil size={13} />
                          编辑
                        </button>
                        {a.kind === "banner" && a.is_published && (
                          <button
                            disabled={busy}
                            className={action}
                            onClick={() => change({ delivery_paused: !a.delivery_paused })}
                          >
                            {a.delivery_paused ? "恢复投放" : "停止投放"}
                          </button>
                        )}
                        <button
                          className={action}
                          disabled={busy}
                          onClick={() => change({ is_published: !a.is_published, delivery_paused: false })}
                        >
                          {a.is_published ? "下架" : "发布"}
                        </button>
                        {active && (
                          <button
                            disabled={busy}
                            className={action}
                            onClick={() => {
                              if (confirm("确定推送到所有用户的通知铃铛？上次推送时间 " + formatTime(a.last_pushed_at)))
                                void mutate("/" + a.id + "/push-notifications", "POST", {}, "通知已推送");
                            }}
                          >
                            推送通知
                          </button>
                        )}
                        <button
                          disabled={busy}
                          className="inline-flex items-center gap-1 text-xs text-red-600"
                          onClick={() => {
                            if (confirm("确定删除「" + a.title + "」？"))
                              void mutate("/" + a.id, "DELETE", undefined, "已删除", a.id === editing);
                          }}
                        >
                          <Trash2 size={13} />
                          删除
                        </button>
                      </div>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
          {!items.length && (
            <p className="py-8 text-center text-sm text-gray-400">{loading ? "正在加载…" : "暂无公告"}</p>
          )}
        </div>
        <AdminPagination page={current} total={items.length} pageSize={pageSize} onPageChange={setPage} />
      </section>
    </div>
  );
}
