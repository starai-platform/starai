import { useEffect, useState } from "react";
import { CheckCircle2, ImagePlus, Monitor, Smartphone } from "lucide-react";
import { bannerPalette, type FormBlock, type FormDesign } from "@starai/shared-types";
import { hasOptions } from "@/lib/forms";
import { Feedback, input, Modal, secondary } from "./ui";

function Slides({ block }: { block: FormBlock }) {
  const [index, setIndex] = useState(0);
  const [paused, setPaused] = useState(false);
  const slides = block.slides || [];
  const count = slides.length;
  const interval = block.interval_ms ?? 5000;
  useEffect(() => {
    if (count < 2 || paused || !interval || matchMedia("(prefers-reduced-motion: reduce)").matches) return;
    const timer = setInterval(() => {
      if (!document.hidden) setIndex((i) => (i + 1) % count);
    }, Math.max(2000, interval));
    return () => clearInterval(timer);
  }, [count, paused, interval]);
  if (!count)
    return (
      <div className="flex items-center justify-center gap-2 rounded-xl bg-gray-100 py-8 text-sm text-gray-500">
        <ImagePlus size={20} />
        请在属性中添加图片
      </div>
    );
  const slide = slides[index % count];
  return (
    <div
      onMouseEnter={() => setPaused(true)}
      onMouseLeave={() => setPaused(false)}
      onFocus={() => setPaused(true)}
      onBlur={() => setPaused(false)}
      className="relative w-full overflow-hidden rounded-2xl bg-gray-100"
    >
      {/* eslint-disable-next-line @next/next/no-img-element */}
      <img className="block h-auto w-full" src={slide.url} alt={slide.alt || ""} />
      {count > 1 && (
        <div className="absolute inset-x-0 bottom-0 mx-auto flex w-fit items-center">
          {slides.map((s, i) => (
            <button
              key={i}
              type="button"
              className="grid h-11 w-7 place-items-center"
              aria-label={`${s.alt || "活动图片"} ${i + 1}/${count}`}
              aria-current={i === index % count}
              onClick={() => setIndex(i)}
            >
              <span className={i === index % count ? "h-2 w-5 rounded-full bg-white shadow ring-1 ring-black/20" : "size-2 rounded-full bg-white/60 shadow ring-1 ring-black/20"} />
            </button>
          ))}
        </div>
      )}
    </div>
  );
}

export function BlockPreview({ block: b }: { block: FormBlock }) {
  if (b.type === "carousel") return <Slides block={b} />;
  if (b.type === "heading") return <h3 className="break-words border-b pb-2 font-semibold">{b.label}</h3>;
  if (b.type === "description")
    return <p className="whitespace-pre-wrap break-words text-sm text-gray-600">{b.label}</p>;
  const defaults = Array.isArray(b.default_value) ? b.default_value : [b.default_value];
  const props = {
    name: b.id,
    required: b.required,
    placeholder: b.placeholder,
    "aria-label": b.label || b.type,
    className: input,
  };
  const title = (
    <span className="break-words font-medium">
      {b.label}
      {b.required && <span className="ml-1 text-rose-600">*</span>}
    </span>
  );
  return (
    <div className="space-y-2 text-sm">
      {b.type !== "consent" && <div>{title}</div>}
      {b.type === "consent" ? (
        <label className="flex items-center gap-2">
          <input type="checkbox" name={b.id} required={b.required} />
          {title}
        </label>
      ) : b.type === "radio" || b.type === "checkbox" ? (
        b.options?.map((o) => (
          <label className="flex items-center gap-2 break-all" key={o.id}>
            <input
              type={b.type}
              value={o.id}
              name={b.id}
              required={b.type === "radio" && b.required}
              defaultChecked={defaults.includes(o.id)}
            />
            {o.label}
          </label>
        ))
      ) : hasOptions(b.type) ? (
        <select {...props} defaultValue={defaults[0] || ""}>
          <option value="">{b.placeholder || "请选择"}</option>
          {b.options?.map((o) => (
            <option key={o.id} value={o.id}>
              {o.label}
            </option>
          ))}
        </select>
      ) : b.type === "textarea" ? (
        <textarea {...props} rows={3} minLength={b.min_length} maxLength={b.max_length} />
      ) : (
        <input
          {...props}
          type={b.type === "phone" ? "tel" : b.type === "wechat" ? "text" : b.type}
          min={b.min}
          max={b.max}
          minLength={b.min_length}
          maxLength={b.max_length}
          step={b.type === "number" && !b.integer ? "any" : undefined}
        />
      )}
      {b.help && <p className="whitespace-pre-wrap break-words text-xs text-gray-500">{b.help}</p>}
    </div>
  );
}

