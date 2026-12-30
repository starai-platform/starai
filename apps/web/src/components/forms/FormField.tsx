import type { FormAnswer, FormBlock } from "@starai/shared-types";
import { ExternalLink } from "lucide-react";
import { safeFormLink } from "./answers";
import type { FormLabels } from "./labels";

export const fieldStyle = "min-h-12 w-full min-w-0 rounded-xl border bg-white px-3.5 py-2.5 text-base text-gray-950 outline-none transition focus:ring-2 focus:ring-primary/30 sm:text-sm dark:bg-gray-950/50 dark:text-white dark:[color-scheme:dark] ";
const checkStyle = "size-4 shrink-0 accent-[var(--form-accent)]";
const errorStyle = "text-sm text-red-700 dark:text-red-300";

interface FieldProps {
  block: FormBlock;
  value: FormAnswer;
  error?: string;
  labels: FormLabels;
  onChange: (value: FormAnswer) => void;
}

export function FormField({ block: b, value, error, labels, onChange }: FieldProps) {
  const text = typeof value === "string" || typeof value === "number" ? value : "";
  const id = "answer-" + b.id;
  const label = <>{b.label}{b.required && <span aria-hidden="true" className="ml-1 text-red-600 dark:text-red-400">*</span>}</>;
  const hint = b.help && <p id={id + "-hint"} className="whitespace-pre-line text-sm text-gray-600 dark:text-gray-400">{b.help}</p>;
  const message = error && <p id={id + "-error"} role="alert" className={errorStyle}>{error}</p>;
  const aria = {
    "aria-required": !!b.required,
    "aria-invalid": !!error,
    "aria-describedby": [hint && id + "-hint", error && id + "-error"].filter(Boolean).join(" ") || undefined,
  };

  if (b.type === "consent") {
    const link = safeFormLink(b.url);
    return (
      <div className="space-y-1">
        <div className="flex flex-wrap items-center gap-x-3">
          <label className="flex min-h-11 cursor-pointer items-center gap-2 text-sm font-medium">
            <input {...aria} type="checkbox" className={checkStyle} checked={!!value} onChange={e => onChange(e.target.checked)} />
            <span>{label}</span>
          </label>
          {link && <a className="inline-flex items-center gap-1 text-sm underline underline-offset-4" href={link} target="_blank" rel="noopener noreferrer">{labels.details}<ExternalLink size={14} /></a>}
        </div>
        {hint}{message}
      </div>
    );
  }
  if (b.type === "radio" || b.type === "checkbox") {
    const selected = Array.isArray(value) ? value : [];
    return (
      <fieldset className="space-y-2">
        <legend className="font-medium">{label}</legend>
        {hint}
        <div className="grid gap-2 sm:grid-cols-2">
          {b.options?.map(o => {
            const checked = b.type === "radio" ? text === o.id : selected.includes(o.id);
            return (
              <label key={o.id} className="flex min-h-12 cursor-pointer items-center gap-3 rounded-xl border border-gray-200 px-3.5 py-2.5 text-sm transition hover:bg-gray-50 dark:border-white/15 dark:hover:bg-white/5"
                style={checked ? { borderColor: "var(--form-accent)", backgroundColor: "color-mix(in srgb, var(--form-accent) 8%, transparent)" } : undefined}>
                <input {...aria} className={checkStyle} type={b.type} name={id} value={o.id} checked={checked}
                  onChange={() => onChange(b.type === "radio" ? o.id : checked ? selected.filter(v => v !== o.id) : [...selected, o.id])} />
                <span>{o.label}</span>
              </label>
            );
          })}
        </div>
        {message}
      </fieldset>
    );
  }

  const props = {
    ...aria, id, value: text, placeholder: b.placeholder,
    className: fieldStyle + (error ? "border-red-500" : "border-gray-200 dark:border-white/15"),
    onChange: (e: React.ChangeEvent<HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement>) => onChange(e.currentTarget.value),
  };
  const type = b.type === "phone" ? "tel" : ["number", "date", "email"].includes(b.type) ? b.type : "text";
  return (
    <div className="space-y-2">
      <label htmlFor={id} className="block font-medium">{label}</label>
      {hint}
      {b.type === "textarea" ? <textarea {...props} rows={4} /> :
        b.type === "select" || (b.type === "region" && b.options?.length) ?
          <select {...props}>
            <option value="">{b.placeholder || labels.select}</option>
            {b.options?.map(o => <option key={o.id} value={o.id}>{o.label}</option>)}
          </select> :
          <input {...props} type={type} min={b.min} max={b.max} step={type === "number" && !b.integer ? "any" : undefined}
            autoComplete={type === "email" || type === "tel" ? type : undefined} />}
      {message}
    </div>
  );
}
