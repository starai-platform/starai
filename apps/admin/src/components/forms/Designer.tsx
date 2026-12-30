"use client";

import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { useEffect, useRef, useState } from "react";
import {
  ArrowLeft,
  ArrowDown,
  ArrowUp,
  Check,
  Copy,
  Eye,
  GripVertical,
  Plus,
  Send,
  Trash2,
  Undo2,
  X,
} from "lucide-react";
import {
  bannerPalette,
  type FormBlock,
  type FormBlockType,
  type FormDesign,
  type UniversalForm,
} from "@starai/shared-types";
import { adminApi } from "@/lib/api";
import { block, duplicate, isDisplay, labels, move, template, templates, validate } from "@/lib/forms";
import { Feedback, iconButton, input, message, panel, primary, secondary, useRequest } from "./ui";
import { Preview, BlockPreview } from "./Preview";
import { PageSettings, Properties, RuleSettings } from "./Properties";

type Selection = "settings" | "rules" | string;
const components = Object.keys(labels) as FormBlockType[];
const templateHints = ["从头添加字段", "姓名、手机与备注", "服务意向与联系方式", "满意度与建议"];

export function Designer({ id }: { id?: string }) {
  const { data, error } = useRequest<UniversalForm>(id ? "/forms/" + encodeURIComponent(id) : "");
  const [initial, setInitial] = useState<FormDesign>();
  if (id && !data) return error ? <Feedback error={error} /> : <p>正在读取表单…</p>;
  if (!data?.draft && !initial)
    return (
      <div className="space-y-6">
        <div className="flex items-center gap-2">
          <Link className={iconButton} aria-label="返回表单管理" href="/admin/forms">
            <ArrowLeft size={18} />
          </Link>
          <h1 className="text-2xl font-bold text-gray-950">新建表单</h1>
        </div>
        <div className="grid gap-4 md:grid-cols-2 2xl:grid-cols-4">
          {templates.map((t, i) => (
            <button
              type="button"
              key={t}
              className={panel + " space-y-3 p-6 text-left transition hover:border-primary hover:shadow-md"}
              onClick={() => setInitial(template(t))}
            >
              <Plus className="rounded-xl bg-emerald-50 p-2 text-emerald-700" size={36} />
              <span className="block font-semibold">{t}</span>
              <span className="block text-sm text-gray-500">{templateHints[i]}</span>
            </button>
          ))}
        </div>
      </div>
    );
  return <Editor key={id || "new"} form={data} initial={data?.draft || initial!} />;
}

function summary(prev: FormDesign | undefined, next: FormDesign) {
  if (!prev) return "确认发布「" + next.title + "」？发布后可通过固定地址访问。";
  const removed = prev.blocks.filter((old) => !next.blocks.some((b) => b.id === old.id));
  const added = next.blocks.filter((b) => !prev.blocks.some((old) => b.id === old.id));
  const changed = next.blocks.filter((b) =>
    prev.blocks.some((old) => b.id === old.id && JSON.stringify(old) !== JSON.stringify(b)),
  );
  const details = [
    "确认将当前草稿发布为新版本？",
    `新增 ${added.length} 个组件，修改 ${changed.length} 个组件，移除 ${removed.length} 个组件。`,
    removed.length
      ? "移除后将不再收集「" + removed.map((b) => b.label || labels[b.type]).join("、") + "」，历史记录仍然保留。"
      : "",
    JSON.stringify(prev.rules) !== JSON.stringify(next.rules) ? "报名规则已调整，请确认名额及时间。" : "",
  ];
  return details.filter(Boolean).join("\n");
}

