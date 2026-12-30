"use client";

import { useState, type ReactNode } from "react";
import { Clock, Grid3X3, Monitor, Music2, Settings2, Sparkles, Target, Wand2 } from "lucide-react";
import {
  DEFAULT_VIDEO_COUNT_OPTIONS,
  collapseReferenceModeOptions,
  enumLabel,
  isReferenceMaterialMode,
  isTopPlacementField,
  schemaCountConfig,
  schemaFieldEntries,
  videoDurationScale,
  videoOptionSchema,
  type SchemaFieldMeta,
  type VideoRuntimeConfig,
} from "@starai/shared-types";
import { useI18n } from "@/i18n/I18nProvider";
import { MediaMenuOption, MediaOptionMenu } from "../MediaOptionMenu";
import { SchemaForm } from "../SchemaForm";

type Translate = ReturnType<typeof useI18n>["t"];
type TranslateSource = ReturnType<typeof useI18n>["ts"];

function iconFor(name?: string): ReactNode {
  switch (name) {
    case "layers":
      return <Grid3X3 size={16} />;
    case "clock":
      return <Clock size={16} />;
    case "ratio":
      return <Monitor size={16} />;
    case "sparkles":
      return <Sparkles size={16} />;
    case "target":
      return <Target size={16} />;
    case "wand":
      return <Wand2 size={16} />;
    case "music":
      return <Music2 size={16} />;
    case "4k":
      return <span className="text-[10px] font-bold leading-none">4K</span>;
    default:
      return <Grid3X3 size={16} />;
  }
}

const FIELD_TITLE_KEY: Record<string, string> = {
  count: "imageToolbar.count",
  duration: "video.duration",
  orientation: "video.orientation",
  generation_mode: "video.generationMode",
  generate_audio: "video.generateAudio",
  ratio: "video.ratio",
  resolution: "video.resolution",
  size: "video.size",
  watermark: "video.watermark",
  aigc_watermark: "video.watermark",
  return_last_frame: "video.returnLastFrame",
  priority: "video.priority",
};

const FIELD_DESC_KEY: Record<string, string> = {
  count: "imageToolbar.countDesc",
  duration: "video.durationDesc",
  orientation: "video.orientationDesc",
  generation_mode: "video.generationModeDesc",
  generate_audio: "video.generateAudioDesc",
  ratio: "video.ratioDesc",
  resolution: "video.resolutionDesc",
  size: "video.sizeDesc",
  watermark: "video.watermarkDesc",
  aigc_watermark: "video.watermarkDesc",
  return_last_frame: "video.returnLastFrameDesc",
  priority: "video.priorityDesc",
};

function fieldTitle(t: Translate, ts: TranslateSource, key: string, prop: SchemaFieldMeta) {
  const i18nKey = FIELD_TITLE_KEY[key];
  return prop.title ? ts(prop.title) : i18nKey ? t(i18nKey) : ts(key);
}

function fieldDesc(t: Translate, ts: TranslateSource, key: string, prop: SchemaFieldMeta) {
  const i18nKey = FIELD_DESC_KEY[key];
  const desc = (prop as SchemaFieldMeta & { description?: string }).description;
  if (desc) return ts(desc);
  return i18nKey ? t(i18nKey) : ts(typeof (desc || prop.title) === "string" ? String(desc || prop.title) : key);
}

function optionLabel(t: Translate, ts: TranslateSource, key: string, prop: SchemaFieldMeta, value: unknown) {
  const raw = String(value ?? "");
  if (prop.enumLabels?.[raw]) return ts(prop.enumLabels[raw]);
  const label = enumLabel(prop, value);
  if (label !== raw) return ts(label);
  const lookup = `video.option.${key}.${raw}`;
  const translated = t(lookup);
  // t() returns "" for a missing key. Values such as 16:9 and 720p have no entry, so blank must not replace the raw label.
  if (translated && translated !== lookup) return translated;
  return ts(enumLabel(prop, value) || raw);
}

