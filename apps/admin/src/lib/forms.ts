import type { FormBlock, FormBlockType, FormDesign } from "@starai/shared-types";

export const labels: Record<FormBlockType, string> = {
  text: "单行文本",
  textarea: "多行文本",
  number: "数字",
  phone: "手机号",
  email: "邮箱",
  wechat: "微信号",
  radio: "单选",
  checkbox: "多选",
  select: "下拉选择",
  date: "日期",
  region: "地区",
  consent: "同意条款",
  heading: "分隔标题",
  description: "说明文字",
  carousel: "轮播图",
};
export const hasOptions = (t: FormBlockType) => ["radio", "checkbox", "select", "region"].includes(t);
export const isDisplay = (t: FormBlockType) => ["heading", "description", "carousel"].includes(t);
export const uid = () =>
  "f" + Array.from(crypto.getRandomValues(new Uint8Array(8)), (v) => v.toString(16).padStart(2, "0")).join("");
export function block(type: FormBlockType, label = labels[type], choices?: string[]): FormBlock {
  const b: FormBlock = { id: uid(), type, label };
  if (hasOptions(type))
    b.options = (choices || (type === "region" ? ["华东", "华南", "华北", "其他"] : ["选项一", "选项二"])).map(
      (label) => ({ id: uid(), label }),
    );
  if (type === "carousel")
    Object.assign(b, { label: "活动图片", slides: [], interval_ms: 5000 });
  if (type === "consent") Object.assign(b, { label: "我已阅读并同意活动条款", required: true });
  return b;
}
export function duplicate(b: FormBlock): FormBlock {
  const ids = new Map(b.options?.map((o) => [o.id, uid()]));
  const remap = (value: string) => ids.get(value) ?? value;
  return {
    ...b,
    id: uid(),
    options: b.options?.map((o) => ({ ...o, id: remap(o.id) })),
    default_value: Array.isArray(b.default_value)
      ? b.default_value.map(remap)
      : b.default_value && remap(b.default_value),
  };
}
export function move<T>(items: T[], from: number, to: number): T[] {
  if (from < 0 || to < 0 || from >= items.length || to >= items.length || from === to) return items;
  const next = items.slice();
  next.splice(to, 0, ...next.splice(from, 1));
  return next;
}
export const templates = ["空白表单", "活动报名", "意向登记", "意见反馈"] as const;
export function template(name: (typeof templates)[number]): FormDesign {
  const required = (b: FormBlock) => ({ ...b, required: true });
  const blocks: FormBlock[] =
    name === "空白表单"
      ? []
      : name === "意见反馈"
        ? [
            required(block("radio", "满意度", ["非常满意", "满意", "一般", "不满意"])),
            required(block("textarea", "建议或问题")),
            block("email", "联系邮箱"),
          ]
        : name === "意向登记"
          ? [
              required(block("text", "姓名")),
              required(block("phone")),
              block("checkbox", "意向服务", ["产品咨询", "团队采购", "商务合作"]),
              block("textarea", "需求说明"),
            ]
          : [required(block("text", "姓名")), required(block("phone")), block("textarea", "备注")];
  return {
    schema_version: 1,
    title: name === "空白表单" ? "" : name,
    blocks,
    rules: { access: "login", unique_by: ["user_id"], capacity: 0 },
    submit_label: name === "活动报名" ? "确认报名" : "提交",
    success_message: name === "活动报名" ? "报名成功，请留意后续通知。" : "提交成功，感谢参与！",
  };
}

export function validTarget(value?: string) {
  if (!value) return true;
  if (/\s/.test(value)) return false;
  try {
    const decoded = decodeURIComponent(value);
    if (decoded.startsWith("//") || /[\\\x00-\x1f\x7f]/.test(decoded)) return false;
    if (value.startsWith("/")) return !new URL(value, "https://form.invalid").pathname.startsWith("//");
    const url = new URL(value);
    return /^https:\/\/[^/]/i.test(value) && !url.username && !url.password && !!url.hostname;
  } catch {
    return false;
  }
}
export function validate(d: FormDesign): { message: string; id?: string } | undefined {
  if (!d.title.trim()) return { message: "请填写表单标题" };
  if (!validTarget(d.success_url)) return { message: "成功页链接应为站内路径或 HTTPS 地址" };
  const r = d.rules;
  if (r.starts_at && r.ends_at && Date.parse(r.starts_at) >= Date.parse(r.ends_at))
    return { message: "报名截止时间必须晚于开始时间" };
  if (!Number.isInteger(r.capacity) || r.capacity < 0) return { message: "名额应为非负整数" };
  if (
    r.unique_by.some((id) =>
      id === "user_id"
        ? r.access !== "login"
        : !d.blocks.some((b) => b.id === id && b.required && ["phone", "email", "wechat", "text"].includes(b.type)),
    )
  )
    return { message: "请将去重字段设置为必填，或修改去重规则" };
  const count = d.blocks.filter((b) => !isDisplay(b.type)).length;
  if (!count || count > 50) return { message: "表单需要 1–50 个输入字段" };
  for (const b of d.blocks) {
    const id = b.id;
    if (!b.label?.trim() && b.type !== "carousel") return { id, message: "请填写组件标题或内容" };
    if (!validTarget(b.url)) return { id, message: "条款链接应为站内路径或 HTTPS 地址" };
    if (hasOptions(b.type)) {
      const opts = (b.options || []).map((o) => o.label.trim());
      if (!opts.length || opts.length > 50 || opts.some((s) => !s) || new Set(opts).size !== opts.length)
        return { id, message: "请设置 1–50 个非空、不重复的选项" };
      if (b.type === "checkbox" && Number(b.max ?? b.min ?? 0) > opts.length)
        return { id, message: "可选数量超过选项总数" };
    }
    if ((b.min != null && b.max != null && b.min > b.max) || (b.min_length ?? 0) > (b.max_length ?? Infinity))
      return { id, message: "最小值不能超过最大值" };
    if (
      b.type === "carousel" &&
      (!b.slides?.length || b.slides.length > 6 || b.slides.some((s) => !s.url || !validTarget(s.link)))
    )
      return { id, message: "请上传 1–6 张轮播图，并检查图片链接" };
  }
}

export function localTime(value?: string | null) {
  if (!value) return "";
  const date = new Date(value);
  return new Date(date.getTime() - date.getTimezoneOffset() * 60000).toISOString().slice(0, 16);
}
export function publicAddress(base: string, code: string) {
  const path = "/f/" + encodeURIComponent(code);
  try {
    const url = new URL(base);
    if (!["https:", "http:"].includes(url.protocol) || url.username || url.password || url.search || url.hash)
      return path;
    return base.trim().replace(/\/+$/, "") + path;
  } catch {
    return path;
  }
}
