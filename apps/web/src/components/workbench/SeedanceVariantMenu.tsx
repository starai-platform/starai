"use client";

import { Check } from "lucide-react";
import { clsx } from "clsx";
import type { Model } from "@starai/shared-types";
import { useI18n } from "@/i18n/I18nProvider";

export function SeedanceVariantMenu({
  models,
  activeCode,
  onSelect,
  onIntent,
  label = "Seedance",
}: {
  models: Model[];
  activeCode?: string;
  onSelect: (code: string) => void;
  onIntent?: (code: string) => void;
  label?: string;
}) {
  const { t, td } = useI18n();
  return (
    <div role="menu" aria-label={label} className="overflow-hidden rounded-2xl border border-gray-100 bg-white p-1.5 shadow-xl dark:border-white/10 dark:bg-gray-900">
      <div className="px-2.5 py-1.5 text-[11px] font-medium text-gray-400">{t("nav.video")}</div>
      {models.map((model) => {
        const selected = model.code === activeCode;
        return (
          <button
            key={model.code}
            type="button"
            role="menuitem"
            onPointerEnter={() => { if (!selected) onIntent?.(model.code); }}
            onFocus={() => { if (!selected) onIntent?.(model.code); }}
            onClick={() => onSelect(model.code)}
            className={clsx(
              "flex w-full items-center gap-2 rounded-xl px-2.5 py-2 text-left text-sm transition",
              selected
                ? "bg-primary/10 font-medium text-gray-900 dark:text-gray-100"
                : "text-gray-700 hover:bg-gray-50 dark:text-gray-200 dark:hover:bg-white/5"
            )}
          >
            <span className="min-w-0 flex-1 truncate">{td(`model.${model.code}.name`, model.display_name)}</span>
            {selected ? <Check size={14} className="shrink-0 text-primary" aria-hidden /> : null}
          </button>
        );
      })}
    </div>
  );
}