function CountOptionMenu({
  prop,
  value,
  videoConfig,
  countUnit,
  onChange,
}: {
  prop: SchemaFieldMeta;
  value: unknown;
  videoConfig?: VideoRuntimeConfig;
  countUnit?: string;
  onChange: (val: number) => void;
}) {
  const { t, ts } = useI18n();
  const unit = countUnit || t("unit.video");
  const { options, minimum, maximum: maxCustom, step, allowCustom } = schemaCountConfig(prop, videoConfig, DEFAULT_VIDEO_COUNT_OPTIONS);
  const count = Math.max(1, Number(value ?? prop.default ?? options[0] ?? 1) || 1);
  const [customDraft, setCustomDraft] = useState(String(count));

  return (
    <MediaOptionMenu
      icon={iconFor(prop["x-icon"])}
      activeLabel={`${count} ${unit}`}
      title={fieldTitle(t, ts, "count", prop)}
      subtitle={fieldDesc(t, ts, "count", prop)}
      tone={prop["x-highlight"] ? "yellow" : "white"}
      compactOnMobile
    >
      {(closeMenu) => (
        <div className="space-y-2">
          {options.map((n) => (
            <MediaMenuOption
              key={n}
              selected={count === n}
              onClick={() => {
                onChange(n);
                setCustomDraft(String(n));
                closeMenu();
              }}
            >
              {n} {unit}
            </MediaMenuOption>
          ))}
          {allowCustom && (
            <div className="mt-3 border-t border-gray-100 pt-3 dark:border-white/10">
              <div className="mb-2 text-xs text-gray-500 dark:text-gray-400">{t("imageToolbar.customCount")}</div>
              <div className="flex items-center gap-3">
                <input
                  value={customDraft}
                  type="number"
                  min={minimum}
                  max={maxCustom}
                  step={step}
                  onChange={(e) => setCustomDraft(e.target.value)}
                  className="h-10 flex-1 rounded-xl border border-gray-200 bg-white px-3 text-sm text-gray-900 focus:border-primary focus:outline-none dark:border-white/10 dark:bg-white/5 dark:text-gray-100 dark:[color-scheme:dark]"
                />
                <button
                  type="button"
                  className="h-10 rounded-xl border border-gray-900 bg-white px-4 text-sm font-semibold text-gray-900 dark:border-white/10 dark:bg-white/5 dark:text-gray-100"
                  onClick={() => {
                    const n = Number(customDraft);
                    if (!Number.isInteger(n) || n < minimum || n > maxCustom || Math.abs(n / step - Math.round(n / step)) > 1e-8) return;
                    onChange(n);
                    setCustomDraft(String(n));
                    closeMenu();
                  }}
                >
                  {t("common.confirm")}
                </button>
              </div>
            </div>
          )}
        </div>
      )}
    </MediaOptionMenu>
  );
}

