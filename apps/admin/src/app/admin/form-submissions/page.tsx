"use client";

import Link from "next/link";
import { useSearchParams, useRouter } from "next/navigation";
import { useEffect, useState } from "react";
import { ArrowLeft, Download, RefreshCw, Search, SlidersHorizontal } from "lucide-react";
import type { FormDesign, FormReceipt, UniversalForm } from "@starai/shared-types";
import { AdminPagination } from "@/components/AdminPagination";
import {
  action,
  Feedback,
  Field,
  formatTime,
  iconButton,
  input,
  message,
  Modal,
  panel,
  primary,
  secondary,
  Toggle,
  useRequest,
} from "@/components/forms/ui";
import { adminApi, API_URL, getAdminToken } from "@/lib/api";
import { isDisplay } from "@/lib/forms";

const statuses = { pending: "待跟进", contacted: "已联系", completed: "已完成", void: "已作废" };
type Status = keyof typeof statuses;
type Submission = FormReceipt & {
  id: number;
  version: number;
  answers: Record<string, unknown>;
  source: string;
  status: Status;
  note: string;
  void_reason?: string;
  updated_at: string;
};
type Results = {
  items: Submission[];
  total: number;
  fields: { id: string; label: string }[];
  stats: { today: number; sources: Record<string, number> };
};
const pageSize = 20;
const display = (v: unknown) => (Array.isArray(v) ? v.join("、") : v == null || v === "" ? "—" : String(v));
const sourceLabels = new Map(
  Object.entries({ direct: "直接访问", banner: "横幅", announcement: "公告", notification: "通知" }),
);
const sourceLabel = (v: string) => sourceLabels.get(v) || v;

