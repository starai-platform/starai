import { useState } from "react";
import type { FormBlock, FormDesign, FormRules } from "@starai/shared-types";
import { ChevronUp, ChevronDown, Plus, Trash2 } from "lucide-react";
import { adminUploadFile } from "@/lib/api";
import { hasOptions, isDisplay, labels, localTime, move, uid } from "@/lib/forms";
import { Field, Toggle, Feedback, input, iconButton, secondary, message } from "./ui";

type BlockProps = { block: FormBlock; change: (patch: Partial<FormBlock>) => void; onUpload?: (delta: number) => void };
type SettingsProps = { design: FormDesign; change: (patch: Partial<FormDesign>) => void };

function Options({ block, change }: BlockProps) {
  const options = block.options || [];
  const multi = block.type === "checkbox";
  const defaults = Array.isArray(block.default_value)
    ? block.default_value
    : block.default_value
      ? [block.default_value]
      : [];
  return (
    <div className="space-y-2">
      <p className="text-xs text-gray-500">选项（勾选设为默认）</p>
      {options.map((o, i) => (
        <div key={o.id} className="flex items-center gap-1">
          <input
            aria-label={"默认选项 " + (i + 1)}
            type="checkbox"
            checked={defaults.includes(o.id)}
            onChange={(e) =>
              change({
                default_value: multi
                  ? e.target.checked
                    ? [...defaults, o.id]
                    : defaults.filter((id) => id !== o.id)
                  : e.target.checked
                    ? o.id
                    : undefined,
              })
            }
          />
          <input
            className={input}
            aria-label={"选项 " + (i + 1)}
            value={o.label}
            onChange={(e) =>
              change({ options: options.map((item) => (item.id === o.id ? { ...o, label: e.target.value } : item)) })
            }
          />
          <button
            type="button"
            className={iconButton}
            disabled={!i}
            title="上移"
            onClick={() => change({ options: move(options, i, i - 1) })}
          >
            <ChevronUp size={14} />
          </button>
          <button
            type="button"
            className={iconButton}
            disabled={i === options.length - 1}
            title="下移"
            onClick={() => change({ options: move(options, i, i + 1) })}
          >
            <ChevronDown size={14} />
          </button>
          <button
            type="button"
            className={iconButton}
            title="删除选项"
            onClick={() =>
              change({
                options: options.filter((item) => item.id !== o.id),
                default_value: multi
                  ? defaults.filter((id) => id !== o.id)
                  : defaults[0] === o.id
                    ? undefined
                    : defaults[0],
              })
            }
          >
            <Trash2 size={14} />
          </button>
        </div>
      ))}
      <button
        type="button"
        className={secondary}
        disabled={options.length >= 50}
        onClick={() => change({ options: [...options, { id: uid(), label: "选项 " + (options.length + 1) }] })}
      >
        <Plus size={14} />
        添加选项
      </button>
    </div>
  );
}

function Carousel({ block, change, onUpload }: BlockProps) {
  const [uploading, setUploading] = useState(false);
  const [error, setError] = useState("");
  const slides = block.slides || [];
  async function upload(files: File[], index?: number) {
    if (!files.length) return;
    if (index === undefined && slides.length + files.length > 6) {
      setError("每组最多上传 6 张图片");
      return;
    }
    if (files.some((f) => !/^image\/(jpeg|png|webp|gif)$/.test(f.type))) {
      setError("请选择 JPG、PNG、WebP 或 GIF 图片");
      return;
    }
    setUploading(true);
    setError("");
    onUpload?.(1);
    try {
      const urls = await Promise.all(files.map((file) => adminUploadFile(file)));
      change({
        slides:
          index === undefined
            ? [...slides, ...urls.map((url) => ({ url }))]
            : slides.map((s, i) => (i === index ? { ...s, url: urls[0] } : s)),
      });
    } catch (e) {
      setError(message(e));
    } finally {
      setUploading(false);
      onUpload?.(-1);
    }
  }
  const picker = (index?: number) => (
    <label className={secondary + " cursor-pointer"}>
      {index === undefined ? "上传图片" : "替换"}
      <input
        className="sr-only"
        type="file"
        accept="image/jpeg,image/png,image/webp,image/gif"
        multiple={index === undefined}
        onChange={(e) => {
          void upload(Array.from(e.target.files || []), index);
          e.target.value = "";
        }}
      />
    </label>
  );
  return (
    <>
      <p className="text-xs leading-5 text-gray-500">
        图片按原比例铺满表单宽度，高度自动调整。建议同组图片使用相同宽高比，避免切换时表单上下移动。
      </p>
      <Field title="自动切换">
        <select
          className={input}
          value={block.interval_ms ?? 5000}
          onChange={(e) => change({ interval_ms: Number(e.target.value) })}
        >
          <option value={0}>关闭</option>
          {[3, 5, 8, 10].map((n) => (
            <option key={n} value={1000 * n}>
              {n} 秒
            </option>
          ))}
        </select>
      </Field>
      <fieldset disabled={uploading} className="space-y-3">
        {slides.map((s, i) => (
          <div className="space-y-2 rounded-xl border p-2" key={i}>
            {/* eslint-disable-next-line @next/next/no-img-element */}
            <img className="max-h-36 w-full rounded-lg object-contain" src={s.url} alt={s.alt || "轮播图 " + (i + 1)} />
            <div className="flex flex-wrap items-center gap-1">
              {picker(i)}
              <button
                type="button"
                className={iconButton}
                disabled={!i}
                title="前移"
                onClick={() => change({ slides: move(slides, i, i - 1) })}
              >
                <ChevronUp size={15} />
              </button>
              <button
                type="button"
                className={iconButton}
                disabled={i === slides.length - 1}
                title="后移"
                onClick={() => change({ slides: move(slides, i, i + 1) })}
              >
                <ChevronDown size={15} />
              </button>
              <button
                type="button"
                className={iconButton}
                title="删除图片"
                onClick={() => change({ slides: slides.filter((_, j) => j !== i) })}
              >
                <Trash2 size={15} />
              </button>
            </div>
            <input
              className={input}
              value={s.alt || ""}
              aria-label="替代文本"
              placeholder="图片说明 / 替代文本"
              onChange={(e) => change({ slides: slides.map((v, j) => (i === j ? { ...v, alt: e.target.value } : v)) })}
            />
            <input
              className={input}
              value={s.link || ""}
              aria-label="图片跳转链接"
              placeholder="可选链接 /路径 或 https://"
              onChange={(e) => change({ slides: slides.map((v, j) => (i === j ? { ...v, link: e.target.value } : v)) })}
            />
          </div>
        ))}
        <div className="flex items-center gap-2">
          {slides.length < 6 && picker()}
          <span className="text-xs text-gray-500">{uploading ? "上传中…" : slides.length + " / 6 张"}</span>
        </div>
        <Feedback error={error} />
      </fieldset>
    </>
  );
}