function renderFieldControl(
  key: string,
  prop: SchemaFieldMeta,
  value: unknown,
  onChange: (key: string, val: unknown) => void,
  t: Translate,
  ts: TranslateSource,
  videoConfig?: VideoRuntimeConfig,
  countUnit?: string,
  lockedOption?: (key: string, value: unknown) => string | null
) {
  const explicitWidget = prop["x-widget"] || prop.widget;
  const durationScale = key === "duration" ? videoDurationScale(prop) : null;
  if (durationScale && explicitWidget !== "select" && explicitWidget !== "textarea" && explicitWidget !== "option_menu") {
    const raw = value ?? prop.default ?? durationScale.min;
    const numeric = typeof raw === "number" ? raw : Number(raw);
    const current = Number.isFinite(numeric) && numeric >= durationScale.min && numeric <= durationScale.max ? numeric : durationScale.min;
    return (
      <MediaOptionMenu
        icon={iconFor(prop["x-icon"])}
        activeLabel={`${current}s`}
        title={fieldTitle(t, ts, key, prop)}
        subtitle={fieldDesc(t, ts, key, prop)}
        tone={prop["x-highlight"] ? "yellow" : "white"}
        compactOnMobile
      >
        {() => (
          <div className="px-1 py-1">
            <input
              type="range"
              min={durationScale.min}
              max={durationScale.max}
              step={durationScale.step}
              value={current}
              aria-label={fieldTitle(t, ts, key, prop)}
              onChange={(event) => onChange(key, Number(event.target.value))}
              className="w-full accent-gray-900 dark:accent-gray-100"
            />
            <div className="mt-2 flex items-center justify-between text-xs text-gray-500 dark:text-gray-400">
              <span>{durationScale.min}s</span>
              <span>{current}s</span>
              <span>{durationScale.max}s</span>
            </div>
          </div>
        )}
      </MediaOptionMenu>
    );
  }

  const widget = explicitWidget || (prop.enum?.length ? "option_menu" : "select");
  if (widget === "select" || widget === "textarea") return <SchemaForm schema={{ properties: { [key]: prop } }} values={{ [key]: value ?? prop.default ?? "" }} onChange={(next) => onChange(key, next[key])} />;

  if ((key === "count" || key === "n") && widget === "option_menu") {
    return <CountOptionMenu prop={prop} value={value} videoConfig={videoConfig} countUnit={countUnit} onChange={(n) => onChange(key, n)} />;
  }

  if (widget === "boolean_toggle") {
    const on = Boolean(value);
    return (
      <button
        type="button"
        onClick={() => onChange(key, !on)}
        aria-label={`${fieldTitle(t, ts, key, prop)}: ${on ? "ON" : "OFF"}`}
        title={`${fieldTitle(t, ts, key, prop)}: ${on ? "ON" : "OFF"}`}
        className={`flex h-8 shrink-0 items-center gap-1.5 rounded-xl border px-2.5 text-xs shadow-sm transition ${
          on
            ? "border-primary/30 bg-primary/10 text-gray-900 dark:border-primary/30 dark:bg-primary/15 dark:text-gray-100"
            : "border-gray-200 bg-white text-gray-700 dark:border-white/10 dark:bg-white/5 dark:text-gray-200"
        }`}
      >
        <span className="text-gray-500 dark:text-gray-400">{iconFor(prop["x-icon"])}</span>
        <span>
          {fieldTitle(t, ts, key, prop)}: {on ? "ON" : "OFF"}
        </span>
      </button>
    );
  }

  const collapsed = key === (videoConfig?.mode_param || "generation_mode")
    ? collapseReferenceModeOptions(videoConfig?.upload_profile, prop.enum || [])
    : null;
  if (collapsed?.hidden) return null;
  const options = collapsed?.options || prop.enum || [];
  if (!options.length) return <SchemaForm schema={{ properties: { [key]: prop } }} values={{ [key]: value ?? prop.default ?? "" }} onChange={(next) => onChange(key, next[key])} />;
  const selectedValue = collapsed && isReferenceMaterialMode(String(value ?? prop.default ?? "")) ? collapsed.displayMode : value;
  const activeLabel = collapsed && String(selectedValue) === collapsed.displayMode
    ? t("video.referenceGeneration")
    : optionLabel(t, ts, key, prop, selectedValue ?? options[0]);
  const menuTitle = collapsed ? t("video.outputMode") : fieldTitle(t, ts, key, prop);
  const menuSubtitle = collapsed ? t("video.outputModeDesc") : fieldDesc(t, ts, key, prop);

  return (
    <MediaOptionMenu
      icon={iconFor(prop["x-icon"])}
      activeLabel={String(activeLabel)}
      title={menuTitle}
      subtitle={menuSubtitle}
      tone={prop["x-highlight"] ? "yellow" : "white"}
      compactOnMobile
    >
      {(closeMenu) => (
        <div className="space-y-2">
          {options.map((opt) => {
            const selected = String(selectedValue ?? "") === String(opt);
            const lockReason = lockedOption?.(key, opt) || "";
            const label = collapsed && String(opt) === collapsed.displayMode ? t("video.referenceGeneration") : optionLabel(t, ts, key, prop, opt);
            return (
              <MediaMenuOption
                key={String(opt)}
                selected={selected}
                disabled={!!lockReason}
                title={lockReason || undefined}
                onClick={() => {
                  if (lockReason) {
                    window.location.assign("/app/plans");
                    return;
                  }
                  onChange(key, opt);
                  closeMenu();
                }}
              >
                <span className="flex items-center justify-between gap-2">
                  <span>{label}</span>
                  {lockReason ? <span className="shrink-0 text-[11px] font-medium text-amber-600">{lockReason}</span> : null}
                </span>
              </MediaMenuOption>
            );
          })}
        </div>
      )}
    </MediaOptionMenu>
  );
}