export function Preview({ design: d, close }: { design: FormDesign; close: () => void }) {
  const [mobile, setMobile] = useState(false);
  const [done, setDone] = useState(false);
  const [error, setError] = useState("");
  const accent = d.accent_color || "#12D6A3";
  const ink = bannerPalette({ accent }).buttonText;
  return (
    <Modal title="表单预览 · 试填不会记录报名" close={close}>
      <div className="bg-[#eef1f6] p-3 sm:p-5">
        <div className="mb-4 flex justify-center gap-2">
          <button
            type="button"
            className={secondary + " aria-pressed:border-primary"}
            aria-pressed={!mobile}
            onClick={() => setMobile(false)}
          >
            <Monitor size={16} />
            桌面
          </button>
          <button
            type="button"
            className={secondary + " aria-pressed:border-primary"}
            aria-pressed={mobile}
            onClick={() => setMobile(true)}
          >
            <Smartphone size={16} />
            手机
          </button>
        </div>
        <div className={"mx-auto rounded-2xl bg-white p-5 " + (mobile ? "max-w-[375px]" : "max-w-[720px]")}>
          {done ? (
            <div className="space-y-4 py-8 text-center">
              <CheckCircle2 size={42} className="mx-auto text-emerald-600" />
              <h3 className="whitespace-pre-line break-words font-bold">{d.success_message || "提交成功"}</h3>
              {d.success_url && (
                <p className="break-all text-sm text-gray-500">
                  {d.success_label || "查看详情"} · {d.success_url}
                </p>
              )}
              <button type="button" className={secondary} onClick={() => setDone(false)}>
                再次试填
              </button>
            </div>
          ) : (
            <form
              className="space-y-5"
              onSubmit={(e) => {
                e.preventDefault();
                const data = new FormData(e.currentTarget);
                for (const b of d.blocks) {
                  const size = data.getAll(b.id).length;
                  const text = String(data.get(b.id) || "").trim();
                  if (b.required && b.type !== "checkbox" && !text) {
                    setError("请填写「" + b.label + "」");
                    return;
                  }
                  if (b.type === "phone" && text && !/^\+?[0-9]{7,15}$/.test(text.replace(/[ -]/g, ""))) {
                    setError("请检查「" + b.label + "」的手机号格式");
                    return;
                  }
                  if (
                    b.type === "checkbox" &&
                    ((b.required && !size) || (size && size < Number(b.min || 0)) || size > Number(b.max ?? Infinity))
                  ) {
                    setError("请检查「" + b.label + "」的选择数量");
                    return;
                  }
                }
                setError("");
                setDone(true);
                e.currentTarget.closest("dialog")?.scrollTo(0, 0);
              }}
            >
              {d.blocks[0]?.type === "carousel" && <Slides block={d.blocks[0]} />}
              <h2 className="break-words text-xl font-bold">{d.title || "未命名表单"}</h2>
              {d.event_info && <p className="whitespace-pre-wrap break-words text-sm text-gray-500">{d.event_info}</p>}
              {d.description && (
                <p className="whitespace-pre-wrap break-words text-sm text-gray-700">{d.description}</p>
              )}
              {d.blocks.map((b, i) =>
                i === 0 && b.type === "carousel" ? null : <BlockPreview key={b.id} block={b} />,
              )}
              <Feedback error={error} />
              <button
                type="submit"
                className="w-full rounded-xl py-3 font-semibold"
                style={{ background: accent, color: ink }}
              >
                {d.submit_label || "提交"}
              </button>
            </form>
          )}
        </div>
      </div>
    </Modal>
  );
}