export function Properties({ block: b, change, onUpload }: BlockProps) {
  const t = b.type;
  const display = isDisplay(t);
  const string = ["text", "textarea", "phone", "wechat", "email"].includes(t);
  return (
    <div className="space-y-4">
      <h2 className="font-semibold">{labels[t]}属性</h2>
      {t === "carousel" ? (
        <Carousel block={b} change={change} onUpload={onUpload} />
      ) : (
        <>
          <Field title={display ? "内容" : "字段标题"}>
            <textarea
              rows={display ? 5 : 2}
              className={input}
              value={b.label || ""}
              onChange={(e) => change({ label: e.target.value })}
            />
          </Field>
          {!display && (
            <>
              <Toggle label="必填" checked={b.required} onChange={(required) => change({ required })} />
              {!["checkbox", "radio", "consent"].includes(t) && (
                <Field title="占位提示">
                  <input
                    className={input}
                    value={b.placeholder || ""}
                    onChange={(e) => change({ placeholder: e.target.value })}
                  />
                </Field>
              )}
              <Field title="补充说明">
                <textarea className={input} value={b.help || ""} onChange={(e) => change({ help: e.target.value })} />
              </Field>
              {hasOptions(t) && <Options block={b} change={change} />}
              {t === "consent" && (
                <Field title="条款地址">
                  <input
                    placeholder="/路径 或 https://"
                    className={input}
                    value={b.url || ""}
                    onChange={(e) => change({ url: e.target.value })}
                  />
                </Field>
              )}
              {t === "number" && (
                <Toggle label="仅限整数" checked={b.integer} onChange={(integer) => change({ integer })} />
              )}
              {(string || ["date", "number", "checkbox"].includes(t)) && (
                <div className={t === "date" ? "space-y-2" : "grid grid-cols-2 gap-2"}>
                  {(["min", "max"] as const).map((key, i) => {
                    const prop = string ? (key === "min" ? "min_length" : "max_length") : key;
                    const suffix = string ? "长度" : t === "checkbox" ? "选择数" : t === "date" ? "日期" : "值";
                    return (
                      <Field key={key} title={(i ? "最大" : "最小") + suffix}>
                        <input
                          className={input}
                          type={t === "date" ? "date" : "number"}
                          min={t === "checkbox" || string ? 0 : undefined}
                          value={b[prop] ?? ""}
                          onChange={(e) =>
                            change({
                              [prop]: !e.target.value
                                ? undefined
                                : t === "date"
                                  ? e.target.value
                                  : e.target.valueAsNumber,
                            })
                          }
                        />
                      </Field>
                    );
                  })}
                </div>
              )}
            </>
          )}
        </>
      )}
    </div>
  );
}