function VideoSettingsMenu({
  entries,
  values,
  onChange,
  t,
  ts,
  lockedOption,
}: {
  entries: Array<[string, SchemaFieldMeta]>;
  values: Record<string, unknown>;
  onChange: (key: string, val: unknown) => void;
  t: Translate;
  ts: TranslateSource;
  lockedOption?: (key: string, value: unknown) => string | null;
}) {
  return (
    <MediaOptionMenu
      icon={<Settings2 size={16} />}
      activeLabel={ts("设置")}
      title={ts("设置")}
      subtitle={entries.map(([key, prop]) => fieldTitle(t, ts, key, prop)).join(" · ")}
      menuWidth={320}
      compactOnMobile
    >
      {() => (
        <div className="space-y-1.5">
          {entries.map(([key, prop]) => {
            const label = fieldTitle(t, ts, key, prop);
            const value = values[key] ?? prop.default ?? prop.enum?.[0];
            if (prop["x-widget"] === "boolean_toggle") {
              const enabled = Boolean(value);
              return (
                <button
                  key={key}
                  type="button"
                  role="switch"
                  aria-checked={enabled}
                  onClick={() => onChange(key, !enabled)}
                  className="flex h-10 w-full items-center justify-between rounded-xl bg-gray-50 px-3 text-sm font-medium text-gray-800 transition hover:bg-gray-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary/40 dark:bg-white/5 dark:text-gray-200 dark:hover:bg-white/10"
                >
                  <span>{label}</span>
                  <span className={`relative h-5 w-9 rounded-full transition ${enabled ? "bg-primary" : "bg-gray-300 dark:bg-gray-600"}`}>
                    <span className={`absolute top-0.5 h-4 w-4 rounded-full bg-white shadow-sm transition-transform ${enabled ? "translate-x-[18px]" : "translate-x-0.5"}`} />
                  </span>
                </button>
              );
            }

            const options = prop.enum || [];
            if (!options.length) return <SchemaForm key={key} schema={{ properties: { [key]: prop } }} values={{ [key]: value ?? "" }} onChange={(next) => onChange(key, next[key])} />;
            return (
              <label key={key} className="flex min-h-10 items-center justify-between gap-3 rounded-xl bg-gray-50 px-3 py-1.5 dark:bg-white/5">
                <span className="shrink-0 text-sm font-medium text-gray-800 dark:text-gray-200">{label}</span>
                <select
                  value={String(value ?? "")}
                  aria-label={label}
                  onChange={(event) => {
                    const selected = options.find((option) => String(option) === event.target.value);
                    onChange(key, selected ?? event.target.value);
                  }}
                  className="min-w-0 max-w-[170px] rounded-lg border border-gray-200 bg-white px-2 py-1.5 text-right text-xs text-gray-800 outline-none transition focus:border-primary focus:ring-2 focus:ring-primary/15 dark:border-white/10 dark:bg-gray-900 dark:text-gray-200 dark:[color-scheme:dark]"
                >
                  {options.map((option) => {
                    const lockReason = lockedOption?.(key, option) || "";
                    return (
                      <option key={String(option)} value={String(option)} disabled={!!lockReason}>
                        {optionLabel(t, ts, key, prop, option)}{lockReason ? `（${lockReason}）` : ""}
                      </option>
                    );
                  })}
                </select>
              </label>
            );
          })}
        </div>
      )}
    </MediaOptionMenu>
  );
}

export function VideoOptionToolbar({
  schema,
  values,
  onChange,
  videoConfig,
  countUnit,
  lockedOption,
}: {
  schema: unknown;
  values: Record<string, unknown>;
  onChange: (next: Record<string, unknown>) => void;
  videoConfig?: VideoRuntimeConfig;
  countUnit?: string;
  lockedOption?: (key: string, value: unknown) => string | null;
}) {
  const { t, ts } = useI18n();
  const set = (key: string, val: unknown) => onChange({ ...values, [key]: val });
  const entries = schemaFieldEntries(videoOptionSchema(schema)).filter(([, prop]) => !isTopPlacementField(prop));
  if (entries.length === 0) return null;
  const settingsEntries = entries.filter(([, prop]) => prop["x-group"] === "settings");
  return (
    <>
      {entries.map(([key, prop]) => prop["x-group"] === "settings"
        ? key === settingsEntries[0]?.[0] && <VideoSettingsMenu key={key} entries={settingsEntries} values={values} onChange={set} t={t} ts={ts} lockedOption={lockedOption} />
        : <span key={key}>{renderFieldControl(key, prop, values[key], set, t, ts, videoConfig, countUnit, lockedOption)}</span>)}
    </>
  );
}

export function VideoTopControls({
  schema,
  values,
  onChange,
  videoConfig,
  countUnit,
}: {
  schema: unknown;
  values: Record<string, unknown>;
  onChange: (next: Record<string, unknown>) => void;
  videoConfig?: VideoRuntimeConfig;
  countUnit?: string;
}) {
  const { t, ts } = useI18n();
  const set = (key: string, val: unknown) => onChange({ ...values, [key]: val });
  const entries = schemaFieldEntries(videoOptionSchema(schema)).filter(([, prop]) => isTopPlacementField(prop));
  if (entries.length === 0) return null;
  return <>{entries.map(([key, prop]) => <span key={key}>{renderFieldControl(key, prop, values[key], set, t, ts, videoConfig, countUnit)}</span>)}</>;
}