function Details({
  formId,
  id,
  canExport,
  close,
  refresh,
}: {
  formId: number;
  id: number;
  canExport: boolean;
  close: () => void;
  refresh: () => void;
}) {
  const path = "/forms/" + formId + "/submissions/" + id;
  const { data: r, error: loadError } = useRequest<Submission & { design: FormDesign }>(path);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  async function save(values: FormData, voidEntry: boolean) {
    let method = "PATCH",
      url = path,
      body;
    if (voidEntry) {
      const reason = prompt("作废后将释放名额和去重限制，操作不可撤销。请填写作废原因。");
      if (reason === null) return;
      if (!reason.trim()) {
        setError("请填写作废原因");
        return;
      }
      method = "POST";
      url += "/void";
      body = { reason };
    } else body = { status: values.get("status"), note: values.get("note") };
    setBusy(true);
    setError("");
    try {
      await adminApi(url, { method, body: JSON.stringify(body) });
      refresh();
    } catch (e) {
      setError(message(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <Modal title="报名详情" close={close}>
      <div className="space-y-4 p-5">
        <Feedback error={loadError || error} />
        {!r && !loadError && <p>正在加载…</p>}
        {r && (
          <>
            <h3 className="break-all font-semibold">
              {r.design.title} · V{r.version}
            </h3>
            <p className="text-sm text-gray-500">
              {r.receipt_no}　{formatTime(r.created_at)}　{sourceLabel(r.source)}
            </p>
            <dl className="divide-y rounded-xl border px-4 text-sm">
              {r.design.blocks
                .filter((b) => !isDisplay(b.type))
                .map((b) => (
                  <div className="grid grid-cols-[1fr_2fr] gap-4 break-all py-3" key={b.id}>
                    <dt className="text-gray-500">{b.label}</dt>
                    <dd className="whitespace-pre-wrap">{display(r.answers[b.id])}</dd>
                  </div>
                ))}
            </dl>
            {r.status === "void" ? (
              <div className="space-y-2 break-all text-sm">
                <p>已作废 · {r.void_reason}</p>
                <p>内部备注　{r.note || "无"}</p>
              </div>
            ) : (
              <form
                className="space-y-3"
                onSubmit={(e) => {
                  e.preventDefault();
                  void save(new FormData(e.currentTarget), false);
                }}
              >
                <Field title="跟进状态">
                  <select name="status" className={input} defaultValue={r.status}>
                    {Object.entries(statuses)
                      .filter(([k]) => k !== "void")
                      .map(([k, label]) => (
                        <option key={k} value={k}>
                          {label}
                        </option>
                      ))}
                  </select>
                </Field>
                <Field title="内部备注（请勿填写敏感信息）">
                  <textarea name="note" rows={3} maxLength={2000} defaultValue={r.note} className={input} />
                </Field>
                <div className="flex flex-wrap items-center gap-2">
                  <button type="submit" className={primary} disabled={busy}>
                    保存跟进
                  </button>
                  {canExport && (
                    <button
                      type="button"
                      disabled={busy}
                      className="ml-auto text-sm text-rose-600"
                      onClick={() => save(new FormData(), true)}
                    >
                      作废并释放名额
                    </button>
                  )}
                </div>
              </form>
            )}
          </>
        )}
      </div>
    </Modal>
  );
}

export default function SubmissionsPage() {
  const router = useRouter();
  const param = useSearchParams().get("form_id");
  const [query, setQuery] = useState("");
  const [search, setSearch] = useState("");
  const [fallback, setFallback] = useState<number>();
  const [page, setPage] = useState(1);
  const [refresh, setRefresh] = useState(0);
  const forms = useRequest<{ items: UniversalForm[]; total: number }>(
    "/forms?" + new URLSearchParams({ q: query, page_size: "30", page: String(page) }),
    refresh,
  );
  useEffect(() => {
    const timeout = setTimeout(() => {
      setQuery(search.trim());
      setPage(1);
    }, 250);
    return () => clearTimeout(timeout);
  }, [search]);
  useEffect(() => {
    if (!fallback && forms.data?.items.length) setFallback(forms.data.items[0].id);
  }, [fallback, forms.data]);
  const selected = param && /^[1-9][0-9]*$/.test(param) ? Number(param) : fallback;
  const selectedForm = useRequest<UniversalForm>(selected ? "/forms/" + selected : "", refresh);
  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <div className="flex items-center gap-2">
            <Link className={iconButton} aria-label="返回表单管理" href="/admin/forms">
              <ArrowLeft size={18} />
            </Link>
            <h1 className="text-2xl font-bold">报名数据</h1>
          </div>
          <p className="mt-1 text-sm text-gray-500">列表默认脱敏，按提交时的表单版本还原报名详情。</p>
        </div>
        <button type="button" className={secondary} onClick={() => setRefresh((v) => v + 1)}>
          <RefreshCw size={15} />
          刷新
        </button>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <input
          className={input + " max-w-xs"}
          aria-label="查找表单"
          placeholder="按标题查找表单"
          value={search}
          onChange={(e) => setSearch(e.target.value)}
        />
        <select
          className={input + " max-w-sm"}
          aria-label="选择表单"
          value={selected || ""}
          onChange={(e) => router.replace("/admin/form-submissions?form_id=" + e.target.value)}
        >
          {!selected && <option value="">请选择表单</option>}
          {selected && !forms.data?.items.some((f) => f.id === selected) && (
            <option value={selected}>{selectedForm.data?.title || "当前表单"}</option>
          )}
          {forms.data?.items.map((f) => (
            <option value={f.id} key={f.id}>
              {f.title} · {f.code}
            </option>
          ))}
        </select>
        {forms.data && forms.data.total > 30 && (
          <AdminPagination page={page} pageSize={30} total={forms.data.total} onPageChange={setPage} />
        )}
      </div>
      <Feedback error={forms.error || selectedForm.error} />
      {forms.data && !forms.data.items.length && <p className="text-sm text-gray-500">没有匹配的表单</p>}
      {selected && (
        <ResultsPanel
          key={selected}
          id={selected}
          form={selectedForm.data}
          refresh={refresh}
          reload={() => setRefresh((v) => v + 1)}
        />
      )}
    </div>
  );
}

function ResultsPanel({
  id,
  form,
  refresh,
  reload,
}: {
  id: number;
  form?: UniversalForm;
  refresh: number;
  reload: () => void;
}) {
  const canExport = typeof window !== "undefined" && localStorage.getItem("admin_role") === "super_admin";
  const [filters, setFilters] = useState("");
  const [page, setPage] = useState(1);
  const [columns, setColumns] = useState<string[]>();
  const [showFields, setShowFields] = useState(false);
  const [detail, setDetail] = useState(0);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const { data, error: loadError } = useRequest<Results>(
    `/forms/${id}/submissions?page=${page}&page_size=${pageSize}&${filters}`,
    refresh,
  );
  const fields = (data?.fields || []).filter((f) => !columns || columns.includes(f.id));

  async function download() {
    if (!confirm("将导出当前筛选结果及所选字段的明文数据，请妥善保管。确认导出？")) return;
    setError("");
    setBusy(true);
    try {
      const params = new URLSearchParams(filters);
      if (columns) params.set("fields", fields.map((f) => f.id).join(","));
      const token = getAdminToken();
      const res = await fetch(`${API_URL}/admin/api/forms/${id}/export?${params}`, {
        credentials: "include",
        cache: "no-store",
        headers: token ? { Authorization: "Bearer " + token } : undefined,
      });
      if (!res.ok || !res.headers.get("content-type")?.includes("text/csv"))
        throw new Error((await res.json().catch(() => null))?.message || "导出失败");
      const url = URL.createObjectURL(await res.blob());
      const a = document.createElement("a");
      a.href = url;
      a.download = "报名数据-" + id + "-" + Date.now() + ".csv";
      a.click();
      setTimeout(() => URL.revokeObjectURL(url), 30000);
    } catch (e) {
      setError(message(e));
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <section className={panel + " space-y-3 p-4"}>
        <div className="flex flex-wrap items-center gap-x-6 gap-y-2 text-sm text-gray-600">
          <strong className="break-all text-gray-950">{form?.title}</strong>
          <span>有效报名　{form?.submission_count ?? "—"}</span>
          <span>今日新增　{data?.stats.today ?? "—"}</span>
          <span>
            剩余名额　{!form ? "—" : form.capacity ? Math.max(0, form.capacity - form.submission_count) : "不限"}
          </span>
        </div>
        {!!data && (
          <div className="flex flex-wrap gap-2 text-xs text-gray-500">
            {Object.entries(data.stats.sources).map(([name, n]) => (
              <span key={name} className="rounded-full bg-gray-100 px-3 py-1">
                {sourceLabel(name)}　{n}
              </span>
            ))}
          </div>
        )}
      </section>
      <form
        className={panel + " flex flex-wrap items-end gap-3 p-4"}
        onSubmit={(e) => {
          e.preventDefault();
          const p = new URLSearchParams();
          new FormData(e.currentTarget).forEach((value, key) => {
            if (!value) return;
            p.set(key, key === "from" || key === "to" ? new Date(String(value)).toISOString() : String(value).trim());
          });
          if (p.has("from") && p.has("to") && p.get("from")! >= p.get("to")!) {
            setError("截止时间必须晚于开始时间");
            return;
          }
          setError("");
          setPage(1);
          setColumns(undefined);
          setFilters(p.toString());
          reload();
        }}
        onReset={() => {
          setFilters("");
          setColumns(undefined);
          setError("");
          setPage(1);
        }}
      >
        <Field title="检索">
          <input className={input} name="q" placeholder={canExport ? "编号或答案" : "报名编号"} />
        </Field>
        <Field title="跟进状态">
          <select className={input} name="status">
            <option value="">全部</option>
            {Object.entries(statuses).map(([v, name]) => (
              <option key={v} value={v}>
                {name}
              </option>
            ))}
          </select>
        </Field>
        <Field title="来源">
          <input className={input + " max-w-36"} list="source-options" name="source" placeholder="渠道码" />
          <datalist id="source-options">
            {Object.keys(data?.stats.sources || {}).map((s) => (
              <option key={s} value={s}>
                {sourceLabel(s)}
              </option>
            ))}
          </datalist>
        </Field>
        <Field title="版本">
          <input
            className={input + " max-w-24"}
            type="number"
            min={1}
            max={form?.version || undefined}
            name="version"
            placeholder="全部"
          />
        </Field>
        <Field title="提交起始时间">
          <input className={input} type="datetime-local" name="from" />
        </Field>
        <Field title="提交截止时间（不含）">
          <input className={input} type="datetime-local" name="to" />
        </Field>
        <button className={primary}>
          <Search size={15} />
          查询
        </button>
        <button type="reset" className={secondary}>
          重置
        </button>
      </form>
      <Feedback error={error || loadError} />
      <section className={panel + " overflow-hidden"}>
        <div className="flex flex-wrap items-center gap-2 px-4 py-3">
          <h2 className="mr-auto font-semibold">报名记录</h2>
          <button type="button" className={secondary} onClick={() => setShowFields(!showFields)}>
            <SlidersHorizontal size={15} />
            显示及导出字段
          </button>
          {canExport && (
            <button
              type="button"
              className={primary}
              disabled={busy || !data?.total || !fields.length}
              onClick={download}
            >
              <Download size={15} />
              {busy ? "导出中…" : "导出 CSV"}
            </button>
          )}
        </div>
        {data && showFields && (
          <div className="flex flex-wrap gap-3 border-t p-4">
            <button type="button" className={action} onClick={() => setColumns(undefined)}>
              全选
            </button>
            <button type="button" className={action} onClick={() => setColumns([])}>
              清空
            </button>
            {data.fields.map((f) => (
              <Toggle
                key={f.id}
                label={f.label}
                checked={fields.some((v) => v.id === f.id)}
                onChange={(checked) =>
                  setColumns(
                    checked ? [...fields.map((v) => v.id), f.id] : fields.filter((v) => v.id !== f.id).map((v) => v.id),
                  )
                }
              />
            ))}
          </div>
        )}
        <div className="overflow-x-auto">
          <table className="w-full whitespace-nowrap text-left text-sm">
            <thead className="bg-gray-50 text-xs text-gray-500">
              <tr>
                {["报名编号", "提交时间", "来源", "版本", "状态", ...fields.map((f) => f.label), "操作"].map((t, i) => (
                  <th key={i} className="max-w-64 truncate px-4 py-3">
                    {t}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody className="divide-y divide-gray-100">
              {data?.items.map((item) => (
                <tr key={item.id}>
                  <td className="px-4 py-3">
                    <button type="button" className={action} onClick={() => setDetail(item.id)}>
                      {item.receipt_no}
                    </button>
                  </td>
                  <td className="px-4 py-3">{formatTime(item.created_at)}</td>
                  <td className="px-4 py-3">{sourceLabel(item.source)}</td>
                  <td className="px-4 py-3">V{item.version}</td>
                  <td className="px-4 py-3">{statuses[item.status]}</td>
                  {fields.map((f) => (
                    <td className="max-w-64 truncate px-4 py-3" key={f.id}>
                      {display(item.answers[f.id])}
                    </td>
                  ))}
                  <td className="px-4 py-3">
                    <button type="button" className={action} onClick={() => setDetail(item.id)}>
                      详情与跟进
                    </button>
                  </td>
                </tr>
              ))}
              {!data?.items.length && (
                <tr>
                  <td colSpan={6 + fields.length} className="py-10 text-center text-gray-500">
                    {loadError ? "无法读取报名数据" : data ? "暂无报名记录" : "正在加载…"}
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
        <div className="px-4 pb-4">
          <AdminPagination page={page} total={data?.total || 0} pageSize={pageSize} onPageChange={setPage} />
        </div>
      </section>
      {detail !== 0 && (
        <Details
          formId={id}
          id={detail}
          canExport={canExport}
          close={() => setDetail(0)}
          refresh={() => {
            setDetail(0);
            reload();
          }}
        />
      )}
    </>
  );
}
