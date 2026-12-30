"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { Copy, FilePlus2, FileSpreadsheet, Megaphone, Search } from "lucide-react";
import type { FormAvailability, UniversalForm } from "@starai/shared-types";
import { AdminPagination } from "@/components/AdminPagination";
import {
  action,
  Feedback,
  formatTime,
  input,
  message,
  Modal,
  panel,
  primary,
  secondary,
  useRequest,
} from "@/components/forms/ui";
import { adminApi } from "@/lib/api";
import { publicAddress } from "@/lib/forms";

const states: Record<FormAvailability, string> = {
  draft: "草稿",
  open: "报名中",
  upcoming: "未开始",
  full: "已满额",
  ended: "已截止",
  paused: "已暂停",
  archived: "已归档",
};
const pageSize = 15;

export default function FormsPage() {
  const router = useRouter();
  const [search, setSearch] = useState("");
  const [query, setQuery] = useState("");
  const [status, setStatus] = useState("");
  const [page, setPage] = useState(1);
  const [refresh, setRefresh] = useState(0);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [note, setNote] = useState("");
  const [channelForm, setChannelForm] = useState<UniversalForm>();
  const [channelName, setChannelName] = useState("");
  const [channel, setChannel] = useState("");
  const link = useRequest<{ source: string }>(
    channelForm && channel ? "/forms/" + channelForm.id + "/channel?name=" + encodeURIComponent(channel) : "",
  );
  const { data, error: loadError } = useRequest<{ items: UniversalForm[]; total: number }>(
    "/forms?" + new URLSearchParams({ q: query, status, page: String(page), page_size: String(pageSize) }),
    refresh,
  );
  const config = useRequest<{ site_base_url?: string }>("/system-configs?keys=site_base_url");
  const base = config.data?.site_base_url || "";

  async function change(form: UniversalForm, command: "copy" | "pause" | "resume" | "archive") {
    const title = form.title || "未命名表单";
    if (
      command === "archive" &&
      !confirm(
        `归档「${title}」后不可恢复报名，历史记录保留。${form.banner_count ? `当前关联 ${form.banner_count} 条横幅，请在公告管理中单独停投。` : ""}确认归档？`,
      )
    )
      return;
    if (command === "pause" && !confirm(`暂停「${title}」接收报名？关联横幅仍按后台设置展示。`)) return;
    setBusy(true);
    setError("");
    setNote("");
    try {
      const saved = await adminApi<UniversalForm>(`/forms/${form.id}/${command}`, { method: "POST", body: "{}" });
      if (command === "copy") {
        router.push(`/admin/forms/${saved.id}/edit`);
        return;
      }
      setRefresh((n) => n + 1);
      setPage(1);
      setNote(`「${title}」${{ archive: "已归档", pause: "已暂停", resume: "已恢复" }[command]}`);
    } catch (e) {
      setError(message(e));
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-2xl font-bold text-gray-950">表单管理</h1>
          <p className="mt-1 text-sm text-gray-500">发布后即可分享固定地址，或创建横幅邀请用户参与。</p>
        </div>
        <div className="flex flex-wrap gap-2">
          <Link href="/admin/form-submissions" className={secondary}>
            <FileSpreadsheet size={16} />
            报名数据
          </Link>
          <Link href="/admin/forms/new" className={primary}>
            <FilePlus2 size={16} />
            新建表单
          </Link>
        </div>
      </div>
      <form
        className="flex flex-wrap gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          setPage(1);
          setQuery(search.trim());
          setRefresh((n) => n + 1);
        }}
      >
        <input
          aria-label="搜索标题"
          placeholder="搜索表单标题"
          className={input + " max-w-xs"}
          value={search}
          onChange={(e) => setSearch(e.target.value)}
        />
        <select
          aria-label="表单状态"
          className={input + " max-w-36"}
          value={status}
          onChange={(e) => {
            setStatus(e.target.value);
            setPage(1);
          }}
        >
          <option value="">全部状态</option>
          <option value="draft">草稿</option>
          <option value="published">已发布</option>
          <option value="paused">已暂停</option>
          <option value="archived">已归档</option>
        </select>
        <button className={secondary}>
          <Search size={15} />
          查询
        </button>
      </form>
      <Feedback error={error || loadError || config.error} note={note} />
      {channelForm && (
        <Modal title={"渠道链接 · " + channelForm.title} close={() => setChannelForm(undefined)}>
          <form
            className="space-y-4 p-5"
            onSubmit={(e) => {
              e.preventDefault();
              setChannel(channelName.trim());
            }}
          >
            <p className="text-sm text-gray-600">为不同推广渠道生成专属链接，报名数据将按渠道码统计。</p>
            <div className="flex gap-2">
              <input
                className={input}
                aria-label="渠道码"
                value={channelName}
                required
                maxLength={48}
                placeholder="例如 wechat_group"
                onChange={(e) => {
                  setChannelName(e.target.value);
                  setChannel("");
                }}
              />
              <button className={primary} disabled={!channelName.trim() || link.loading}>
                生成链接
              </button>
            </div>
            <Feedback error={link.error} />
            {link.data && (
              <label className="grid gap-2 text-xs text-gray-600">
                点击选中并复制完整链接
                <textarea
                  className={input}
                  readOnly
                  rows={3}
                  onFocus={(e) => e.target.select()}
                  value={publicAddress(base, channelForm.code) + "?source=" + link.data.source}
                />
              </label>
            )}
          </form>
        </Modal>
      )}
      {config.data && publicAddress(base, "x").startsWith("/") && (
        <p className="text-sm text-amber-800">
          请在
          <Link className="underline" href="/admin/system-config">
            系统配置
          </Link>
          中设置前台站点地址后再复制分享链接。
        </p>
      )}
      <section className={panel + " overflow-hidden"}>
        <div className="overflow-x-auto">
          <table className="w-full whitespace-nowrap text-left text-sm">
            <thead className="bg-gray-50 text-xs text-gray-500">
              <tr>
                {["表单与地址", "状态", "有效报名 / 名额", "截止时间", "关联横幅", "最近更新", "操作"].map((t) => (
                  <th key={t} className="px-4 py-3 font-medium">
                    {t}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody className="divide-y divide-gray-100">
              {data?.items?.map((row) => {
                const address = publicAddress(base, row.code);
                const canShare = !!row.version && !address.startsWith("/");
                const archived = row.status === "archived";
                const edit = "/admin/forms/" + row.id + "/edit";
                return (
                  <tr key={row.id} className="hover:bg-gray-50/60">
                    <td className="min-w-56 max-w-80 px-4 py-4">
                      <p className="whitespace-normal break-all font-semibold">{row.title || "未命名表单"}</p>
                      <div className="mt-1 whitespace-normal break-all text-xs text-gray-500">
                        {canShare ? (
                          <a href={address} target="_blank" rel="noopener noreferrer" className="hover:underline">
                            {address}
                          </a>
                        ) : (
                          address
                        )}
                      </div>
                      <button
                        className={action + " mt-2"}
                        disabled={!canShare}
                        onClick={async () => {
                          setNote("");
                          setError("");
                          try {
                            await navigator.clipboard.writeText(address);
                            setNote("已复制「" + row.title + "」的地址");
                          } catch {
                            setError("浏览器未授权访问剪贴板，请手动复制表单地址");
                          }
                        }}
                      >
                        <Copy size={12} />
                        {row.version ? "复制地址" : "尚未发布"}
                      </button>
                      {canShare && !archived && (
                        <button
                          className={action + " ml-3"}
                          onClick={() => {
                            setChannel("");
                            setChannelName("");
                            setChannelForm(row);
                          }}
                        >
                          渠道链接
                        </button>
                      )}
                    </td>
                    <td className="px-4 py-3">
                      <span
                        className={
                          "rounded-full px-2 py-1 text-xs " +
                          (row.availability === "open" ? "bg-emerald-50 text-emerald-700" : "bg-gray-100 text-gray-600")
                        }
                      >
                        {states[row.availability]}
                      </span>
                      {!!row.version && <p className="mt-1 pl-2 text-xs text-gray-500">V{row.version}</p>}
                    </td>
                    <td className="px-4 py-3 tabular-nums">
                      {row.submission_count} / {row.capacity || "不限"}
                    </td>
                    <td className="px-4 py-3 text-xs">{row.ends_at ? formatTime(row.ends_at) : "不限"}</td>
                    <td className="px-4 py-3">{row.banner_count ?? "—"}</td>
                    <td className="px-4 py-3 text-xs">{formatTime(row.updated_at)}</td>
                    <td className="px-4 py-3">
                      <div className="flex min-w-48 max-w-60 flex-wrap items-center gap-3">
                        {!archived && (
                          <Link className={action} href={edit}>
                            编辑
                          </Link>
                        )}
                        <Link className={action} href={edit + "?preview=1"}>
                          预览
                        </Link>
                        <Link className={action} href={"/admin/form-submissions?form_id=" + row.id}>
                          报名数据
                        </Link>
                        {row.status === "published" && (
                          <Link className={action} href={"/admin/announcements?form_id=" + row.id}>
                            <Megaphone size={13} />
                            创建横幅
                          </Link>
                        )}
                        <select
                          className="rounded-lg border border-gray-200 p-1.5 text-xs"
                          disabled={busy}
                          value=""
                          aria-label={"更多操作 " + row.title}
                          onChange={(e) => {
                            const cmd = e.target.value;
                            if (cmd === "copy" || cmd === "pause" || cmd === "resume" || cmd === "archive")
                              void change(row, cmd);
                          }}
                        >
                          <option disabled value="">
                            更多
                          </option>
                          <option value="copy">复制表单</option>
                          {row.status === "published" && <option value="pause">暂停报名</option>}
                          {row.status === "paused" && <option value="resume">恢复报名</option>}
                          {!archived && <option value="archive">归档</option>}
                        </select>
                      </div>
                    </td>
                  </tr>
                );
              })}
              {!data?.items?.length && (
                <tr>
                  <td colSpan={7} className="py-16 text-center text-gray-500">
                    {loadError
                      ? "无法加载表单"
                      : !data
                        ? "正在加载…"
                        : query || status
                          ? "没有匹配的表单"
                          : "还没有表单，从新建表单开始"}
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
        <div className="px-4 pb-4">
          <AdminPagination page={page} pageSize={pageSize} total={data?.total || 0} onPageChange={setPage} />
        </div>
      </section>
    </div>
  );
}