export function PageSettings({ design: d, change }: SettingsProps) {
  return (
    <div className="space-y-4">
      <h2 className="font-semibold">页面设置</h2>
      <Field title="表单标题">
        <input
          className={input}
          value={d.title}
          placeholder="请输入标题"
          onChange={(e) => change({ title: e.target.value })}
        />
      </Field>
      <Field title="活动时间、地点">
        <textarea
          className={input}
          value={d.event_info || ""}
          onChange={(e) => change({ event_info: e.target.value })}
        />
      </Field>
      <Field title="简介、联系方式及信息收集说明">
        <textarea
          rows={4}
          className={input}
          value={d.description || ""}
          onChange={(e) => change({ description: e.target.value })}
        />
      </Field>
      <Field title="强调色">
        <input
          type="color"
          className="h-10 w-full rounded-lg"
          value={d.accent_color || "#12d6a3"}
          onChange={(e) => change({ accent_color: e.target.value })}
        />
      </Field>
      <Field title="提交按钮">
        <input
          className={input}
          value={d.submit_label || ""}
          placeholder="提交"
          onChange={(e) => change({ submit_label: e.target.value })}
        />
      </Field>
      <Field title="成功提示">
        <textarea
          rows={3}
          className={input}
          value={d.success_message || ""}
          onChange={(e) => change({ success_message: e.target.value })}
        />
      </Field>
      <Field title="成功页链接">
        <input
          className={input}
          value={d.success_url || ""}
          placeholder="/路径 或 https://"
          onChange={(e) => change({ success_url: e.target.value })}
        />
      </Field>
      <Field title="成功页按钮">
        <input
          className={input}
          value={d.success_label || ""}
          placeholder="查看详情"
          onChange={(e) => change({ success_label: e.target.value })}
        />
      </Field>
    </div>
  );
}

export function RuleSettings({ design: d, change, locked }: SettingsProps & { locked: boolean }) {
  const r = d.rules;
  const patch = (v: Partial<FormRules>) => change({ rules: { ...r, ...v } });
  const keys = r.unique_by || [];
  const choices = d.blocks.filter((b) => ["phone", "email", "wechat", "text"].includes(b.type));
  return (
    <div className="space-y-4">
      <h2 className="font-semibold">报名规则</h2>
      <fieldset className="space-y-3" disabled={locked}>
        <Field title="参与方式">
          <select
            className={input}
            value={r.access}
            onChange={(e) => {
              const access = e.target.value as FormRules["access"];
              patch({
                access,
                captcha: access === "public",
                unique_by:
                  access === "public"
                    ? keys.filter((id) => id !== "user_id")
                    : ["user_id", ...keys.filter((id) => id !== "user_id")],
              });
            }}
          >
            <option value="login">登录后报名</option>
            <option value="public">游客可报名</option>
          </select>
        </Field>
        <p className="text-xs font-medium text-gray-600">限制重复报名（不勾选则不限次数）</p>
        {r.access === "login" && (
          <Toggle
            label="每个账号一次"
            checked={keys.includes("user_id")}
            onChange={(v) => patch({ unique_by: v ? [...keys, "user_id"] : keys.filter((k) => k !== "user_id") })}
          />
        )}
        {choices.map((b) => (
          <Toggle
            key={b.id}
            label={"按「" + b.label + "」去重"}
            checked={keys.includes(b.id)}
            onChange={(v) =>
              change({
                rules: { ...r, unique_by: v ? [...keys, b.id] : keys.filter((k) => k !== b.id) },
                blocks: v ? d.blocks.map((f) => (f.id === b.id ? { ...f, required: true } : f)) : d.blocks,
              })
            }
          />
        ))}
        <p className="text-xs text-gray-500">
          {locked
            ? "已有报名，参与方式和去重字段已锁定。"
            : "单行文本、手机号、微信号和邮箱可配置为去重字段，选中后自动设为必填。"}
        </p>
      </fieldset>
      {r.access === "public" && (
        <Toggle
          label="游客提交前验证图形验证码"
          checked={r.captcha !== false}
          onChange={(captcha) => patch({ captcha })}
        />
      )}
      <Field title="总名额（0 表示不限）">
        <input
          type="number"
          min={0}
          className={input}
          value={r.capacity || ""}
          placeholder="0"
          onChange={(e) => patch({ capacity: Number(e.target.value) })}
        />
      </Field>
      <Toggle
        label="展示剩余名额"
        checked={r.show_remaining}
        onChange={(show_remaining) => patch({ show_remaining })}
      />
      {(["starts_at", "ends_at"] as const).map((key, i) => (
        <Field key={key} title={(i ? "截止" : "开始") + "时间（留空不限）"}>
          <input
            className={input}
            type="datetime-local"
            value={localTime(r[key])}
            onChange={(e) => patch({ [key]: e.target.value ? new Date(e.target.value).toISOString() : undefined })}
          />
        </Field>
      ))}
      <p className="text-xs text-gray-500">时区 {Intl.DateTimeFormat().resolvedOptions().timeZone}</p>
      <Field title="数据保留天数（留空不限）">
        <input
          className={input}
          min={1}
          type="number"
          value={r.retention_days || ""}
          onChange={(e) => patch({ retention_days: Number(e.target.value) || undefined })}
        />
      </Field>
    </div>
  );
}