function Editor({ form, initial }: { form?: UniversalForm; initial: FormDesign }) {
  const router = useRouter();
  const query = useSearchParams();
  const [record, setRecord] = useState(form);
  const [history, setHistory] = useState([initial]);
  const [snapshot, setSnapshot] = useState(initial);
  const d = history[history.length - 1];
  const dirty = d !== snapshot || !record;
  const archived = record?.status === "archived";
  const locked = !!record?.submission_count;
  const [selection, setSelection] = useState<Selection>("settings");
  const [drawer, setDrawer] = useState(false);
  const [preview, setPreview] = useState(query.get("preview") === "1");
  const [error, setError] = useState("");
  const [note, setNote] = useState(query.get("saved") === "1" ? "表单已保存" : "");
  const [busy, setBusy] = useState(false);
  const [uploads, setUploads] = useState(0);
  const [drop, setDrop] = useState("");
  const dragging = useRef("");
  const selected = d.blocks.find((b) => b.id === selection);

  useEffect(() => {
    if (!dirty || archived) return;
    const unload = (e: BeforeUnloadEvent) => {
      e.preventDefault();
      e.returnValue = true;
    };
    const leave = (e: MouseEvent) => {
      if (e.button !== 0 || e.ctrlKey || e.shiftKey || e.metaKey) return;
      const anchor = e.target instanceof Element ? e.target.closest("a") : null;
      if (
        anchor &&
        anchor.target !== "_blank" &&
        anchor.href !== location.href &&
        !confirm("还有未保存的修改，确认离开？")
      ) {
        e.preventDefault();
        e.stopPropagation();
      }
    };
    window.addEventListener("beforeunload", unload);
    document.addEventListener("click", leave, true);
    return () => {
      window.removeEventListener("beforeunload", unload);
      document.removeEventListener("click", leave, true);
    };
  }, [dirty, archived]);

  function update(fn: (old: FormDesign) => FormDesign) {
    setHistory((old) => [...old.slice(-39), fn(old[old.length - 1])]);
    setNote("");
    setError("");
  }
  const change = (patch: Partial<FormDesign>) => update((old) => ({ ...old, ...patch }));
  function choose(id: string) {
    setSelection(id);
    setDrawer(true);
  }
  function insert(b: FormBlock, index = d.blocks.length) {
    if (d.blocks.length >= 100 || (!isDisplay(b.type) && d.blocks.filter((v) => !isDisplay(v.type)).length >= 50)) {
      setError("已达到组件上限（最多 50 个输入字段，100 个组件）");
      return;
    }
    change({ blocks: [...d.blocks.slice(0, index), b, ...d.blocks.slice(index)] });
    choose(b.id);
    requestAnimationFrame(() => document.getElementById("field-" + b.id)?.scrollIntoView({ block: "center" }));
  }
  function remove(b: FormBlock) {
    if (locked && d.rules.unique_by.includes(b.id)) {
      setError("已有报名，不能移除去重字段");
      return;
    }
    change({
      blocks: d.blocks.filter((item) => item.id !== b.id),
      rules: { ...d.rules, unique_by: d.rules.unique_by.filter((id) => id !== b.id) },
    });
    if (b.id === selection) setSelection("settings");
  }
  async function save(publish: boolean) {
    setError("");
    setNote("");
    if (!d.title.trim()) {
      setError("请填写表单标题");
      choose("settings");
      return;
    }
    if (publish) {
      const issue = validate(d);
      if (issue) {
        setError(issue.message);
        choose(issue.id || "settings");
        return;
      }
      if (!confirm(summary(record?.published, d))) return;
    }
    setBusy(true);
    try {
      let saved = record;
      if (dirty || !saved) {
        saved = await adminApi<UniversalForm>(record ? "/forms/" + record.id : "/forms", {
          method: record ? "PATCH" : "POST",
          body: JSON.stringify({ draft: d, revision: record?.revision }),
        });
        setSnapshot(d);
        setRecord(saved);
      }
      if (publish) {
        saved = await adminApi<UniversalForm>("/forms/" + saved.id + "/publish", {
          method: "POST",
          body: JSON.stringify({ revision: saved.revision }),
        });
        setRecord(saved);
      }
      setNote(publish ? "已发布 V" + saved.version : "草稿已保存");
      if (!form) router.replace("/admin/forms/" + saved.id + "/edit?saved=1");
    } catch (e) {
      setError(message(e));
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="space-y-4">
      <div className="sticky top-0 z-20 space-y-2 bg-[#f3f5f9]/95 py-2 backdrop-blur">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex min-w-0 flex-wrap items-center gap-2">
            <Link className={iconButton} aria-label="返回表单管理" href="/admin/forms">
              <ArrowLeft size={18} />
            </Link>
            <h1 className="max-w-[16rem] truncate text-lg font-bold">{d.title || "新建表单"}</h1>
            <span className="text-xs text-gray-500">
              {archived
                ? "已归档"
                : dirty
                  ? "未保存"
                  : record?.version
                    ? "已保存 · 线上 V" + record.version
                    : "已存草稿"}
            </span>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <button
              type="button"
              className={secondary}
              disabled={history.length < 2 || busy}
              title="撤销"
              onClick={() => {
                setHistory((h) => h.slice(0, -1));
                setError("");
                setNote("");
              }}
            >
              <Undo2 size={15} />
            </button>
            <button type="button" className={secondary} onClick={() => setPreview(true)}>
              <Eye size={15} />
              预览
            </button>
            {!archived && (
              <>
                <button
                  type="button"
                  className={secondary}
                  disabled={busy || !dirty || uploads > 0}
                  onClick={() => save(false)}
                >
                  保存草稿
                </button>
                <button type="button" className={primary} disabled={busy || uploads > 0} onClick={() => save(true)}>
                  <Send size={15} />
                  {uploads ? "图片上传中…" : busy ? "处理中…" : record?.version ? "发布变更" : "发布表单"}
                </button>
              </>
            )}
          </div>
        </div>
        <Feedback error={error} note={note} />
        {record?.status === "published" && (
          <div className="flex flex-wrap gap-4 text-xs text-emerald-700">
            <Link href={"/admin/announcements?form_id=" + record.id}>创建横幅</Link>
            <Link href={"/admin/form-submissions?form_id=" + record.id}>报名数据</Link>
          </div>
        )}
      </div>
      <fieldset
        disabled={busy || archived}
        className="grid min-w-0 items-start gap-4 xl:grid-cols-[180px_minmax(0,1fr)_280px] 2xl:grid-cols-[200px_minmax(0,1fr)_300px]"
      >
        <div className={panel + " space-y-3 p-3 xl:sticky xl:top-32 xl:max-h-[calc(100dvh-9rem)] xl:overflow-y-auto"}>
          <div className="grid grid-cols-2 gap-1 xl:grid-cols-1">
            {(["settings", "rules"] as const).map((key, i) => (
              <button
                key={key}
                type="button"
                className={
                  secondary +
                  " aria-pressed:border-emerald-300 aria-pressed:bg-emerald-50 aria-pressed:text-emerald-800"
                }
                aria-pressed={selection === key}
                onClick={() => choose(key)}
              >
                {i ? "报名规则" : "页面设置"}
              </button>
            ))}
          </div>
          <h2 className="text-xs font-semibold text-gray-500">添加组件</h2>
          <div className="grid grid-cols-3 gap-1.5 sm:grid-cols-5 xl:grid-cols-2">
            {components.map((t) => (
              <button
                key={t}
                type="button"
                onClick={() =>
                  insert(
                    block(t),
                    t === "carousel" && !d.blocks.some((f) => f.type === "carousel") ? 0 : d.blocks.length,
                  )
                }
                className="rounded-lg border border-gray-100 bg-gray-50 py-2.5 text-xs text-gray-700 hover:border-primary hover:bg-emerald-50"
              >
                {labels[t]}
              </button>
            ))}
          </div>
        </div>
        <section className={panel + " min-w-0 space-y-3 p-3 sm:p-4"}>
          <input
            className={input + " font-bold"}
            aria-label="表单标题"
            placeholder="请输入表单标题"
            value={d.title}
            onChange={(e) => change({ title: e.target.value })}
          />
          {d.event_info && <p className="break-words text-xs text-gray-500">{d.event_info}</p>}
          {d.description && <p className="whitespace-pre-wrap break-words text-sm text-gray-600">{d.description}</p>}
          {!d.blocks.length && (
            <p className="rounded-xl border border-dashed py-12 text-center text-sm text-gray-500">
              点击组件添加到表单
            </p>
          )}
          {d.blocks.map((b, i) => (
            <div
              key={b.id}
              id={"field-" + b.id}
              onDragOver={(e) => {
                if (dragging.current) {
                  e.preventDefault();
                  setDrop(b.id);
                }
              }}
              onDrop={(e) => {
                e.preventDefault();
                change({
                  blocks: move(
                    d.blocks,
                    d.blocks.findIndex((f) => f.id === dragging.current),
                    i,
                  ),
                });
                setDrop("");
                dragging.current = "";
              }}
              className={
                "space-y-2 rounded-xl border p-3 " +
                (drop === b.id
                  ? "border-primary bg-emerald-50"
                  : b.id === selection
                    ? "border-emerald-300 bg-emerald-50/30"
                    : "border-gray-200")
              }
            >
              <div className="flex flex-wrap items-center justify-between gap-1">
                <button
                  type="button"
                  draggable={!archived}
                  onDragStart={(e) => {
                    dragging.current = b.id;
                    e.dataTransfer.setData("text/plain", b.id);
                  }}
                  onDragEnd={() => {
                    setDrop("");
                    dragging.current = "";
                  }}
                  onClick={() => choose(b.id)}
                  className="inline-flex cursor-grab items-center gap-1 text-xs text-gray-500 hover:text-emerald-700"
                >
                  <GripVertical size={14} />
                  {i + 1} · {labels[b.type]} · 编辑
                </button>
                <div className="flex">
                  <button
                    type="button"
                    title="上移"
                    disabled={!i}
                    className={iconButton}
                    onClick={() => change({ blocks: move(d.blocks, i, i - 1) })}
                  >
                    <ArrowUp size={14} />
                  </button>
                  <button
                    type="button"
                    title="下移"
                    disabled={i === d.blocks.length - 1}
                    className={iconButton}
                    onClick={() => change({ blocks: move(d.blocks, i, i + 1) })}
                  >
                    <ArrowDown size={14} />
                  </button>
                  <button
                    type="button"
                    title="复制组件"
                    className={iconButton}
                    onClick={() => insert(duplicate(b), i + 1)}
                  >
                    <Copy size={14} />
                  </button>
                  <button type="button" title="删除组件" className={iconButton} onClick={() => remove(b)}>
                    <Trash2 size={14} />
                  </button>
                </div>
              </div>
              <div className="cursor-pointer" onClick={() => choose(b.id)}>
                <div className="pointer-events-none" inert>
                  <BlockPreview key={JSON.stringify(b.default_value)} block={b} />
                </div>
              </div>
            </div>
          ))}
          <div
            className="rounded-xl py-2.5 text-center text-sm font-semibold"
            style={{
              backgroundColor: d.accent_color || "#12D6A3",
              color: bannerPalette({ accent: d.accent_color }).buttonText,
            }}
          >
            {d.submit_label || "提交"}
          </div>
        </section>
        {drawer && (
          <button
            type="button"
            className="fixed inset-0 z-30 bg-black/30 xl:hidden"
            aria-label="关闭属性面板"
            onClick={() => setDrawer(false)}
          />
        )}
        <aside
          className={
            panel +
            " fixed inset-y-0 right-0 z-40 w-[min(92vw,340px)] overflow-y-auto p-4 xl:sticky xl:inset-auto xl:top-32 xl:z-auto xl:block xl:max-h-[calc(100dvh-9rem)] xl:w-auto " +
            (drawer ? "block" : "hidden")
          }
        >
          <button
            type="button"
            aria-label="关闭属性"
            onClick={() => setDrawer(false)}
            className={iconButton + " float-right xl:hidden"}
          >
            <X size={16} />
          </button>
          {selection === "rules" ? (
            <RuleSettings design={d} change={change} locked={locked} />
          ) : selected ? (
            <Properties
              key={selected.id}
              block={selected}
              onUpload={(delta) => setUploads((n) => n + delta)}
              change={(patch) =>
                update((old) => ({
                  ...old,
                  blocks: old.blocks.map((b) => (b.id === selected.id ? { ...b, ...patch } : b)),
                }))
              }
            />
          ) : (
            <PageSettings design={d} change={change} />
          )}
          <button type="button" className={primary + " mt-4 w-full xl:hidden"} onClick={() => setDrawer(false)}>
            <Check size={15} />
            完成
          </button>
        </aside>
      </fieldset>
      {preview && <Preview design={d} close={() => setPreview(false)} />}
    </div>
  );
}
