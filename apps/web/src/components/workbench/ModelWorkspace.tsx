"use client";

import { readEventStream } from "@/lib/eventStream";
import { pollAsync } from "@/lib/pollAsync";

import Link from "next/link";
import { useRouter } from "next/navigation";
import dynamic from "next/dynamic";
import { useEffect, useMemo, useRef, useState } from "react";
import type { ReactNode } from "react";
import { createPortal } from "react-dom";
import { clsx } from "clsx";
import {
  ArrowUp,
  Square,
  Bell,
  ChevronDown,
  Check,
  Copy,
  Download,
  History,
  Menu,
  Plus,
  Settings2,
  Trash2,
  X,
} from "lucide-react";
import { api, apiCached, apiForLocaleCached, API_URL, hasUserSession, legacyAuthHeaders, uploadAsset } from "@/lib/api";
import { IMAGE_FILE_ACCEPT, REFERENCE_UPLOAD_CARD_CLASS, acceptTypeLabel, activeTaskStorageKey, mediaSubmitClearsInput, notificationWorkPath, openedHistoryPrompt, shouldConfirmNewTask, terminalTaskProgress, withSecondsSettlementNote } from "@/lib/retestDecisions";
import { chatAttachmentAccept, clampGenerationCount, imageCountLimit, isImageAttachment, modelAcceptsImages, webSearchLabel } from "@/lib/clientIssueFixes";
import type { Model } from "@starai/shared-types";
import type { MyEntitlementsResponse } from "@/components/subscription/types";
import { groupSeedanceModels, videoFamilyId } from "./seedanceFamily";
import { SeedanceVariantMenu } from "./SeedanceVariantMenu";
import {
  buildAudioTaskParams,
  buildVideoTaskParams,
  collapseReferenceModeOptions,
  inferSubmittedReferenceMode,
  isReferenceMaterialMode,
  selectVideoTaskMedia,
  supportsVideoPromptReferences,
  videoPromptReferences,
  invalidVideoReferences,
  videoReferenceCapacity,
  EMPTY_VIDEO_MEDIA,
  canonicalVideoSize,
  isSizeBasedVideoProfile,
  normalizeSizeBasedVideoParams,
  parseAudioRuntime,
  parseVideoRuntime,
  schemaDefaultsFromFields,
  acceptsVideoReferenceImages,
  videoSelectionError,
  type VideoMediaState,
} from "@starai/shared-types";
import { useNotificationPolling } from "@/hooks/useNotificationPolling";
import { useNotificationStore } from "@/store/notifications";
import { WorkbenchUserMenu } from "@/components/WorkbenchUserMenu";
import { UILanguageSelector } from "@/components/UILanguageSelector";
import { useI18n } from "@/i18n/I18nProvider";
import { notificationContent, notificationTitle } from "@/lib/notificationText";
import { CATEGORY_TAG, MODEL_ICONS } from "./categoryMeta";
import { SchemaForm, schemaDefaults, schemaProperties } from "./SchemaForm";
import { BottomBar, ChatTopTools, type BottomBarState } from "./BottomBar";
import { AudioOptionToolbar, AudioTopControls } from "./audio/AudioOptionToolbar";
import { AudioUploadButton } from "./audio/AudioUploadButton";
import { VideoUploadArea } from "./video/VideoUploadArea";
import { VideoPromptTextarea } from "./video/VideoPromptTextarea";
import { VideoOptionToolbar, VideoTopControls } from "./video/VideoOptionToolbar";
import { ALL_RATIOS, ImageGenerationToolbar, buildImageGenerationParams, normalizeRatio, normalizeTier, type ImageAspectRatio, type ImageSizeTier } from "./ImageGenerationToolbar";
import { GenerationLanguageMenu, buildLanguageParams, useGenerationLanguages } from "./GenerationLanguageMenu";

const PricingModal = dynamic(() => import("./PricingModal").then(module => module.PricingModal));

interface Message {
  role: "user" | "assistant";
  content: string;
  reasoning_content?: string;
  attachments?: { name: string; url?: string }[];
  multiRound?: MultiCollabSnapshot;
}

type MultiModelResult = {
  model_code: string;
  display_name: string;
  icon_url?: string;
  content: string;
  error?: { code: string; message: string };
};

type MultiCollabSnapshot = {
  type: "multi_collab";
  summary: string;
  results: MultiModelResult[];
};

function defaultImageSizeForConfig(runtimeRule: Model["runtime_rule"], defaultParams: Model["default_params"]) {
  const runtimeQuality = (runtimeRule as any)?.image?.default_quality;
  const defaultQuality = (defaultParams as any)?.image_size ?? (defaultParams as any)?.quality;
  return normalizeTier(String(defaultQuality ?? runtimeQuality ?? "1K").toUpperCase());
}

function parseMultiCollabSnapshot(content: string): MultiCollabSnapshot | null {
  try {
    const data = JSON.parse(content) as Partial<MultiCollabSnapshot>;
    if (data?.type === "multi_collab") {
      return {
        type: "multi_collab",
        summary: typeof data.summary === "string" ? data.summary : "",
        results: Array.isArray(data.results)
          ? data.results
              .filter((x) => x && typeof x.model_code === "string")
              .map((x) => ({
                model_code: String(x.model_code),
                display_name: String(x.display_name || x.model_code),
                icon_url: typeof x.icon_url === "string" ? x.icon_url : undefined,
                content: typeof x.content === "string" ? x.content : "",
                error:
                  x.error && typeof x.error === "object"
                    ? { code: String((x.error as { code?: string }).code || ""), message: String((x.error as { message?: string }).message || "") }
                    : undefined,
              }))
          : [],
      };
    }
  } catch {
    /* legacy plain-text assistant message */
  }
  return null;
}

function isImageFile(file: { name: string }) {
  return isImageAttachment(file.name);
}

function MessageAttachments({ files }: { files?: { name: string; url?: string }[] }) {
  if (!files?.length) return null;
  return (
    <div className="mb-2 flex flex-wrap gap-1">
      {files.map((file) => (
        <span key={`${file.name}-${file.url || ""}`} className="inline-flex max-w-full items-center gap-1 rounded-full bg-black/10 px-2 py-0.5 text-[11px]">
          {isImageFile(file) && file.url ? <img src={file.url} alt="" className="h-8 w-8 rounded object-cover" /> : null}
          <span className="truncate">{file.name}</span>
        </span>
      ))}
    </div>
  );
}

function PastMultiRound({ snapshot }: { snapshot: MultiCollabSnapshot }) {
  return (
    <div className="mb-4 rounded-2xl border border-gray-100 bg-gray-50 px-4 py-3 text-sm dark:border-white/10 dark:bg-white/5">
      {snapshot.results.map((result) => (
        <div key={result.model_code} className="mb-2">
          <div className="text-xs font-semibold text-gray-500">{result.display_name || result.model_code}</div>
          <div className="whitespace-pre-wrap text-gray-800 dark:text-gray-100">{result.error?.message || result.content}</div>
        </div>
      ))}
      {snapshot.summary ? <div className="mt-2 border-t border-gray-200 pt-2 text-gray-700 dark:border-white/10 dark:text-gray-200">总结：{snapshot.summary}</div> : null}
    </div>
  );
}

type RefImage = { url: string; name: string; public_id?: string };
type VideoResult = { url: string; thumbnail?: string };

function singleResultAudioSchema(schema: Model["input_schema"]) {
  const source = (schema ?? {}) as Record<string, unknown>;
  const properties = { ...((source.properties as Record<string, unknown> | undefined) ?? {}) };
  delete properties.count;
  delete properties.n;
  return { ...source, properties };
}

function singleResultAudioParams(params: Record<string, unknown>) {
  const next = { ...params };
  delete next.count;
  delete next.n;
  return next;
}

function sizeBasedVideoSchema(schema: Model["input_schema"], runtimeRule: Model["runtime_rule"], defaults: Model["default_params"]) {
  if (!isSizeBasedVideoProfile(runtimeRule)) return schema;
  const source = (schema ?? {}) as Record<string, unknown>;
  const properties = { ...((source.properties as Record<string, any> | undefined) ?? {}) };
  const profile = String((runtimeRule as any)?.video?.upload_profile || "").toLowerCase();
  const sizeField = { ...(properties.size || {}) };
  const legacyField = properties.aspect_ratio || properties.orientation || properties.ratio || {};
  const defaultSize = canonicalVideoSize(
    sizeField.default ?? defaults?.size ?? legacyField.default ?? defaults?.aspect_ratio ?? defaults?.orientation ?? defaults?.ratio
  );
  delete properties.aspect_ratio;
  delete properties.orientation;
  delete properties.ratio;
  const supportedSizes = profile === "omni_reference"
    ? ["1280x720", "720x1280"]
    : ["1280x720", "720x1280", "1920x1080", "1080x1920"];
  const sizes = Array.isArray(sizeField.enum) ? sizeField.enum.filter((value: string) => supportedSizes.includes(value)) : supportedSizes;
  properties.size = {
    ...sizeField,
    type: "string",
    title: sizeField.title ?? "视频尺寸",
    enum: sizes,
    enumLabels: {
      "1280x720": "横屏 720P",
      "720x1280": "竖屏 720P",
      ...(profile === "omni_reference" ? {} : { "1920x1080": "横屏 1080P", "1080x1920": "竖屏 1080P" }),
      ...(sizeField.enumLabels || {}),
    },
    default: sizes.includes(defaultSize) ? defaultSize : sizes[0],
    "x-widget": sizeField["x-widget"] ?? "option_menu",
    "x-icon": sizeField["x-icon"] ?? "ratio",
  };
  return { ...source, properties };
}

type HistoryItem = {
  id: string;
  kind: "chat" | "task";
  title?: string | null;
  updated_at: string;
  status?: string;
};

type ChannelPreset = {
  key: string;
  name: string;
  model_codes?: string[];
  answer_model_codes?: string[];
  summary_model_codes?: string[];
  is_fallback_enabled?: boolean;
};

type ModelBadge = { code: string; icon?: string; label: string };
type ChatModelOption = { code: string; display_name: string; icon_url?: string; description?: string };

function normalizeModelCodes(codes?: string[]) {
  const seen = new Set<string>();
  return (codes || [])
    .map((code) => (typeof code === "string" ? code.trim() : ""))
    .filter((code) => {
      if (!code || seen.has(code)) return false;
      seen.add(code);
      return true;
    });
}

function BadgeCircle({ badge, size = 28 }: { badge: ModelBadge; size?: number }) {
  const dim = { width: size, height: size };
  if (badge.icon) {
    return (
      <div className="rounded-full border-2 border-white bg-gray-100 overflow-hidden flex items-center justify-center" style={dim} title={badge.label}>
        {/* eslint-disable-next-line @next/next/no-img-element */}
        <img loading="lazy" decoding="async" src={badge.icon} alt={badge.label} className="w-full h-full object-cover" />
      </div>
    );
  }
  const initial = (badge.label || badge.code || "?").trim().charAt(0).toUpperCase() || "?";
  return (
    <div
      className="rounded-full border-2 border-white bg-primary/15 text-primary font-semibold flex items-center justify-center"
      style={{ ...dim, fontSize: Math.max(10, Math.round(size * 0.4)) }}
      title={badge.label}
    >
      {initial}
    </div>
  );
}

const OUTPUT_FORMAT_INSTRUCTION =
  "Use structured Markdown in the answer: start with a short title (# or ##), organize the body into clear paragraphs, and use ##/### headings, lists, bold text, and code blocks when helpful. Do not output raw HTML.";

const UI_TEXT = {
  copied: "\u5df2\u590d\u5236",
  copy: "\u590d\u5236",
  copyContent: "\u590d\u5236\u5185\u5bb9",
  generating: "\u751f\u6210\u4e2d...",
  thinking: "\u601d\u8003\u4e2d...",
  summaryGenerating: "\u6c47\u603b\u751f\u6210\u4e2d...",
  noSummary: "\u6682\u65e0\u6c47\u603b",
  waitingModel: "\u6b63\u5728\u7b49\u5f85\u6a21\u578b\u54cd\u5e94...",
  imageUnit: "\u5f20",
  requestFailed: "\u8bf7\u6c42\u5931\u8d25",
  taskStatus: "\u4efb\u52a1\u72b6\u6001",
  statusPending: "\u7b49\u5f85\u4e2d",
  statusRunning: "\u751f\u6210\u4e2d",
  statusSucceeded: "\u5df2\u5b8c\u6210",
  statusFailed: "\u751f\u6210\u5931\u8d25",
  statusCancelled: "\u5df2\u53d6\u6d88",
  generatedImages: "\u751f\u6210\u7ed3\u679c",
  noImageResult: "\u4efb\u52a1\u5df2\u5b8c\u6210\uff0c\u4f46\u672a\u8fd4\u56de\u53ef\u663e\u793a\u7684\u56fe\u7247\u5730\u5740\u3002",
  imageLoadFailed: "\u56fe\u7247\u5730\u5740\u65e0\u6cd5\u8bbf\u95ee\uff0c\u8bf7\u68c0\u67e5 API/MinIO \u6216\u751f\u6210\u670d\u52a1\u662f\u5426\u542f\u52a8\u3002",
  openImage: "\u6253\u5f00\u539f\u56fe",
  downloadImage: "\u4e0b\u8f7d\u56fe\u7247",
  historyEmpty: "\u6682\u65e0\u5386\u53f2\u8bb0\u5f55",
  count: "\u6570\u91cf",
  chooseCount: "\u9009\u62e9\u751f\u6210\u6570\u91cf",
  customCount: "\u81ea\u5b9a\u4e49\u6570\u91cf",
  aspectRatio: "\u5c3a\u5bf8\u6bd4\u4f8b",
  chooseAspectRatio: "\u9009\u62e9\u56fe\u7247\u6bd4\u4f8b",
  quality: "\u8d28\u91cf",
  chooseQuality: "\u9009\u62e9\u56fe\u7247\u8d28\u91cf",
};

function statusLabel(status: string) {
  const normalized = status.toLowerCase();
  if (normalized === "pending") return UI_TEXT.statusPending;
  if (normalized === "running" || normalized === "runing" || normalized === "processing") return UI_TEXT.statusRunning;
  if (normalized === "succeeded" || normalized === "success") return UI_TEXT.statusSucceeded;
  if (normalized === "failed" || normalized === "error") return UI_TEXT.statusFailed;
  if (normalized === "cancelled" || normalized === "canceled") return UI_TEXT.statusCancelled;
  return status;
}

function isSucceededStatus(status: string) {
  const normalized = status.toLowerCase();
  return normalized === "succeeded" || normalized === "success";
}

function isFailedStatus(status: string) {
  const normalized = status.toLowerCase();
  return normalized === "failed" || normalized === "error";
}

function fallbackProgress(status: string, current = 0) {
  const normalized = status.toLowerCase();
  if (normalized === "pending") return Math.max(current, 8);
  if (normalized === "running" || normalized === "runing" || normalized === "processing") return Math.max(current, 28);
  if (isSucceededStatus(normalized)) return 100;
  if (normalized === "failed" || normalized === "error" || normalized === "cancelled" || normalized === "canceled") return current;
  return current;
}

function latestProgressFromEvents(events: unknown[]) {
  let latest = -1;
  for (const item of events) {
    const event = item as { payload?: Record<string, unknown> };
    const raw = event?.payload?.progress;
    const n = typeof raw === "number" ? raw : typeof raw === "string" ? Number(raw) : NaN;
    if (Number.isFinite(n)) latest = Math.max(latest, Math.min(100, Math.max(0, n)));
  }
  return latest;
}

function collectURLs(value: unknown): string[] {
  if (!value) return [];
  if (typeof value === "string") return value.trim() ? [value.trim()] : [];
  if (Array.isArray(value)) return value.flatMap((item) => collectURLs(item));
  if (typeof value === "object") {
    const record = value as Record<string, unknown>;
    return [
      ...collectURLs(record.url),
      ...collectURLs(record.image_url),
      ...collectURLs(record.b64_json),
      ...collectURLs(record.output_url),
      ...collectURLs(record.thumbnail),
    ];
  }
  return [];
}

function normalizeImageSrc(src: string) {
  const value = src.trim();
  if (!value) return "";
  if (/^(https?:|data:image\/|blob:)/i.test(value)) return value;
  if (/^[A-Za-z0-9+/=\r\n]+$/.test(value) && value.length > 100) {
    return `data:image/png;base64,${value.replace(/\s+/g, "")}`;
  }
  return value;
}

function collectVideoResults(value: unknown): VideoResult[] {
  if (!value) return [];
  if (typeof value === "string") {
    const url = value.trim();
    return url ? [{ url }] : [];
  }
  if (Array.isArray(value)) return value.flatMap((item) => collectVideoResults(item));
  if (typeof value === "object") {
    const record = value as Record<string, unknown>;
    const url = collectURLs(record.url)[0] || collectURLs(record.video_url)[0] || collectURLs(record.result_url)[0] || "";
    if (!url) return [];
    const thumbnail = collectURLs(record.thumbnail)[0] || collectURLs(record.cover_url)[0] || collectURLs(record.poster_url)[0] || undefined;
    return [{ url, thumbnail }];
  }
  return [];
}

function extractTaskOutput(output?: Record<string, unknown> | null) {
  if (!output) return { videoURLs: [] as VideoResult[], audioURL: "", imageURLs: [] as string[] };
  const videoURLs = [
    ...collectVideoResults(output.video_url),
    ...collectVideoResults(output.videos),
    ...collectVideoResults(output.results),
    ...collectVideoResults(output.data),
  ].filter((item, idx, arr) => item.url && arr.findIndex((x) => x.url === item.url) === idx);
  const audioURL = collectURLs(output.audio_url)[0] || "";
  const imageURLs = [
    ...collectURLs(output.image_url),
    ...collectURLs(output.b64_json),
    ...collectURLs(output.images),
    ...collectURLs(output.urls),
    ...collectURLs(output.results),
    ...collectURLs(output.data),
  ].map(normalizeImageSrc).filter((url, idx, arr) => url && arr.indexOf(url) === idx);
  return { videoURLs, audioURL, imageURLs };
}

function TaskMediaVideo({ src, className }: { src: string; className?: string }) {
  const { t } = useI18n();
  const [playSrc, setPlaySrc] = useState("");
  const [loading, setLoading] = useState(true);
  useEffect(() => {
    const needsAuth = /\/api\/tasks\/[^/]+\/media\b/.test(src);
    if (!needsAuth) {
      setPlaySrc(src);
      setLoading(false);
      return;
    }
    let objectURL = "";
    setLoading(true);
    fetch(src, { headers: legacyAuthHeaders(), credentials: "include" })
      .then(async (res) => {
        if (!res.ok) throw new Error(`HTTP ${res.status}`);
        const blob = await res.blob();
        objectURL = URL.createObjectURL(blob);
        setPlaySrc(objectURL);
      })
      .catch(() => setPlaySrc(""))
      .finally(() => setLoading(false));
    return () => {
      if (objectURL) URL.revokeObjectURL(objectURL);
    };
  }, [src]);
  if (loading) return <div className="text-sm text-gray-500 py-8">{t("workspace.videoLoading")}</div>;
  if (!playSrc) return <div className="text-sm text-red-500 py-8">{t("workspace.videoLoadFailed")}</div>;
  return <video src={playSrc} controls className={className} />;
}

function ModelMediaResultGrid({
  type,
  images = [],
  videos = [],
}: {
  type: "image" | "video";
  images?: string[];
  videos?: VideoResult[];
}) {
  const { t } = useI18n();
  const [preview, setPreview] = useState<{ url: string; type: "image" | "video" } | null>(null);
  const items = type === "video" ? videos.map((item) => item.url).filter(Boolean) : images.filter(Boolean);
  const visibleItems = items.slice(0, 8);
  const count = visibleItems.length;
  const gridClass =
    count <= 1
      ? "grid-cols-1"
      : count === 2
        ? "grid-cols-1 sm:grid-cols-2"
        : count === 3
          ? "grid-cols-1 sm:grid-cols-3"
          : "grid-cols-1 sm:grid-cols-2 xl:grid-cols-4";
  const mediaHeight = count <= 1 ? "h-[210px] sm:h-[240px] lg:h-[260px]" : "h-[150px] sm:h-[170px] lg:h-[190px]";

  useEffect(() => {
    if (!preview) return;
    const previousOverflow = document.body.style.overflow;
    const closeOnEscape = (event: KeyboardEvent) => {
      if (event.key === "Escape") setPreview(null);
    };
    document.body.style.overflow = "hidden";
    window.addEventListener("keydown", closeOnEscape);
    return () => {
      document.body.style.overflow = previousOverflow;
      window.removeEventListener("keydown", closeOnEscape);
    };
  }, [preview]);

  if (items.length === 0) return null;

  return (
    <div className="soft-card tech-card p-3 sm:p-4">
      <div className="mb-2 flex items-center justify-between gap-3">
        <div className="text-sm font-semibold text-gray-900 dark:text-gray-100">{t("workspace.generationResult")}</div>
        {items.length > 8 && (
          <Link href="/app/works" className="h-8 rounded-xl border border-gray-200 bg-white px-3 inline-flex items-center text-xs font-semibold text-gray-700 hover:bg-gray-50 dark:border-white/10 dark:bg-white/5 dark:text-gray-200 dark:hover:bg-white/10">
            {t("common.more")}
          </Link>
        )}
      </div>
      <div className={`grid ${gridClass} gap-2 sm:gap-3`}>
        {visibleItems.map((url, idx) => (
          <ModelMediaResultCard
            key={`${url}-${idx}`}
            url={url}
            type={type}
            index={idx}
            mediaHeight={mediaHeight}
            onPreview={(nextURL, nextType) => setPreview({ url: nextURL, type: nextType })}
          />
        ))}
      </div>
      {preview && createPortal(
        <div role="dialog" aria-modal="true" className="fixed inset-0 z-[200] flex h-[100dvh] w-screen items-center justify-center overflow-hidden bg-black/80 p-4" onClick={() => setPreview(null)}>
          <div className={`relative flex max-h-[calc(100dvh-2rem)] w-full items-center justify-center overflow-hidden rounded-2xl bg-black shadow-2xl ${preview.type === "video" ? "max-w-6xl" : "max-w-4xl"}`} onClick={(e) => e.stopPropagation()}>
            <button type="button" onClick={() => setPreview(null)} className="absolute right-3 top-3 z-20 flex h-9 w-9 items-center justify-center rounded-xl border border-gray-200 bg-white/90 text-gray-900 shadow dark:border-white/10 dark:bg-gray-900/90 dark:text-white" aria-label={t("common.close")}><X size={16} /></button>
            {preview.type === "video" ? (
              <TaskMediaVideo src={preview.url} className="h-auto max-h-[82dvh] w-full object-contain" />
            ) : (
              <div className="relative flex max-h-[82dvh] w-full items-center justify-center">
                <button
                  type="button"
                  className="absolute left-3 top-3 z-20 flex h-9 items-center gap-1.5 rounded-xl border border-gray-200 bg-white/90 px-3 text-sm font-medium text-gray-900 shadow dark:border-white/10 dark:bg-gray-900/90 dark:text-white"
                  title={t("workspace.downloadImage")}
                  onClick={(e) => {
                    e.stopPropagation();
                    downloadImage(preview.url, "starai-image.png");
                  }}
                >
                  <Download size={15} />
                  {t("common.download")}
                </button>
                {/* eslint-disable-next-line @next/next/no-img-element */}
                <img loading="lazy" decoding="async" src={preview.url} alt="" className="h-auto max-h-[82dvh] w-auto max-w-full object-contain" />
              </div>
            )}
          </div>
        </div>,
        document.body
      )}
    </div>
  );
}

function ModelMediaPendingGrid({ type, count }: { type: "image" | "video"; count: number }) {
  const { t } = useI18n();
  const safeCount = Math.min(8, Math.max(1, Math.round(Number(count) || 1)));
  const placeholders = Array.from({ length: safeCount });
  const gridClass =
    safeCount <= 1
      ? "grid-cols-1"
      : safeCount === 2
        ? "grid-cols-1 sm:grid-cols-2"
        : safeCount === 3
          ? "grid-cols-1 sm:grid-cols-3"
          : "grid-cols-1 sm:grid-cols-2 xl:grid-cols-4";
  const mediaHeight = safeCount <= 1 ? "h-[210px] sm:h-[240px] lg:h-[260px]" : "h-[150px] sm:h-[170px] lg:h-[190px]";
  return (
    <div className="soft-card p-3 sm:p-4">
      <div className="mb-2 text-sm font-semibold text-gray-900 dark:text-gray-100">{t("workspace.generationResult")}</div>
      <div className={`grid ${gridClass} gap-2 sm:gap-3`}>
        {placeholders.map((_, idx) => (
          <div key={idx} className="rounded-2xl border border-gray-100 bg-white p-2.5 dark:bg-white/5 dark:border-white/10">
            <div className="mb-2 flex items-center justify-between">
              <span className="text-xs text-gray-400">#{idx + 1}</span>
              <span className="text-xs text-amber-600">{t("status.running")}</span>
            </div>
            <div className={`result-scan rounded-xl border border-gray-100 ${mediaHeight} flex items-center justify-center overflow-hidden bg-gray-50 dark:bg-gray-950 dark:border-white/10`}>
              <div className="px-4 text-center text-sm text-gray-500 dark:text-gray-300">
                {type === "video" ? t("workspace.videoGenerating") : t("workspace.imageGenerating")}
              </div>
            </div>
          </div>
        ))}
      </div>
    </div>
  );
}

function ModelMediaResultCard({
  url,
  type,
  index,
  mediaHeight,
  onPreview,
}: {
  url: string;
  type: "image" | "video";
  index: number;
  mediaHeight: string;
  onPreview: (url: string, type: "image" | "video") => void;
}) {
  const { t } = useI18n();
  const [imageFailed, setImageFailed] = useState(false);
  useEffect(() => {
    setImageFailed(false);
  }, [url]);
  return (
    <div className="rounded-2xl border border-gray-100 bg-white p-2.5 transition hover:-translate-y-0.5 hover:border-primary/30 dark:bg-white/5 dark:border-white/10">
      <div className="flex items-center justify-between mb-2">
        <span className="text-xs text-gray-400">#{index + 1}</span>
        <span className="text-xs text-emerald-600">{t("status.succeeded")}</span>
      </div>
      <div className={`rounded-xl border border-gray-100 ${mediaHeight} flex items-center justify-center overflow-hidden bg-gray-50 dark:bg-gray-950 dark:border-white/10`}>
        {type === "video" ? (
          <div className="relative h-full w-full bg-black flex items-center justify-center">
            <TaskMediaVideo src={url} className="h-full w-full bg-black object-contain" />
            <button type="button" onClick={() => onPreview(url, "video")} className="absolute right-2 top-2 z-20 rounded-lg border border-white/20 bg-gray-950/85 px-2.5 py-1 text-xs font-medium text-white shadow-lg backdrop-blur hover:bg-gray-900 dark:bg-gray-900/90 dark:text-white dark:border-white/10 dark:hover:bg-gray-800">{t("common.preview")}</button>
          </div>
        ) : !imageFailed ? (
          <div className="relative h-full w-full">
            <button type="button" onClick={() => onPreview(url, "image")} className="h-full w-full">
              {/* eslint-disable-next-line @next/next/no-img-element */}
              <img loading="lazy" decoding="async" src={url} alt={`Generated result ${index + 1}`} onError={() => setImageFailed(true)} className="w-full h-full object-contain" />
            </button>
            <button
              type="button"
              className="absolute right-2 top-2 z-20 flex h-8 w-8 items-center justify-center rounded-lg border border-white/20 bg-gray-950/85 text-white shadow-lg backdrop-blur hover:bg-gray-900 dark:bg-gray-900/90 dark:text-white dark:border-white/10 dark:hover:bg-gray-800"
              title={t("workspace.downloadImage")}
              onClick={(e) => {
                e.stopPropagation();
                downloadImage(url, `starai-image-${index + 1}.png`);
              }}
            >
              <Download size={15} />
            </button>
          </div>
        ) : (
          <div className="px-4 text-center text-sm text-gray-500 dark:text-gray-300">{t("workspace.imageLoadFailed")}</div>
        )}
      </div>
    </div>
  );
}

function downloadImage(src: string, filename: string) {
  if (typeof document === "undefined") return;
  const a = document.createElement("a");
  a.href = src;
  a.download = filename;
  a.rel = "noreferrer";
  document.body.appendChild(a);
  a.click();
  document.body.removeChild(a);
}

function copyToClipboard(text: string) {
  if (typeof navigator !== "undefined" && navigator.clipboard?.writeText) {
    return navigator.clipboard.writeText(text);
  }
  if (typeof document === "undefined") return Promise.resolve();
  const el = document.createElement("textarea");
  el.value = text;
  el.style.position = "fixed";
  el.style.opacity = "0";
  document.body.appendChild(el);
  el.select();
  document.execCommand("copy");
  document.body.removeChild(el);
  return Promise.resolve();
}

function renderInlineMarkdown(text: string, keyPrefix: string): ReactNode[] {
  return text.split(/(`[^`]+`|\*\*[^*]+\*\*)/g).filter(Boolean).map((part, idx) => {
    const key = `${keyPrefix}-${idx}`;
    if (part.startsWith("**") && part.endsWith("**")) {
      return <strong key={key} className="font-semibold text-gray-950 dark:text-gray-100">{part.slice(2, -2)}</strong>;
    }
    if (part.startsWith("`") && part.endsWith("`")) {
      return <code key={key} className="px-1.5 py-0.5 rounded-md bg-gray-100 text-[0.92em] text-gray-800 dark:bg-white/10 dark:text-gray-100">{part.slice(1, -1)}</code>;
    }
    return <span key={key}>{part}</span>;
  });
}

function RichMarkdown({ content, emptyText }: { content: string; emptyText?: string }) {
  const text = content.trim() || emptyText || "";
  const lines = text.split(/\r?\n/);
  const nodes: ReactNode[] = [];

  const pushParagraph = (parts: string[], key: string) => {
    const body = parts.join(" ").trim();
    if (!body) return;
    nodes.push(
      <p key={key} className="my-2 text-[15px] leading-7 text-gray-700 dark:text-gray-200">
        {renderInlineMarkdown(body, key)}
      </p>
    );
  };

  for (let i = 0; i < lines.length; i++) {
    const raw = lines[i];
    const line = raw.trim();
    if (!line) continue;

    if (line.startsWith("```")) {
      const code: string[] = [];
      i++;
      while (i < lines.length && !lines[i].trim().startsWith("```")) {
        code.push(lines[i]);
        i++;
      }
      nodes.push(
        <pre key={`code-${i}`} className="my-3 overflow-x-auto rounded-2xl bg-gray-950 px-4 py-3 text-xs leading-6 text-gray-100">
          <code>{code.join("\n")}</code>
        </pre>
      );
      continue;
    }

    const heading = /^(#{1,3})\s+(.+)$/.exec(line);
    if (heading) {
      const level = heading[1].length;
      const body = heading[2].replace(/#+$/, "").trim();
      if (level === 1) {
        nodes.push(<h1 key={`h1-${i}`} className="mb-3 mt-1 text-xl font-bold leading-8 text-gray-950 dark:text-gray-100">{body}</h1>);
      } else if (level === 2) {
        nodes.push(<h2 key={`h2-${i}`} className="mb-2 mt-5 text-lg font-bold leading-7 text-gray-950 dark:text-gray-100">{body}</h2>);
      } else {
        nodes.push(<h3 key={`h3-${i}`} className="mb-2 mt-4 text-base font-semibold leading-6 text-gray-900 dark:text-gray-100">{body}</h3>);
      }
      continue;
    }

    if (/^[-*]\s+/.test(line)) {
      const items: string[] = [];
      while (i < lines.length && /^[-*]\s+/.test(lines[i].trim())) {
        items.push(lines[i].trim().replace(/^[-*]\s+/, ""));
        i++;
      }
      i--;
      nodes.push(
        <ul key={`ul-${i}`} className="my-3 list-disc space-y-1.5 pl-5 text-[15px] leading-7 text-gray-700 dark:text-gray-200">
          {items.map((item, idx) => <li key={idx}>{renderInlineMarkdown(item, `ul-${i}-${idx}`)}</li>)}
        </ul>
      );
      continue;
    }

    if (/^\d+[.)]\s+/.test(line)) {
      const items: string[] = [];
      while (i < lines.length && /^\d+[.)]\s+/.test(lines[i].trim())) {
        items.push(lines[i].trim().replace(/^\d+[.)]\s+/, ""));
        i++;
      }
      i--;
      nodes.push(
        <ol key={`ol-${i}`} className="my-3 list-decimal space-y-1.5 pl-5 text-[15px] leading-7 text-gray-700 dark:text-gray-200">
          {items.map((item, idx) => <li key={idx}>{renderInlineMarkdown(item, `ol-${i}-${idx}`)}</li>)}
        </ol>
      );
      continue;
    }

    if (line.startsWith(">")) {
      const quote = line.replace(/^>\s?/, "");
      nodes.push(
      <blockquote key={`quote-${i}`} className="my-3 rounded-2xl border-l-4 border-primary/60 bg-primary/5 px-4 py-3 text-sm leading-7 text-gray-700 dark:text-gray-200">
          {renderInlineMarkdown(quote, `quote-${i}`)}
        </blockquote>
      );
      continue;
    }

    const paragraph = [line];
    while (
      i + 1 < lines.length &&
      lines[i + 1].trim() &&
      !/^(#{1,3})\s+/.test(lines[i + 1].trim()) &&
      !/^[-*]\s+/.test(lines[i + 1].trim()) &&
      !/^\d+[.)]\s+/.test(lines[i + 1].trim()) &&
      !lines[i + 1].trim().startsWith(">") &&
      !lines[i + 1].trim().startsWith("```")
    ) {
      paragraph.push(lines[i + 1].trim());
      i++;
    }
    pushParagraph(paragraph, `p-${i}`);
  }

  return <div className="rich-output min-w-0">{nodes}</div>;
}

function CopyOutputButton({ text, copied, onCopy }: { text: string; copied: boolean; onCopy: () => void }) {
  const { ts } = useI18n();
  if (!text.trim()) return null;
  const copyLabel = ts(copied ? UI_TEXT.copied : UI_TEXT.copyContent);
  return (
    <button
      type="button"
      className="inline-flex h-7 w-7 items-center justify-center rounded-lg border border-gray-200 bg-white/90 text-gray-500 shadow-sm transition hover:border-primary/40 hover:text-gray-900 dark:border-white/10 dark:bg-white/10 dark:text-gray-300 dark:hover:text-gray-100"
      onClick={onCopy}
      title={copyLabel}
      aria-label={copyLabel}
    >
      {copied ? <Check size={14} className="text-emerald-600" /> : <Copy size={14} />}
    </button>
  );
}

interface Props {
  model: Model;
  initialPrompt?: string;
  onOpenModelPicker?: () => void;
  onOpenNav?: () => void;
  onRecharge?: () => void;
}

/** Right-side input toolbar meta, aligned to h-9 controls. */
function InputToolbarMeta({
  onPricing,
  pricingLabel,
  costHint,
}: {
  onPricing?: () => void;
  pricingLabel?: string;
  costHint?: string | null;
}) {
  const { t } = useI18n();
  return (
    <div className="flex flex-col items-end justify-center gap-0.5 shrink-0 h-9">
      {costHint ? (
        <button
          type="button"
          onClick={onPricing}
          className="h-[17px] px-1.5 rounded-md text-[10px] leading-none text-gray-500 dark:text-gray-400 hover:text-primary whitespace-nowrap transition underline-offset-2 hover:underline"
          title={t("workspace.viewPricing")}
        >
          {costHint}
        </button>
      ) : onPricing ? (
        <button
          type="button"
          onClick={onPricing}
          className="h-[17px] px-1.5 rounded-md bg-gray-50 border border-gray-200 text-[10px] leading-none text-gray-600 hover:bg-gray-100 whitespace-nowrap dark:bg-white/5 dark:border-white/10 dark:text-gray-300 dark:hover:bg-white/10"
        >
          {pricingLabel || t("workspace.tokenBilling")}
        </button>
      ) : null}
      <span className="text-[10px] leading-none text-gray-300 dark:text-gray-500 whitespace-nowrap">{t("workspace.shiftEnter")}</span>
    </div>
  );
}

function resolutionRank(value: string) {
  const order = ["480p", "720p", "1080p"];
  const index = order.indexOf(value.toLowerCase());
  return index < 0 ? 0 : index;
}

function minTierForResolution(value: string) {
  return value.toLowerCase() === "1080p" ? "Standard" : "更高档位";
}

export function ModelWorkspace({ model, initialPrompt, onOpenModelPicker, onOpenNav, onRecharge }: Props) {
  const { t, td, ts, locale } = useI18n();
  const router = useRouter();
  const [prompt, setPrompt] = useState(initialPrompt || "");
  const [messages, setMessages] = useState<Message[]>([]);
  const [streaming, setStreaming] = useState(false);
  const chatAbortRef = useRef<AbortController | null>(null);
  const [chatError, setChatError] = useState("");
  const [mmMode, setMmMode] = useState(false);
  const [mmActiveTab, setMmActiveTab] = useState<"answer" | "summary">("answer");
  const [mmResults, setMmResults] = useState<MultiModelResult[]>([]);
  const [mmSummary, setMmSummary] = useState<string>("");
  const [copiedOutputKey, setCopiedOutputKey] = useState<string | null>(null);
  const [estimatedCost, setEstimatedCost] = useState<number | null>(null);
  const [estimateError, setEstimateError] = useState("");
  const [taskStatus, setTaskStatus] = useState("");
  const [taskError, setTaskError] = useState("");
  const [composerError, setComposerError] = useState("");
  const [tierUpgrade, setTierUpgrade] = useState(false);
  const [tierEntitlement, setTierEntitlement] = useState<MyEntitlementsResponse | null>(null);
  const [taskOutput, setTaskOutput] = useState<string | null>(null);
  const [taskImages, setTaskImages] = useState<string[]>([]);
  const [taskVideos, setTaskVideos] = useState<VideoResult[]>([]);
  const [taskProgress, setTaskProgress] = useState(0);
  const [mediaNotice, setMediaNotice] = useState("");
  useEffect(() => {
    if (!hasUserSession()) return;
    api<MyEntitlementsResponse>("/api/me/entitlements").then(setTierEntitlement).catch(() => setTierEntitlement(null));
  }, []);

  const resolutionLock = (key: string, value: unknown) => {
    if (key !== "resolution" || !tierEntitlement || tierEntitlement.tier_source === "disabled") return null;
    const requested = String(value || "");
    const max = tierEntitlement.entitlements?.max_resolution || "720p";
    if (resolutionRank(requested) <= resolutionRank(max)) return null;
    return td("tier.lock.resolution", "{tier} 及以上可用", { tier: minTierForResolution(requested) });
  };
  const tierUsage = tierEntitlement?.usage;
  const tierAtLimit = !!tierUsage && tierEntitlement?.tier_source !== "disabled" && tierUsage.active_jobs >= tierUsage.max_concurrent_jobs;
  const showWatermarkHint = !!tierEntitlement?.entitlements?.watermark && tierEntitlement.tier_source !== "disabled";

  const [params, setParams] = useState<Record<string, unknown>>(() => ({
    ...(model.category === "video" || model.category === "audio"
      ? { ...schemaDefaultsFromFields(model.input_schema), ...(model.default_params || {}) }
      : { ...schemaDefaults(model.input_schema), ...(model.default_params || {}) }),
  }));
  const [refImages, setRefImages] = useState<RefImage[]>([]);
  const [videoMedia, setVideoMedia] = useState<VideoMediaState>(EMPTY_VIDEO_MEDIA);
  const [audioSecondaryPrompt, setAudioSecondaryPrompt] = useState("");
  const [audioRef, setAudioRef] = useState<{ url: string; name: string } | null>(null);
  const [uploading, setUploading] = useState(false);
  const [bottom, setBottom] = useState<BottomBarState>({
    channel_key: typeof model.default_params?.channel_key === "string" ? model.default_params.channel_key : "price_first",
    fallback_enabled: true,
    web_search: false,
    timeout_sec: 30,
    asset_ids: [],
    files: [],
  });
  const [deepThink, setDeepThink] = useState(false);
  const [menuWallet, setMenuWallet] = useState<{ compute_balance?: number } | null>(null);
  const [conversationId, setConversationId] = useState<string>("");
  const [historyOpen, setHistoryOpen] = useState(false);
  const [historyItems, setHistoryItems] = useState<HistoryItem[]>([]);
  const [historyError, setHistoryError] = useState("");
  const [deletingHistoryId, setDeletingHistoryId] = useState("");
  const [seedanceFamily, setSeedanceFamily] = useState<Model[]>([]);
  const [seedanceMenuOpen, setSeedanceMenuOpen] = useState(false);
  const [notifOpen, setNotifOpen] = useState(false);
  const [notifItems, setNotifItems] = useState<
    { id: number; title: string; content: string; type?: string; is_read: boolean; created_at: string; work_public_id?: string }[]
  >([]);
  const unread = useNotificationStore((s) => s.unread);
  const setUnread = useNotificationStore((s) => s.setUnread);
  const decrementUnread = useNotificationStore((s) => s.decrementUnread);
  const clearUnread = useNotificationStore((s) => s.clearUnread);
  const [notifLoading, setNotifLoading] = useState(false);
  const [notifNeedLogin, setNotifNeedLogin] = useState(false);
  const [homeCards, setHomeCards] = useState<
    { key: string; title: string; description?: string; icon_url?: string; icon_emoji?: string; theme: string }[]
  >([]);
  const [channelPresets, setChannelPresets] = useState<ChannelPreset[]>([]);
  const [modelMap, setModelMap] = useState<Record<string, { icon_url?: string; display_name?: string }>>({});
  const [chatModels, setChatModels] = useState<ChatModelOption[]>([]);
  const [selectedAnswerCodes, setSelectedAnswerCodes] = useState<string[]>([]);
  const [selectedSummaryCode, setSelectedSummaryCode] = useState("");
  const [selectionChannelKey, setSelectionChannelKey] = useState("");
  const [customSelectionEnabled, setCustomSelectionEnabled] = useState(false);
  const [draftAnswerCodes, setDraftAnswerCodes] = useState<string[]>([]);
  const [draftSummaryCode, setDraftSummaryCode] = useState("");
  const [modelSearch, setModelSearch] = useState("");
  const [modelSelectionError, setModelSelectionError] = useState("");
  const [compactBadge, setCompactBadge] = useState(false);
  const [badgeOpen, setBadgeOpen] = useState(false);
  const [pricingOpen, setPricingOpen] = useState(false);
  const [fallbackImageCount, setImageCount] = useState(1);
  const [fallbackImageRatio, setImageRatio] = useState("1:1");
  const [fallbackImageSize, setImageSize] = useState("1K");
  const { languages: generationLanguages, selectedCode: languageCode, setSelectedCode: setLanguageCode, selectedLanguage } = useGenerationLanguages();
  const bottomRef = useRef<HTMLDivElement>(null);
  const mediaPollRef = useRef<(() => void) | null>(null);
  const mediaRequestRef = useRef(0);
  const openedTaskNoRef = useRef("");
  useEffect(() => () => {
    mediaRequestRef.current += 1;
    mediaPollRef.current?.();
  }, [model.code]);
  useEffect(() => {
    if (!mediaNotice) return;
    const timer = window.setTimeout(() => setMediaNotice(""), 3200);
    return () => window.clearTimeout(timer);
  }, [mediaNotice]);
  useEffect(() => {
    const raw = window.sessionStorage.getItem(activeTaskStorageKey(model.code));
    if (!raw) return;
    let taskNo = "";
    try {
      taskNo = String((JSON.parse(raw) as { task_no?: string }).task_no || "");
    } catch {
      return;
    }
    if (!taskNo) return;
    let cancelled = false;
    const requestVersion = ++mediaRequestRef.current;
    void (async () => {
      try {
        const task = await api<{ status: string; output?: Record<string, unknown>; error_message?: string }>(`/api/tasks/${taskNo}`);
        if (cancelled || requestVersion !== mediaRequestRef.current) return;
        let progress = fallbackProgress(task.status);
        if (!isSucceededStatus(task.status) && !isFailedStatus(task.status)) {
          try {
            const events = await api<unknown[]>(`/api/tasks/${taskNo}/events`);
            const reported = latestProgressFromEvents(events);
            if (reported >= 0) progress = reported;
          } catch {
            /* keep the last known fallback */
          }
        }
        const media = extractTaskOutput(task.output || {});
        setTaskStatus(task.status);
        setTaskError(isFailedStatus(task.status) ? task.error_message?.trim() || "" : "");
        setTaskOutput(media.videoURLs[0]?.url || media.audioURL || media.imageURLs[0] || null);
        setTaskImages(media.imageURLs);
        setTaskVideos(media.videoURLs);
        setTaskProgress(terminalTaskProgress(task.status, progress));
        if (isSucceededStatus(task.status) || isFailedStatus(task.status)) return;
        mediaPollRef.current = pollAsync(async (signal) => {
          const nextTask = await api<{ status: string; output?: Record<string, unknown>; error_message?: string }>(`/api/tasks/${taskNo}`, { signal });
          if (signal.aborted || cancelled) return;
          setTaskStatus(nextTask.status);
          setTaskError(isFailedStatus(nextTask.status) ? nextTask.error_message?.trim() || t("workspace.generationFailed") : "");
          if (nextTask.status === "succeeded") {
            const nextMedia = extractTaskOutput(nextTask.output || {});
            setTaskOutput(nextMedia.videoURLs[0]?.url || nextMedia.audioURL || nextMedia.imageURLs[0] || null);
            setTaskImages(nextMedia.imageURLs);
            setTaskVideos(nextMedia.videoURLs);
            setTaskProgress(100);
            mediaPollRef.current?.();
            return;
          }
          if (isFailedStatus(nextTask.status)) {
            mediaPollRef.current?.();
            return;
          }
          try {
            const events = await api<unknown[]>(`/api/tasks/${taskNo}/events`, { signal });
            if (signal.aborted) return;
            const reported = latestProgressFromEvents(events);
            if (reported >= 0) setTaskProgress((current) => Math.max(current, reported));
          } catch {
            if (!signal.aborted) setTaskProgress((current) => fallbackProgress(nextTask.status, current));
          }
        }, 2000);
      } catch {
        /* the saved task is no longer available */
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [model.code, t]);
  // IMPORTANT:
  // Your project uses a "pseudo model" for multi-collab chat (seeded as code=multi_collab_chat),
  // and historically it was still under category="chat". So multi-collab mode must be detected by code too,
  // otherwise we'd accidentally downgrade it to single-chat UI and break channel/timeout + mm SSE.
  const isMultiCollab = model.category === "multi_collab" || model.code === "multi_collab_chat";
  const isChatSingle = model.category === "chat" && !isMultiCollab;
  const isChat = isChatSingle || isMultiCollab;
  const isImage = model.category === "image";
  const isVideo = model.category === "video";
  const isAudio = model.category === "audio";
  const currentPreset = useMemo(
    () => (isMultiCollab ? channelPresets.find((preset) => preset.key === bottom.channel_key) : undefined),
    [isMultiCollab, channelPresets, bottom.channel_key]
  );
  const presetAnswerCodes = useMemo(
    () => normalizeModelCodes(currentPreset?.answer_model_codes?.length ? currentPreset.answer_model_codes : currentPreset?.model_codes),
    [currentPreset]
  );
  const presetSummaryCodes = useMemo(() => normalizeModelCodes(currentPreset?.summary_model_codes), [currentPreset]);
  const activeAnswerCodes = useMemo(
    () => selectionChannelKey === bottom.channel_key && selectedAnswerCodes.length > 0 ? selectedAnswerCodes : presetAnswerCodes,
    [selectionChannelKey, bottom.channel_key, selectedAnswerCodes, presetAnswerCodes]
  );
  const activeSummaryCode =
    selectionChannelKey === bottom.channel_key && selectedSummaryCode ? selectedSummaryCode : presetSummaryCodes[0] || "";
  const workbenchInputSchema = useMemo<Record<string, unknown>>(
    () => (isAudio ? singleResultAudioSchema(model.input_schema) : sizeBasedVideoSchema(model.input_schema, model.runtime_rule, model.default_params)),
    [isAudio, model.input_schema, model.runtime_rule, model.default_params]
  );
  const imageOptionSchema = useMemo(() => {
    if (!isImage) return {};
    const source = (workbenchInputSchema || {}) as Record<string, any>;
    const properties = { ...schemaProperties(source) };
    delete properties.max_reference_images;
    return { ...source, properties };
  }, [isImage, workbenchInputSchema, model.runtime_rule]);
  const imageProperties = schemaProperties(imageOptionSchema);
  const imageCount = imageProperties.count || imageProperties.n ? Number(params.count ?? params.n ?? fallbackImageCount) : fallbackImageCount;
  const imageRatio = imageProperties.aspect_ratio ? String(params.aspect_ratio ?? fallbackImageRatio) : fallbackImageRatio;
  const imageSize = imageProperties.image_size ? String(params.image_size ?? fallbackImageSize) : fallbackImageSize;
  const hasSchemaFields = Object.keys(schemaProperties(workbenchInputSchema)).length > 0;
  const tag = CATEGORY_TAG[model.category] || { label: model.category, labelKey: `modelCategory.${model.category}`, className: "bg-gray-100 text-gray-600" };
  const modelName = td(`model.${model.code}.name`, model.display_name);
  const modelDescription = td(`model.${model.code}.description`, model.description || t("workspace.defaultModelDesc"));
  const modelCategoryLabel = td(`modelCategory.${model.category}`, t(tag.labelKey), { category: model.category });
  const caps = (model.runtime_rule as any)?.capabilities || {};
  const acceptsImages = modelAcceptsImages(caps);
  const capWebSearch = !!caps.web_search;
  useEffect(() => {
    if (!isChatSingle || acceptsImages) return;
    setBottom((prev) => {
      const files = prev.files.filter((file) => !isImageAttachment(file.name));
      return files.length === prev.files.length ? prev : { ...prev, files };
    });
  }, [isChatSingle, acceptsImages]);
  const capDeepThink = !!caps.deep_think;
  const reasoningConfig = ((model.runtime_rule as any)?.reasoning || {}) as Record<string, unknown>;
  const rawMaxRefImages = (model.runtime_rule as any)?.image?.max_reference_images ?? (model.default_params as any)?.max_reference_images;
  const maxRefImages = Math.max(
    0,
    Math.min(
      20,
      rawMaxRefImages === undefined || rawMaxRefImages === null || rawMaxRefImages === "" ? 4 : Number(rawMaxRefImages) || 0
    )
  );
  const imageRuntime = ((model.runtime_rule as any)?.image || {}) as Record<string, unknown>;
  const imageAdapter = String((model.runtime_rule as any)?.upstream?.adapter || "").toLowerCase();
  const isAliyunQwenImage = isImage && imageAdapter === "aliyun_qwen_image_v3";
  const isOpenAIImages = isImage && imageAdapter === "openai_images";
  const imageCountOptions = Array.isArray(imageRuntime.count_options)
    ? imageRuntime.count_options.map(Number).filter((value) => Number.isFinite(value) && value > 0)
    : undefined;
  const imageCountMax = imageCountLimit(model.code, Math.max(1, Number(imageRuntime.count_max || 50)));
  const configuredImageSizeTiers = Array.isArray(imageRuntime.supported_size_tiers) ? imageRuntime.supported_size_tiers : imageRuntime.supported_sizes;
  const imageSizeTiers = Array.isArray(configuredImageSizeTiers)
    ? configuredImageSizeTiers.filter((value): value is ImageSizeTier => ["1K", "2K", "4K"].includes(String(value)))
    : undefined;
  const imageRatios = Array.isArray(imageRuntime.supported_ratios)
    ? imageRuntime.supported_ratios.filter((value): value is ImageAspectRatio => ALL_RATIOS.includes(String(value) as ImageAspectRatio))
    : undefined;
  const imageAllowsAutoRatio = imageRuntime.allow_auto_ratio === true;
  const videoConfig = parseVideoRuntime(model.runtime_rule);
  const audioConfig = parseAudioRuntime(model.runtime_rule);
  const isSeedance2 = isVideo && videoConfig.upload_profile === "seedance_2";
  const isMiniMaxH3 = isVideo && videoConfig.upload_profile === "minimax_h3";
  const isGatewayVideo = isVideo && (videoConfig.upload_profile === "gateway_reference" || (model.runtime_rule as any)?.upstream?.adapter === "zex_video");
  const isGrokVideo = isGatewayVideo && ["zex_grok_imagine_video_1_5", "zex_grok_imagine_video_1_5_fast"].includes(String(model.runtime_rule?.template_key || ""));
  const isZexMiniMax = isGatewayVideo && (/^zex_minimax_h3/.test(String(model.runtime_rule?.template_key || "")) || /^minimax-h3(?:-max)?$/.test(String(model.code)));
  const stackVideoInput = isSeedance2 || isZexMiniMax || (isGatewayVideo && String(model.runtime_rule?.template_key || "").startsWith("zex_seedance_2_0"));
  const isAliyunMultimodal = isVideo && videoConfig.upload_profile === "aliyun_multimodal";
  const isAliyunHappyHorse = isVideo && String(videoConfig.upload_profile || "").startsWith("aliyun_happyhorse_");
  const isVeoReference = isVideo && videoConfig.upload_profile === "veo_reference";
  const videoAdapter = String((model.runtime_rule as any)?.upstream?.adapter || "").toLowerCase();
  const veoIdentity = `${model.code} ${model.display_name}`.toLowerCase();
  const isLegacyVeoFlFramePair =
    videoConfig.upload_profile === "frame_pair" &&
    /(^|[-_\s])veo($|[-_\s\d])/.test(veoIdentity) &&
    /(^|[-_\s])fl($|[-_\s])/.test(veoIdentity);
  const isVeoFramePair =
    isVideo &&
    (videoConfig.upload_profile === "veo_frame_pair" ||
      videoAdapter === "veo_frame_pair_v1" ||
      isLegacyVeoFlFramePair);
  const isFramePairUpload =
    isVideo && !isGatewayVideo && (videoConfig.upload_profile === "frame_pair" || videoConfig.upload_profile === "first_frame" || isVeoFramePair);
  const videoUploadConfig = isVeoFramePair
    ? {
        ...videoConfig,
        upload_profile: "veo_frame_pair" as const,
        min_reference_images: 0,
        max_reference_images: 0,
        reference_images: { ...(videoConfig.reference_images || {}), max: 0 },
      }
    : isGatewayVideo && ["frame_pair", "first_frame"].includes(String(videoConfig.upload_profile))
      ? { ...videoConfig, upload_profile: "aliyun_multimodal" as const }
      : videoConfig;
  const isOmniReference = isVideo && videoConfig.upload_profile === "omni_reference";
  const isEnhancedVideoMaterial = isSeedance2 || isMiniMaxH3 || isGatewayVideo || isAliyunMultimodal || isAliyunHappyHorse || isVeoReference || isOmniReference;
  const fixedHappyHorseMode = videoConfig.upload_profile === "aliyun_happyhorse_first_frame"
    ? "first_frame"
    : videoConfig.upload_profile === "aliyun_happyhorse_reference" || videoConfig.upload_profile === "aliyun_happyhorse_edit"
      ? "reference"
      : "text";
  const materialModeKey = videoConfig.mode_param || "generation_mode";
  const materialModeEnum = schemaProperties(workbenchInputSchema)[materialModeKey]?.enum || [];
  const collapsedReferenceModes = collapseReferenceModeOptions(videoConfig.upload_profile, materialModeEnum);
  const rawMaterialMode = String(isAliyunHappyHorse ? fixedHappyHorseMode : params[materialModeKey] || "text");
  const videoMaterialMode = !isAliyunHappyHorse && collapsedReferenceModes && isReferenceMaterialMode(rawMaterialMode)
    ? collapsedReferenceModes.displayMode
    : rawMaterialMode;
  const materialParams = useMemo(
    () => String(params[materialModeKey] || "") === videoMaterialMode ? params : { ...params, [materialModeKey]: videoMaterialMode },
    [params, materialModeKey, videoMaterialMode]
  );
  const videoReferenceBudget = videoReferenceCapacity(videoConfig, videoMedia, videoMaterialMode);
  const veoFirstFrameAssets = useMemo(
    () => (videoMedia.first_frame ? [videoMedia.first_frame] : []),
    [videoMedia.first_frame]
  );
  const veoLastFrameAssets = useMemo(
    () => (videoMedia.last_frame ? [videoMedia.last_frame] : []),
    [videoMedia.last_frame]
  );
  const videoTaskMedia = useMemo(
    () => selectVideoTaskMedia(materialParams, isVeoFramePair ? { ...videoMedia, reference_images: [] } : videoMedia, model.runtime_rule),
    [materialParams, model.runtime_rule, isVeoFramePair, videoMedia]
  );
  const videoRequestParams = useMemo(() => {
    const normalized = { ...normalizeSizeBasedVideoParams(materialParams, model.runtime_rule) };
    if (collapsedReferenceModes && isReferenceMaterialMode(String(normalized[materialModeKey] || ""))) {
      normalized[materialModeKey] = inferSubmittedReferenceMode(
        videoMedia.reference_images.length,
        videoMedia.reference_videos.length,
        videoMedia.reference_audios.length,
        materialModeEnum,
      );
    }
    return normalized;
  }, [materialParams, model.runtime_rule, collapsedReferenceModes, materialModeKey, videoMedia, materialModeEnum]);
  const videoMentionsEnabled = isVideo && supportsVideoPromptReferences(model);
  const promptReferences = useMemo(() => videoMentionsEnabled ? videoPromptReferences(params, videoTaskMedia, model.runtime_rule) : [], [videoMentionsEnabled, params, videoTaskMedia, model.runtime_rule]);
  const referenceImageMode = isEnhancedVideoMaterial ? videoMaterialMode : undefined;
  const maxVideoAssetRefs = acceptsVideoReferenceImages(videoConfig, referenceImageMode)
    ? videoReferenceCapacity(videoConfig, videoMedia, referenceImageMode).reference_images
    : 0;
  const promptPlaceholder = isChat
    ? t("workspace.placeholder.chat")
    : isVideo
    ? (videoConfig.prompt_hint ? ts(videoConfig.prompt_hint) : t("workspace.placeholder.video"))
    : isAudio
    ? (audioConfig.prompt_hint ? ts(audioConfig.prompt_hint) : t("workspace.placeholder.audio"))
    : t("workspace.placeholder.image");
  const mediaPricingLabel = model.price_rule?.billing_type === "per_token" ? t("workspace.tokenBilling")
    : model.price_rule?.billing_type === "per_second" ? ts("按秒计费")
    : model.price_rule?.billing_type === "per_image" ? ts("按张计费")
    : model.price_rule?.billing_type === "dynamic" ? ts("动态计费")
    : ts("按次计费");
  const perRunEstimate = estimatedCost != null ? t("workspace.estimatePerRun", { value: estimatedCost.toFixed(2) }) : "";
  const videoCostHint = perRunEstimate
    ? withSecondsSettlementNote(model.price_rule?.billing_type, perRunEstimate, t("workspace.settleByOutputSeconds"))
    : null;
  const referenceAssetIds = useMemo(
    () =>
      [
        ...refImages.map((x) => x.public_id),
        videoTaskMedia.first_frame?.public_id,
        videoTaskMedia.last_frame?.public_id,
        ...(!isVeoFramePair ? videoTaskMedia.reference_images.map((x) => x.public_id) : []),
        ...videoTaskMedia.reference_videos.map((x) => x.public_id),
        ...videoTaskMedia.reference_audios.map((x) => x.public_id),
      ].filter((x): x is string => !!x),
    [
      refImages,
      isVeoFramePair,
      videoTaskMedia.first_frame,
      videoTaskMedia.last_frame,
      videoTaskMedia.reference_images,
      videoTaskMedia.reference_videos,
      videoTaskMedia.reference_audios,
    ]
  );

  const initializationKey = useMemo(() => {
    // Ignore translated presentation fields only at their known config paths.
    const schemaLabels = ["title", "description", "placeholder", "x-enum-labels", "enumLabels"];
    const presentationFields = new Map<unknown, string[]>([[workbenchInputSchema, schemaLabels]]);
    for (const prop of Object.values(schemaProperties(workbenchInputSchema))) presentationFields.set(prop, schemaLabels);
    const video = model.runtime_rule?.video as Record<string, any> | undefined;
    presentationFields.set(model.runtime_rule?.audio, ["prompt_hint", "secondary_prompt_hint"]);
    presentationFields.set(video, ["prompt_hint"]);
    for (const slot of [video?.frames?.first, video?.frames?.last, video?.reference_images, video?.reference_videos, video?.reference_audios]) presentationFields.set(slot, ["label"]);
    const configKey = JSON.stringify([workbenchInputSchema, model.runtime_rule], function (key, value) {
      return presentationFields.get(this)?.includes(key) ? undefined : value;
    });
    return JSON.stringify([model.code, initialPrompt, model.default_params, configKey, isVideo, isAudio, isImage, capDeepThink, reasoningConfig.default_enabled, imageAllowsAutoRatio, imageCountMax]);
  }, [model.code, initialPrompt, model.default_params, workbenchInputSchema, model.runtime_rule, isVideo, isAudio, isImage, capDeepThink, reasoningConfig.default_enabled, imageAllowsAutoRatio, imageCountMax]);
  const initializedParamsKeyRef = useRef("");

  useEffect(() => {
    if (initializedParamsKeyRef.current === initializationKey) return;
    initializedParamsKeyRef.current = initializationKey;
    const secondaryKey = parseAudioRuntime(model.runtime_rule).secondary_prompt_key || "style_prompt";
    const defaults = { ...schemaDefaultsFromFields(workbenchInputSchema), ...model.default_params };
    setParams({
      ...(isVideo || isAudio
        ? { ...schemaDefaultsFromFields(workbenchInputSchema), ...defaults }
        : { ...schemaDefaults(workbenchInputSchema), ...defaults }),
      ...(isAudio ? { count: undefined, n: undefined } : {}),
    });
    setRefImages([]);
    setVideoMedia(EMPTY_VIDEO_MEDIA);
    setAudioSecondaryPrompt(String(defaults[secondaryKey] ?? ""));
    setAudioRef(null);
    if (isImage) {
      setImageCount(clampGenerationCount(Number(defaults.count ?? defaults.n ?? 1) || 1, imageCountMax).count);
      setImageSize(defaultImageSizeForConfig(model.runtime_rule, defaults));
      const defaultRatio = String(defaults.aspect_ratio || "1:1");
      setImageRatio(defaultRatio === "auto" && imageAllowsAutoRatio ? "auto" : normalizeRatio(defaultRatio));
    }
    setBottom((prev) => ({
      ...prev,
      channel_key: typeof defaults.channel_key === "string" && defaults.channel_key ? defaults.channel_key : prev.channel_key,
    }));
    setDeepThink(capDeepThink && reasoningConfig.default_enabled === true);
    setPrompt(initialPrompt || "");
  }, [initializationKey, model.code, initialPrompt, isVideo, isAudio, isImage, workbenchInputSchema, model.default_params, model.runtime_rule, capDeepThink, reasoningConfig.default_enabled, imageAllowsAutoRatio, imageCountMax]);

  const estimateBody = useMemo(() => {
    const selectedAssets = bottom.asset_ids?.length ? { asset_ids: bottom.asset_ids } : {};
    const selectedReferenceAssets = referenceAssetIds.length ? { reference_asset_ids: referenceAssetIds } : {};
    const languageParams = buildLanguageParams(selectedLanguage);
    const bodyParams = isVideo
      ? { ...buildVideoTaskParams(videoRequestParams, videoTaskMedia, model.runtime_rule), ...languageParams, ...selectedAssets, ...selectedReferenceAssets }
      : isAudio
        ? {
            ...buildAudioTaskParams(singleResultAudioParams(params), prompt, audioSecondaryPrompt, model.runtime_rule),
            ...(audioRef?.url ? { reference_audio: audioRef.url } : {}),
            ...selectedAssets,
          }
        : isImage
        ? {
            ...params,
            ...buildImageGenerationParams({ count: imageCount, ratio: imageRatio, imageSize }),
            ...(imageProperties.size ? { size: params.size } : {}),
            ...(isAliyunQwenImage ? { aspect_ratio: undefined, image_size: undefined, size: params.size === "auto" ? undefined : params.size } : {}),
            ...languageParams,
            ...(refImages.length ? { reference_images: refImages.map((x) => x.url) } : {}),
            ...selectedAssets,
            ...selectedReferenceAssets,
          }
        : {
            ...params,
            ...(isMultiCollab
              ? {
                  channel_key: bottom.channel_key,
                  fallback_enabled: bottom.fallback_enabled,
                  ...(customSelectionEnabled && activeAnswerCodes.length >= 2 && activeSummaryCode
                    ? { answer_model_codes: activeAnswerCodes, summary_model_codes: [activeSummaryCode] }
                    : {}),
                }
              : {}),
            ...selectedAssets,
          };
    return JSON.stringify({ params: bodyParams });
  }, [
    model.code,
    params,
    videoRequestParams,
    videoTaskMedia,
    isVideo,
    isImage,
    isAudio,
    isAliyunQwenImage,
    imageProperties.size,
    model.runtime_rule,
    imageCount,
    imageRatio,
    imageSize,
    selectedLanguage,
    refImages,
    prompt,
    audioSecondaryPrompt,
    audioRef,
    bottom.asset_ids,
    bottom.channel_key,
    bottom.fallback_enabled,
    isMultiCollab,
    activeAnswerCodes,
    activeSummaryCode,
    customSelectionEnabled,
    referenceAssetIds,
  ]);

  useEffect(() => {
    let active = true;
    const controller = new AbortController();
    setEstimatedCost(null);
    setEstimateError("");
    // Coalesce rapid edits and prevent an old quote from replacing the selected tier.
    const timer = window.setTimeout(() => {
      api<{ estimated_cost: number }>(`/api/models/${model.code}/estimate`, {
        method: "POST", body: estimateBody, signal: controller.signal,
      }).then((r) => {
        if (!active) return;
        setEstimatedCost(r.estimated_cost);
        setEstimateError("");
      }).catch((err) => {
        if (!active || err?.name === "AbortError") return;
        setEstimatedCost(null);
        if (isMultiCollab) setEstimateError(err instanceof Error ? err.message : t("workspace.modelPriceMissing"));
      });
    }, 180);
    return () => { active = false; window.clearTimeout(timer); controller.abort(); };
  }, [model.code, model.price_rule, estimateBody, isMultiCollab, t]);

  useEffect(() => {
    if (!isChat) return;
    api<{ items: { key: string; title: string; description?: string; icon_url?: string; icon_emoji?: string; theme: string }[] }>(
      "/api/home/cards"
    )
      .then((r) => setHomeCards(r.items || []))
      .catch(() => setHomeCards([]));
  }, [isChat]);

  useEffect(() => {
    if (!isChat) return;
    apiCached<{ items: ChannelPreset[] }>("/api/channel-presets")
      .then((r) => setChannelPresets(r.items || []))
      .catch(() => setChannelPresets([]));
    apiCached<any[]>("/api/models?category=chat")
      .then((items) => {
        const map: Record<string, { icon_url?: string; display_name?: string }> = {};
        const options: ChatModelOption[] = [];
        for (const m of items || []) {
          if (m && typeof m.code === "string") {
            map[m.code] = { icon_url: m.icon_url || undefined, display_name: m.display_name || undefined };
            if (m.category === "chat" && m.code !== "multi_collab_chat") {
              options.push({
                code: m.code,
                display_name: m.display_name || m.code,
                icon_url: m.icon_url || undefined,
                description: m.description || undefined,
              });
            }
          }
        }
        setModelMap(map);
        setChatModels(options);
      })
      .catch(() => {
        setModelMap({});
        setChatModels([]);
      });
  }, [isChat]);

  // Initialize the channel preset once per model. After this runs, the user is
  // free to switch presets via BottomBar without being forced back to default.
  const channelInitRef = useRef<string>("");
  useEffect(() => {
    if (!isMultiCollab || channelPresets.length === 0) return;
    if (channelInitRef.current === model.code) return;
    channelInitRef.current = model.code;
    const defaultKey = typeof model.default_params?.channel_key === "string" ? model.default_params.channel_key : "";
    const nextKey =
      defaultKey && channelPresets.some((p) => p.key === defaultKey)
        ? defaultKey
        : channelPresets.some((p) => p.key === bottom.channel_key)
          ? bottom.channel_key
          : channelPresets[0].key;
    if (nextKey && nextKey !== bottom.channel_key) {
      const preset = channelPresets.find((p) => p.key === nextKey);
      setBottom((prev) => ({ ...prev, channel_key: nextKey, fallback_enabled: preset?.is_fallback_enabled ?? prev.fallback_enabled }));
    }
  }, [isMultiCollab, channelPresets, model.code, model.default_params, bottom.channel_key]);

  const collabSelectionInitRef = useRef("");
  useEffect(() => {
    if (!isMultiCollab) {
      collabSelectionInitRef.current = "";
      return;
    }
    if (!currentPreset) return;
    const initKey = `${model.code}:${currentPreset.key}`;
    if (collabSelectionInitRef.current === initKey) return;
    collabSelectionInitRef.current = initKey;
    setSelectedAnswerCodes(presetAnswerCodes);
    setSelectedSummaryCode(presetSummaryCodes[0] || "");
    setSelectionChannelKey(currentPreset.key);
    setCustomSelectionEnabled(false);
  }, [isMultiCollab, currentPreset, model.code, presetAnswerCodes, presetSummaryCodes]);

  useEffect(() => {
    if (!isChat) return;
    const calc = () => {
      // Compact when window is narrow or height is small (e.g. browser zoom).
      const w = window.innerWidth;
      const h = window.innerHeight;
      setCompactBadge(w < 1024 || h < 820);
    };
    calc();
    window.addEventListener("resize", calc);
    return () => window.removeEventListener("resize", calc);
  }, [isChat]);

  useEffect(() => {
    const onDocClick = (e: MouseEvent) => {
      const target = e.target as HTMLElement | null;
      if (!target) return;
      if (!target.closest("[data-starai-history]")) setHistoryOpen(false);
      if (!target.closest("[data-starai-notif]")) setNotifOpen(false);
      if (!target.closest("[data-seedance-switcher]")) setSeedanceMenuOpen(false);
    };
    document.addEventListener("pointerdown", onDocClick, true);
    return () => document.removeEventListener("pointerdown", onDocClick, true);
  }, []);

  useNotificationPolling();

  const openNotif = () => {
    const next = !notifOpen;
    setNotifOpen(next);
    if (!next) return;
    if (!hasUserSession()) {
      setNotifNeedLogin(true);
      setNotifItems([]);
      setNotifLoading(false);
      return;
    }
    setNotifNeedLogin(false);
    setNotifLoading(true);
    api<{
      items: { id: number; title: string; content: string; type?: string; is_read: boolean; created_at: string; work_public_id?: string }[];
      unread: number;
    }>("/api/notifications")
      .then((r) => {
        setNotifItems(r.items || []);
        setUnread(r.unread || 0);
      })
      .catch(() => {
        setNotifItems([]);
      })
      .finally(() => setNotifLoading(false));
  };

  const openNotification = (id: number) => {
    const item = notifItems.find((n) => n.id === id);
    if (!item) return;
    if (!item.is_read) void markNotifRead(id);
    const path = notificationWorkPath(item.work_public_id);
    if (path) router.push(path);
  };

  const markNotifRead = async (id: number) => {
    const item = notifItems.find((n) => n.id === id);
    if (!item || item.is_read) return;
    try {
      await api(`/api/notifications/${id}/read`, { method: "POST" });
      setNotifItems((prev) => prev.map((n) => (n.id === id ? { ...n, is_read: true } : n)));
      decrementUnread();
    } catch {
      /* ignore */
    }
  };

  const markAllRead = async () => {
    try {
      await api("/api/notifications/read-all", { method: "POST" });
      setNotifItems((prev) => prev.map((n) => ({ ...n, is_read: true })));
      clearUnread();
    } catch {
      /* ignore */
    }
  };

  useEffect(() => {
    const family = videoFamilyId(model);
    if (!family) {
      setSeedanceFamily([]);
      return;
    }
    let active = true;
    apiForLocaleCached<Model[]>("/api/models?category=video", locale)
      .then((items) => {
        if (!active) return;
        const grouped = groupSeedanceModels(Array.isArray(items) ? items : []).find((entry) => entry.kind === "seedance" && entry.family === family);
        setSeedanceFamily(grouped?.kind === "seedance" ? grouped.models : []);
      })
      .catch(() => {
        if (active) setSeedanceFamily([]);
      });
    return () => {
      active = false;
    };
  }, [locale, model]);

  const openSeedanceModel = (code: string) => {
    setSeedanceMenuOpen(false);
    if (code === model.code) return;
    router.push(`/app/models/${encodeURIComponent(code)}`);
  };

  const deleteHistoryItem = async (item: HistoryItem) => {
    if (!window.confirm(t("common.confirmDeleteHistory"))) return;
    setHistoryError("");
    setDeletingHistoryId(item.id);
    try {
      if (item.kind === "chat") {
        await api(`/api/chat/conversations/${encodeURIComponent(item.id)}`, { method: "DELETE" });
        setHistoryItems((items) => items.filter((entry) => entry.id !== item.id));
        if (conversationId === item.id) {
          setMessages([]);
          setConversationId("");
          setMmMode(false);
          setMmResults([]);
          setMmSummary("");
        }
        return;
      }
      await api(`/api/tasks/${encodeURIComponent(item.id)}`, { method: "DELETE" });
      setHistoryItems((items) => items.filter((entry) => entry.id !== item.id));
      let savedTaskNo = "";
      try {
        const raw = window.sessionStorage.getItem(activeTaskStorageKey(model.code));
        savedTaskNo = raw ? String((JSON.parse(raw) as { task_no?: string }).task_no || "") : "";
      } catch {
        savedTaskNo = "";
      }
      if (openedTaskNoRef.current === item.id || savedTaskNo === item.id) {
        openedTaskNoRef.current = "";
        mediaRequestRef.current += 1;
        mediaPollRef.current?.();
        window.sessionStorage.removeItem(activeTaskStorageKey(model.code));
        setPrompt("");
        setTaskStatus("");
        setTaskError("");
        setTaskOutput(null);
        setTaskImages([]);
        setTaskVideos([]);
        setTaskProgress(0);
      }
    } catch (err) {
      setHistoryError(err instanceof Error ? err.message : t("common.deleteFailed"));
    } finally {
      setDeletingHistoryId("");
    }
  };

  const openHistory = () => {
    const next = !historyOpen;
    setHistoryOpen(next);
    if (next) {
      if (isChat) {
        api<{ public_id: string; title?: string | null; updated_at: string }[]>(
          `/api/chat/conversations?model_code=${encodeURIComponent(model.code)}`
        )
          .then((items) =>
            setHistoryItems((items || []).map((item) => ({ id: item.public_id, kind: "chat", title: item.title, updated_at: item.updated_at })))
          )
          .catch(() => setHistoryItems([]));
        return;
      }
      const taskType = isVideo ? "video" : isAudio ? "audio" : "image";
      api<{ items: Array<{ task_no: string; status: string; input?: Record<string, unknown>; created_at: string; finished_at?: string }> }>(
        `/api/tasks?model_code=${encodeURIComponent(model.code)}&type=${taskType}&page_size=50`
      )
        .then((res) =>
          setHistoryItems(
            (res.items || []).map((item) => ({
              id: item.task_no,
              kind: "task",
              title:
                typeof item.input?.user_prompt === "string" && item.input.user_prompt.trim()
                  ? item.input.user_prompt
                  : typeof item.input?.prompt === "string"
                    ? item.input.prompt
                    : item.task_no,
              updated_at: item.finished_at || item.created_at,
              status: item.status,
            }))
          )
        )
        .catch(() => setHistoryItems([]));
    }
  };

  const loadConversation = async (publicId: string) => {
    try {
      const conv = await api<{
        public_id: string;
        messages: { role: string; content: string; reasoning_content?: string }[];
      }>(`/api/chat/conversations/${publicId}`);
      const raw = conv.messages || [];
      const displayMessages: Message[] = [];
      let restoredResults: MultiModelResult[] = [];
      let restoredSummary = "";

      for (const m of raw) {
        if (m.role === "user") {
          displayMessages.push({ role: "user", content: m.content });
          continue;
        }
        if (m.role !== "assistant") continue;
        if (!isMultiCollab) {
          displayMessages.push({ role: "assistant", content: m.content, reasoning_content: m.reasoning_content });
          continue;
        }
        const snap = parseMultiCollabSnapshot(m.content) || (m.content.trim() ? { type: "multi_collab" as const, summary: m.content, results: [] } : null);
        if (snap) displayMessages.push({ role: "assistant", content: snap.summary, multiRound: snap });
      }
      if (isMultiCollab) {
        const latestIndex = displayMessages.findLastIndex((item) => item.multiRound);
        const latestSnapshot = latestIndex >= 0 ? displayMessages[latestIndex].multiRound : undefined;
        if (latestSnapshot) {
          restoredSummary = latestSnapshot.summary;
          restoredResults = latestSnapshot.results;
          displayMessages.splice(latestIndex, 1);
        }
      }

      setMessages(displayMessages);
      if (isMultiCollab && (restoredSummary || restoredResults.length > 0)) {
        setMmMode(true);
        setMmResults(restoredResults);
        setMmSummary(restoredSummary);
        setMmActiveTab(restoredSummary ? "summary" : "answer");
      } else {
        setMmMode(false);
        setMmResults([]);
        setMmSummary("");
      }
      setConversationId(conv.public_id);
      openedTaskNoRef.current = "";
      setTaskStatus("");
      setTaskError("");
      setTaskOutput(null);
      setTaskImages([]);
      setTaskVideos([]);
      setHistoryOpen(false);
    } catch {
      /* ignore */
    }
  };

  const loadTaskHistory = async (taskNo: string) => {
    try {
      const task = await api<{
        task_no: string;
        status: string;
        input?: Record<string, unknown>;
        output?: Record<string, unknown>;
        error_message?: string;
      }>(`/api/tasks/${taskNo}`);
      const media = extractTaskOutput(task.output || {});
      setMessages([]);
      setConversationId("");
      setPrompt(openedHistoryPrompt());
      setTaskStatus(task.status);
      setTaskError(isFailedStatus(task.status) ? task.error_message?.trim() || "" : "");
      setTaskOutput(media.videoURLs[0]?.url || media.audioURL || media.imageURLs[0] || null);
      setTaskImages(media.imageURLs);
      setTaskVideos(media.videoURLs);
      setTaskProgress(isSucceededStatus(task.status) ? 100 : fallbackProgress(task.status));
      openedTaskNoRef.current = taskNo;
      setHistoryOpen(false);
    } catch {
      /* ignore */
    }
  };

  useEffect(() => {
    api<{ compute_balance: number }>("/api/wallet")
      .then((w) => setMenuWallet(w))
      .catch(() => setMenuWallet(null));
  }, []);

  useEffect(() => {
    bottomRef.current?.scrollIntoView({ behavior: "smooth" });
  }, [messages]);

  useEffect(() => {
    try {
      const sp = new URLSearchParams(window.location.search);
      const p = sp.get("prompt");
      if (p) setPrompt(p);
    } catch {
      /* ignore */
    }
  }, []);

  const handleCopyOutput = async (key: string, text: string) => {
    await copyToClipboard(text);
    setCopiedOutputKey(key);
    window.setTimeout(() => setCopiedOutputKey((current) => (current === key ? null : current)), 1500);
  };

  const handleChat = async () => {
    if (!prompt.trim() || streaming) return;
    const outgoingFiles = isChatSingle && !acceptsImages ? bottom.files.filter((file) => !isImageAttachment(file.name)) : bottom.files;
    const userMsg: Message = {
      role: "user",
      content: prompt,
      attachments: outgoingFiles.map((file) => ({ name: file.name, url: file.url })),
    };
    const previousRound: Message | null = isMultiCollab && (mmSummary || mmResults.some((item) => item.content || item.error))
      ? {
          role: "assistant",
          content: mmSummary || mmResults.map((item) => item.content || item.error?.message || "").filter(Boolean).join("\n"),
          multiRound: { type: "multi_collab", summary: mmSummary, results: mmResults },
        }
      : null;
    const history = previousRound ? [...messages, previousRound, userMsg] : [...messages, userMsg];
    setMessages(history);
    setChatError("");
    setPrompt("");
    setStreaming(true);
    if (isMultiCollab) {
      setMmMode(true);
      setMmActiveTab("answer");
      setMmSummary("");
      setMmResults(activeAnswerCodes.map((code) => ({ model_code: code, display_name: code, content: "" })));
    } else {
      setMmMode(false);
      setMmResults([]);
      setMmSummary("");
    }
    const newMessages = history;
    const controller = new AbortController();
    chatAbortRef.current = controller;
    let assistantContent = "";
    let assistantReasoning = "";
    let receivedReply = false;
    let receivedMultiModelEvent = false;

    try {
      const res = await fetch(`${API_URL}/api/chat/completions`, {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          ...legacyAuthHeaders(),
        },
        credentials: "include",
        signal: controller.signal,
        body: JSON.stringify({
          model_code: model.code,
          conversation_id: conversationId,
            messages: [
              { role: "system", content: OUTPUT_FORMAT_INSTRUCTION },
              ...(bottom.role_prompt ? [{ role: "system", content: bottom.role_prompt }] : []),
              ...(bottom.asset_ids?.length
                ? [
                    {
                      role: "system",
                      content: `Selected asset public_ids: ${bottom.asset_ids.join(", ")}. Use these assets as context when answering.`,
                    },
                  ]
                : []),
              ...(outgoingFiles.length
                ? [
                    {
                      role: "system",
                      content: `Uploaded attachment asset public_ids: ${outgoingFiles
                        .map((f) => f.public_id)
                        .join(", ")}. Use these attachments as context when answering.`,
                    },
                  ]
                : []),
              ...newMessages.filter((m) => m.role !== "assistant" || !m.content.startsWith("[")).map((m) => ({ role: m.role, content: m.content })),
            ],
          params: {
            ...params,
            ...(isMultiCollab
              ? {
                  channel_key: bottom.channel_key,
                  fallback_enabled: bottom.fallback_enabled,
                  web_search: bottom.web_search,
                  timeout_sec: bottom.timeout_sec,
                  ...(customSelectionEnabled && activeAnswerCodes.length >= 2 && activeSummaryCode
                    ? { answer_model_codes: activeAnswerCodes, summary_model_codes: [activeSummaryCode] }
                    : {}),
                }
              : {}),
            ...(isChatSingle && capWebSearch ? { web_search: bottom.web_search } : {}),
            ...(isChatSingle && capDeepThink ? { deep_think: deepThink } : {}),
            ...(isChatSingle && capDeepThink && typeof reasoningConfig.default_budget === "number"
              ? { reasoning_budget: reasoningConfig.default_budget }
              : {}),
            asset_ids: bottom.asset_ids,
            file_asset_ids: outgoingFiles.map((f) => f.public_id),
          },
          stream: true,
        }),
      });

      if (!res.ok) {
        const json = await res
          .json()
          .catch(() => ({} as { message?: string; error?: { message?: string }; data?: { conversation_id?: string } }));
        if (json.data?.conversation_id) {
          setConversationId(json.data.conversation_id);
        }
        throw new Error(json.error?.message || json.message || ts(UI_TEXT.requestFailed));
      }
      setBottom((prev) => ({ ...prev, files: [], asset_ids: [] }));

      const body = res.body;
      setMessages((prev) => [...prev, { role: "assistant", content: "" }]);

      const applyDelta = (content: string, reasoning = "") => {
        receivedReply = true;
        assistantContent += content;
        assistantReasoning += reasoning;
        setMessages((prev) => {
          const updated = [...prev];
          updated[updated.length - 1] = { role: "assistant", content: assistantContent, reasoning_content: assistantReasoning };
          return updated;
        });
      };

      const upsertMmResult = (patch: Partial<MultiModelResult> & { model_code: string }) => {
        setMmResults((prev) => {
          const idx = prev.findIndex((r) => r.model_code === patch.model_code);
          if (idx === -1)
            return [
              ...prev,
              {
                model_code: patch.model_code,
                display_name: patch.display_name || patch.model_code,
                content: patch.content || "",
                icon_url: patch.icon_url,
                error: patch.error,
              },
            ];
          const next = [...prev];
          next[idx] = { ...next[idx], ...patch, content: patch.content ?? next[idx].content };
          return next;
        });
      };

      if (!body) throw new Error(ts("模型服务没有返回可读取的响应流，请稍后重试。"));
      for await (const { event: eventType, data: dataStr } of readEventStream(body)) {
        if (!dataStr) continue;
        if (dataStr === "[DONE]") continue;
        let data: Record<string, unknown> = {};
        try {
          data = JSON.parse(dataStr);
        } catch {
          continue;
        }
        if (typeof data.conversation_id === "string" && data.conversation_id) setConversationId(data.conversation_id);
        const streamError = data.error;
        if (streamError && typeof streamError === "object") {
          const error = streamError as { message?: unknown };
          throw new Error(typeof error.message === "string" ? error.message : ts("模型服务返回了错误。"));
        }
        if (eventType === "mm_start") {
          receivedMultiModelEvent = true;
          setMmMode(true);
          setMmActiveTab("answer");
          setMessages((prev) => {
            const last = prev[prev.length - 1];
            if (last?.role === "assistant" && !last.content.trim()) {
              return prev.slice(0, -1);
            }
            return prev;
          });
        } else if (eventType === "mm_model_start") {
          receivedMultiModelEvent = true;
          setMmMode(true);
          const code = String(data.model_code || "");
          if (code) {
            upsertMmResult({
              model_code: code,
              display_name: typeof data.display_name === "string" ? data.display_name : code,
              icon_url: typeof data.icon_url === "string" ? data.icon_url : undefined,
            });
          }
        } else if (eventType === "mm_model_delta") {
          receivedMultiModelEvent = true;
          setMmMode(true);
          const code = String(data.model_code || "");
          const content = typeof data.content === "string" ? data.content : "";
          if (code && content) {
            setMmResults((prev) => {
              const idx = prev.findIndex((r) => r.model_code === code);
              if (idx === -1) return [...prev, { model_code: code, display_name: code, content, icon_url: undefined }];
              const next = [...prev];
              next[idx] = { ...next[idx], content: (next[idx].content || "") + content };
              return next;
            });
          }
        } else if (eventType === "mm_model_done") {
          receivedMultiModelEvent = true;
          setMmMode(true);
          const code = String(data.model_code || "");
          if (code && typeof data.error === "object" && data.error) {
            const errObj = data.error as { code?: string; message?: string };
            upsertMmResult({
              model_code: code,
              error: { code: errObj.code || "MODEL_PROVIDER_ERROR", message: errObj.message || "Model error" },
            });
          }
        } else if (eventType === "mm_done") {
          receivedMultiModelEvent = true;
          setMmMode(true);
          if (typeof data.conversation_id === "string" && data.conversation_id) {
            setConversationId(data.conversation_id);
          }
          if (typeof data.summary === "string") setMmSummary(data.summary);
          if (Array.isArray(data.results)) {
            const items = data.results as any[];
            setMmResults(
              items
                .filter((x) => x && typeof x.model_code === "string")
                .map((x) => ({
                  model_code: String(x.model_code),
                  display_name: String(x.display_name || x.model_code),
                  icon_url: typeof x.icon_url === "string" ? x.icon_url : undefined,
                  content: typeof x.content === "string" ? x.content : "",
                  error: x.error && typeof x.error === "object" ? { code: String(x.error.code || ""), message: String(x.error.message || "") } : undefined,
                }))
            );
          }
        } else if (eventType === "delta" && typeof data.content === "string") {
          applyDelta(data.content);
        } else if (eventType === "done") {
          if (typeof data.conversation_id === "string" && data.conversation_id) {
            setConversationId(data.conversation_id);
          }
        } else if (eventType === "error" || eventType === "mm_error") {
          throw new Error((data.message as string) || "Model error");
        } else if ((!eventType || eventType === "message") && typeof data.content === "string") {
          applyDelta(data.content);
        } else if ((!eventType || eventType === "message") && Array.isArray(data.choices)) {
          const choice = data.choices[0] as { delta?: { content?: unknown; reasoning_content?: unknown; tool_calls?: unknown[] } } | undefined;
          const content = typeof choice?.delta?.content === "string" ? choice.delta.content : "";
          const reasoning = typeof choice?.delta?.reasoning_content === "string" ? choice.delta.reasoning_content : "";
          if (content || reasoning) {
            applyDelta(content, reasoning);
          }
        }
      }
      if (!receivedReply && !receivedMultiModelEvent && !assistantContent.trim()) {
        throw new Error(ts("模型没有返回内容，请检查模型配置或上游服务。"));
      }
    } catch (err) {
      if (err instanceof Error && err.name === "AbortError") return;
      const msg = err instanceof Error ? err.message : ts("对话失败");
      setChatError(msg);
      setMessages((prev) => {
        const updated = [...prev];
        const last = updated[updated.length - 1];
        if (last?.role === "assistant" && !last.content) {
          updated[updated.length - 1] = { role: "assistant", content: `[${msg}]` };
        } else if (last?.role === "user") {
          updated.push({ role: "assistant", content: `[${msg}]` });
        }
        return updated;
      });
    } finally {
      chatAbortRef.current = null;
      setStreaming(false);
    }
  };

  const handleUpload = async (files: FileList | null) => {
    if (!files || files.length === 0) return;
    if (refImages.length >= maxRefImages) {
      setComposerError(t("workspace.maxReferenceImages", { max: maxRefImages }));
      return;
    }
    setComposerError("");
    setUploading(true);
    try {
      const next: RefImage[] = [];
      let failure = "";
      for (const f of Array.from(files).slice(0, maxRefImages - refImages.length)) {
        try {
          const asset = await uploadAsset(f, { name: f.name, kind: "image", asset_type: "prop" });
          next.push({ url: asset.url, name: asset.name || f.name, public_id: asset.public_id });
        } catch (err) {
          failure = err instanceof Error ? err.message : t("asset.uploadFailed");
        }
      }
      setRefImages((prev) => [...prev, ...next].slice(0, maxRefImages));
      if (failure) setComposerError(failure);
    } catch (err) {
      setComposerError(err instanceof Error ? err.message : t("asset.uploadFailed"));
    } finally {
      setUploading(false);
    }
  };

  const handleMediaTask = async () => {
    const invalidMentions = videoMentionsEnabled ? invalidVideoReferences(prompt, promptReferences) : [];
    const reject = (message: string, upgrade = false) => {
      setTierUpgrade(upgrade);
      setComposerError(message);
    };
    if (invalidMentions.length) {
      reject(t("video.mentionInvalid", { references: invalidMentions.join("、") }));
      return;
    }
    if (isVideo && videoConfig.prompt_required !== false && !prompt.trim()) {
      reject(t("workspace.enterPrompt"));
      return;
    }
    if (isVideo) {
      const lock = resolutionLock("resolution", params.resolution);
      if (lock) {
        reject(td("tier.error.resolution", "当前档位不支持该分辨率，请升级套餐"), true);
        return;
      }
    }
    if ((isVideo || isImage) && tierAtLimit) {
      reject(td("tier.error.concurrency", "当前档位已达同时进行任务数上限，请等待完成或升级"), true);
      return;
    }
    if (isAudio && audioConfig.prompt_required !== false && !prompt.trim()) {
      reject(t("workspace.enterText"));
      return;
    }
    if (isAudio && Array.isArray(workbenchInputSchema.required)) {
      const properties = schemaProperties(workbenchInputSchema);
      const missing = workbenchInputSchema.required.find((key) => typeof key === "string" && properties[key] && (params[key] == null || typeof params[key] === "string" && !params[key].trim()));
      if (typeof missing === "string") {
        reject(`${t("workspace.enterText")} (${ts(properties[missing].title || missing)})`);
        return;
      }
    }
    if (!isVideo && !isAudio && !prompt.trim()) return;
    if (isImage && refImages.length < Number(imageRuntime.min_reference_images || 0)) {
      reject(t("canvas.node.referenceVisualRequired"));
      return;
    }
    if (isVideo && videoConfig.upload_profile === "first_frame" && Array.isArray(workbenchInputSchema.required) && workbenchInputSchema.required.includes("first_frame") && !videoMedia.first_frame?.url) {
      reject(t("canvas.node.firstFrameRequired"));
      return;
    }
    if (isVideo && videoConfig.upload_profile !== "first_frame" && videoMedia.reference_images.length < (videoConfig.min_reference_images || 0)) {
      reject(t("canvas.node.referenceVisualRequired"));
      return;
    }
    if (isMiniMaxH3 || isGatewayVideo || isAliyunMultimodal || isAliyunHappyHorse) {
      if (videoMaterialMode === "first_frame" && !videoMedia.first_frame?.url) {
        reject(t("canvas.node.firstFrameRequired"));
        return;
      }
      if (videoMaterialMode === "last_frame" && !videoMedia.last_frame?.url) {
        reject(t("canvas.node.lastFrameRequired"));
        return;
      }
      if (videoMaterialMode === "first_last" && (!videoMedia.first_frame?.url || !videoMedia.last_frame?.url)) {
        reject(t("canvas.node.firstLastFramesRequired"));
        return;
      }
      if (
        videoMaterialMode === "reference" &&
        videoMedia.reference_images.length === 0 &&
        videoMedia.reference_videos.length === 0 &&
        videoMedia.reference_audios.length === 0
      ) {
        reject(t("canvas.node.referenceVisualRequired"));
        return;
      }
    }
    if (isVideo && videoReferenceBudget.limit !== undefined && videoReferenceBudget.total > videoReferenceBudget.limit) {
      reject(t("video.materialLimit", { limit: videoReferenceBudget.limit }));
      return;
    }
    if (videoConfig.upload_profile === "aliyun_happyhorse_edit" && videoMedia.reference_videos.length !== 1) {
      reject(ts("视频编辑需要上传一个待编辑视频"));
      return;
    }
    if (isVeoFramePair && !videoMedia.first_frame?.url) {
      reject(t("canvas.node.firstFrameRequired"));
      return;
    }
    if (
      (isVeoReference || isOmniReference) &&
      videoMaterialMode === "reference" &&
      videoMedia.reference_images.length === 0
    ) {
      reject(t("canvas.node.referenceVisualRequired"));
      return;
    }
    if (isVideo) {
      const selectionError = videoSelectionError(workbenchInputSchema, params);
      if (selectionError) {
        const label = selectionError === "duration" ? t("video.duration") : selectionError === "resolution" ? t("video.resolution") : selectionError === "orientation" ? t("video.orientation") : t("video.ratio");
        reject(`${label}不可用`);
        return;
      }
    }
    setTierUpgrade(false);
    setComposerError("");
    const requestVersion = ++mediaRequestRef.current;
    mediaPollRef.current?.();
    setTaskStatus("pending");
    setTaskError("");
    setTaskOutput(null);
    setTaskImages([]);
    setTaskVideos([]);
    setTaskProgress(8);
    try {
      const imageParams = isImage
        ? {
            ...buildImageGenerationParams({ count: imageCount, ratio: imageRatio, imageSize }),
            ...(imageProperties.size ? { size: params.size } : {}),
            ...(isAliyunQwenImage ? { aspect_ratio: undefined, image_size: undefined, size: params.size === "auto" ? undefined : params.size } : {}),
            ...buildLanguageParams(selectedLanguage),
            user_prompt: prompt,
            ...(bottom.role_prompt ? { role_prompt: bottom.role_prompt } : {}),
            ...(bottom.asset_ids?.length ? { asset_ids: bottom.asset_ids } : {}),
          }
        : {};
      const selectedAssets = bottom.asset_ids?.length ? { asset_ids: bottom.asset_ids } : {};
      const selectedReferenceAssets = referenceAssetIds.length ? { reference_asset_ids: referenceAssetIds } : {};
      const taskParams = isVideo
        ? { ...buildVideoTaskParams(videoRequestParams, videoTaskMedia, model.runtime_rule), ...buildLanguageParams(selectedLanguage), user_prompt: prompt, ...selectedAssets, ...selectedReferenceAssets }
        : isAudio
          ? {
              ...buildAudioTaskParams(singleResultAudioParams(params), prompt, audioSecondaryPrompt, model.runtime_rule),
              ...(audioRef?.url ? { reference_audio: audioRef.url } : {}),
              ...selectedAssets,
            }
          : {
            ...params,
            ...imageParams,
            user_prompt: prompt,
            ...(refImages.length ? { reference_images: refImages.map((x) => x.url) } : {}),
            ...selectedReferenceAssets,
          };
      const task = await api<{
        task_no: string;
        status: string;
        error_message?: string;
      }>("/api/tasks", {
        method: "POST",
        body: JSON.stringify({ model_code: model.code, prompt, params: taskParams }),
      });
      if (requestVersion !== mediaRequestRef.current) return;
      setTaskStatus(task.status);
      setTaskError(isFailedStatus(task.status) ? task.error_message?.trim() || t("workspace.insufficientBalance") : "");
      setTaskProgress(fallbackProgress(task.status, 8));
      if (isFailedStatus(task.status)) return;
      if (mediaSubmitClearsInput(task.status)) {
        setPrompt("");
        setRefImages([]);
        setVideoMedia(EMPTY_VIDEO_MEDIA);
        setAudioRef(null);
        setBottom((prev) => ({ ...prev, files: [], asset_ids: [] }));
        setMediaNotice(t("workspace.submitted"));
      }
      window.sessionStorage.setItem(activeTaskStorageKey(model.code), JSON.stringify({ task_no: task.task_no }));
      openedTaskNoRef.current = task.task_no;
      mediaPollRef.current = pollAsync(async (signal) => {
        const nextTask = await api<{
          status: string;
          output: Record<string, unknown>;
          error_message?: string;
        }>(`/api/tasks/${task.task_no}`, { signal });
        if (signal.aborted) return;
        setTaskStatus(nextTask.status);
        setTaskError(isFailedStatus(nextTask.status) ? nextTask.error_message?.trim() || t("workspace.generationFailed") : "");
        if (nextTask.status === "succeeded") {
          const media = extractTaskOutput(nextTask.output);
          setTaskOutput(media.videoURLs[0]?.url || media.audioURL || media.imageURLs[0] || null);
          setTaskImages(media.imageURLs);
          setTaskVideos(media.videoURLs);
          setTaskProgress(100);
          mediaPollRef.current?.();
          return;
        }
        if (isFailedStatus(nextTask.status)) {
          mediaPollRef.current?.();
          return;
        }
        try {
          const events = await api<unknown[]>(`/api/tasks/${task.task_no}/events`, { signal });
          if (signal.aborted) return;
          const progress = latestProgressFromEvents(events);
          if (progress >= 0) setTaskProgress((current) => Math.max(current, progress));
          else setTaskProgress((current) => fallbackProgress(nextTask.status, current));
        } catch {
          if (signal.aborted) return;
          setTaskProgress((current) => fallbackProgress(nextTask.status, current));
        }
      }, 2000);
    } catch (err) {
      if (requestVersion !== mediaRequestRef.current) return;
      const message = err instanceof Error ? err.message : t("workspace.submitFailed");
      if (/分辨率|同时进行|型号|升级/.test(message)) setTierUpgrade(true);
      setTaskStatus("failed");
      setTaskError(message);
    }
  };

  const submit = () => (isChat ? handleChat() : handleMediaTask());

  const hasConversation = messages.length > 0 || !!taskOutput || taskImages.length > 0 || taskVideos.length > 0 || !!taskStatus;
  const badgeFromCode = (code: string): ModelBadge => ({
    code,
    icon: modelMap[code]?.icon_url,
    label: modelMap[code]?.display_name || code,
  });
  const answerBadges: ModelBadge[] = activeAnswerCodes.map(badgeFromCode).slice(0, 8);
  const summaryBadge: ModelBadge | undefined =
    activeSummaryCode ? badgeFromCode(activeSummaryCode) : undefined;
  const badgeBottom = "bottom-28 lg:bottom-20";
  const visibleAnswerBadges = answerBadges.slice(0, 4);
  const filteredChatModels = chatModels.filter((item) => {
    const keyword = modelSearch.trim().toLowerCase();
    return !keyword || item.display_name.toLowerCase().includes(keyword) || item.code.toLowerCase().includes(keyword);
  });
  const openModelSelector = () => {
    setDraftAnswerCodes(activeAnswerCodes);
    setDraftSummaryCode(activeSummaryCode);
    setModelSearch("");
    setModelSelectionError("");
    setBadgeOpen(true);
  };
  const toggleDraftAnswer = (code: string) => {
    setModelSelectionError("");
    setDraftAnswerCodes((current) => {
      if (current.includes(code)) return current.filter((item) => item !== code);
      if (current.length >= 8) {
        setModelSelectionError(t("channel.answerSelectionHint"));
        return current;
      }
      return [...current, code];
    });
  };
  const applyModelSelection = () => {
    if (draftAnswerCodes.length < 2 || !draftSummaryCode) {
      setModelSelectionError(t("channel.selectionRequired"));
      return;
    }
    setSelectedAnswerCodes(normalizeModelCodes(draftAnswerCodes));
    setSelectedSummaryCode(draftSummaryCode);
    setSelectionChannelKey(bottom.channel_key);
    setCustomSelectionEnabled(true);
    setBadgeOpen(false);
  };

  return (
    <div className="model-workspace workspace-surface flex flex-col h-full min-h-0">
      {mediaNotice ? (
        <div role="status" className="fixed left-1/2 top-4 z-[80] -translate-x-1/2 rounded-2xl border border-emerald-200 bg-white px-4 py-2.5 text-sm text-emerald-700 shadow-lg">
          {mediaNotice}
        </div>
      ) : null}
      {onOpenModelPicker && (
        <div className="lg:hidden flex items-center gap-2 px-3 py-2 bg-white/70 border-b border-white/60 shrink-0 backdrop-blur-xl dark:bg-white/[0.04] dark:border-white/10">
          <button
            type="button"
            onClick={onOpenModelPicker}
            className="w-9 h-9 rounded-xl bg-gray-50 flex items-center justify-center text-gray-600 shrink-0 dark:bg-white/10 dark:text-gray-200"
            aria-label="Open model picker"
          >
            <ChevronDown size={16} className="rotate-90" />
          </button>
          {onOpenNav && (
            <button
              type="button"
              onClick={onOpenNav}
              className="w-9 h-9 rounded-xl bg-gray-50 flex items-center justify-center text-gray-600 shrink-0 dark:bg-white/10 dark:text-gray-200"
              aria-label="Open menu"
            >
              <Menu size={18} />
            </button>
          )}
          <div className="flex-1 min-w-0 font-semibold text-sm text-gray-900 truncate dark:text-gray-100">{modelName}</div>
          <Link href="/app/wallet" className="text-xs text-primary font-medium shrink-0 tabular-nums">
            {menuWallet?.compute_balance?.toFixed(0) ?? "0"}
          </Link>
        </div>
      )}
      {/* Top action bar */}
      <div className="relative z-40 flex items-center justify-between gap-2 px-3 sm:px-5 py-1.5 sm:py-3 max-lg:border-b max-lg:border-white/60 shrink-0 flex-wrap bg-white/35 backdrop-blur-xl dark:bg-white/[0.02] dark:border-white/10">
        <div className="flex items-center gap-2 sm:gap-3 min-w-0">
          {seedanceFamily.length > 1 && (
            <div data-seedance-switcher className="relative min-w-0">
              <button
                type="button"
                aria-haspopup="menu"
                aria-expanded={seedanceMenuOpen}
                onClick={() => setSeedanceMenuOpen((open) => !open)}
                className="flex h-9 max-w-[240px] items-center gap-1.5 rounded-xl border border-gray-100 bg-white px-2.5 text-[13px] font-semibold text-gray-800 shadow-sm transition hover:border-gray-200 dark:border-white/10 dark:bg-white/5 dark:text-gray-100 dark:hover:border-white/20"
              >
                <span className="truncate">{modelName}</span>
                <ChevronDown size={14} className={clsx("shrink-0 text-gray-400 transition", seedanceMenuOpen && "rotate-180")} />
              </button>
              {seedanceMenuOpen && (
                <div className="absolute left-0 top-full z-[70] mt-2 w-[280px] max-w-[calc(100vw-2rem)]">
                  <SeedanceVariantMenu models={seedanceFamily} activeCode={model.code} onSelect={openSeedanceModel} label={videoFamilyId(model) === "s2" ? "S2" : "Seedance"} />
                </div>
              )}
            </div>
          )}
          <button
            onClick={() => {
              if (shouldConfirmNewTask({ prompt, messages, taskOutput, taskImages, taskVideos }) && !window.confirm(t("workspace.confirmNewTask"))) return;
              window.sessionStorage.removeItem(activeTaskStorageKey(model.code));
              setMessages([]);
              setPrompt("");
              setTaskOutput(null);
              setTaskImages([]);
              setTaskVideos([]);
              setTaskStatus("");
              setTaskError("");
              setConversationId("");
            }}
            className="flex items-center gap-1.5 px-2.5 sm:px-3 py-1.5 rounded-xl bg-primary text-dark text-[13px] font-semibold shadow-sm hover:bg-primary/90 transition"
          >
            <Plus size={15} />
              <span>{t("common.newTask")}</span>
          </button>
          <div data-starai-history className="relative">
            <button
              onClick={openHistory}
              className="flex items-center gap-1.5 px-2.5 sm:px-3 py-1.5 rounded-xl bg-white text-gray-600 text-[13px] shadow-sm border border-gray-100 hover:border-gray-200 transition dark:bg-white/5 dark:text-gray-300 dark:border-white/10 dark:hover:border-white/20"
            >
              <History size={15} />
              <span>{t("common.history")}</span>
              <ChevronDown size={14} />
            </button>
            {historyOpen && (
              <div className="fixed left-4 right-4 top-[108px] z-[60] max-h-[60vh] overflow-y-auto rounded-2xl border border-gray-100 bg-white p-2 shadow-xl sm:absolute sm:left-0 sm:right-auto sm:top-auto sm:mt-2 sm:w-[320px] dark:border-white/10 dark:bg-gray-900">
                {historyError && <div className="px-3 py-2 text-xs text-red-500">{historyError}</div>}
                {historyItems.length === 0 ? (
                  <div className="p-5 text-center text-xs text-gray-400">{ts(UI_TEXT.historyEmpty)}</div>
                ) : (
                  <div className="flex flex-col gap-1">
                    {historyItems.map((item) => (
                      <div key={`${item.kind}-${item.id}`} className="flex items-start rounded-xl transition hover:bg-gray-50 dark:hover:bg-white/5">
                        <button
                          type="button"
                          onClick={() => (item.kind === "chat" ? loadConversation(item.id) : loadTaskHistory(item.id))}
                          className="min-w-0 flex-1 rounded-xl px-3 py-2 text-left"
                        >
                          <div className="truncate text-sm text-gray-800 dark:text-gray-100">{item.title || item.id}</div>
                          <div className="mt-0.5 flex items-center justify-between gap-2 text-[11px] text-gray-400">
                            <span className="min-w-0 truncate">{new Date(item.updated_at).toLocaleString()}</span>
                            {item.status && <span className="shrink-0 whitespace-nowrap">{ts(statusLabel(item.status))}</span>}
                          </div>
                        </button>
                        <button
                          type="button"
                          aria-label={t("common.delete")}
                          title={t("common.delete")}
                          disabled={deletingHistoryId === item.id}
                          onClick={() => void deleteHistoryItem(item)}
                          className="m-1 rounded-lg p-2 text-gray-400 transition hover:bg-red-50 hover:text-red-600 disabled:opacity-50 dark:hover:bg-red-500/10"
                        >
                          <Trash2 size={14} />
                        </button>
                      </div>
                    ))}
                  </div>
                )}
              </div>
            )}
          </div>
        </div>
        <div className="flex items-center gap-2">
        <div className="relative" data-starai-notif>
          <button
            onClick={openNotif}
            className="relative w-9 h-9 rounded-xl bg-white border border-gray-100 flex items-center justify-center text-gray-500 shadow-sm hover:border-gray-200 dark:bg-white/5 dark:border-white/10 dark:text-gray-300 dark:hover:border-white/20"
            aria-label={unread > 0 ? `${unread} ${t("notifications.title")}` : t("notifications.title")}
          >
            <Bell size={18} />
            {unread > 0 && (
              <span className="absolute top-1.5 right-1.5 w-2.5 h-2.5 rounded-full bg-red-500 ring-2 ring-white" />
            )}
          </button>
          {notifOpen && (
            <div className="fixed sm:absolute left-4 right-4 sm:left-auto sm:right-0 sm:mt-2 sm:w-[320px] top-16 sm:top-auto soft-card z-40 max-h-[60vh] overflow-hidden flex flex-col min-w-0">
              <div className="flex items-center justify-between px-3 py-2 shrink-0 border-b border-gray-50 dark:border-white/10">
                <span className="text-sm font-semibold text-gray-900 dark:text-gray-100 truncate">
                  {t("notifications.title")}{unread > 0 ? ` (${unread})` : ""}
                </span>
                {notifItems.some((n) => !n.is_read) && (
                  <button onClick={markAllRead} className="text-[11px] text-primary hover:underline shrink-0 ml-2">
                    {t("notifications.markAll")}
                  </button>
                )}
              </div>
              <div className="overflow-y-auto overflow-x-hidden p-2 min-h-0 flex-1">
                {notifNeedLogin ? (
                  <div className="text-center text-xs text-gray-500 py-6 px-3 break-words">
                    {t("notifications.loginHint")}
                  </div>
                ) : notifLoading ? (
                  <div className="text-center text-xs text-gray-400 py-6">{t("common.loading")}</div>
                ) : notifItems.length === 0 ? (
                  <div className="text-center text-xs text-gray-400 py-6 px-3 break-words">
                    {t("notifications.empty")}
                    <div className="mt-1 text-[11px] text-gray-300">
                      {t("notifications.emptyDesc")}
                    </div>
                  </div>
                ) : (
                  notifItems.map((n) => (
                    <button
                      key={n.id}
                      type="button"
                      onClick={() => openNotification(n.id)}
                      className={`w-full max-w-full text-left px-3 py-2 rounded-xl transition-colors hover:bg-gray-50 overflow-hidden dark:hover:bg-white/5 ${n.is_read ? "" : "bg-primary/5"}`}
                    >
                      <div className="flex items-start gap-2 min-w-0">
                        {!n.is_read && (
                          <span className="mt-1.5 w-1.5 h-1.5 shrink-0 rounded-full bg-red-500" />
                        )}
                        <div className="min-w-0 flex-1 overflow-hidden">
                          <div className="text-sm text-gray-800 dark:text-gray-100 break-words [overflow-wrap:anywhere]">{notificationTitle(t, n.title, n.type)}</div>
                          <div className="text-[12px] text-gray-500 dark:text-gray-400 mt-0.5 leading-relaxed break-words whitespace-pre-wrap [overflow-wrap:anywhere]">
                            {notificationContent(t, n.content, n.type)}
                          </div>
                          <div className="text-[10px] text-gray-400 mt-1">
                            {new Date(n.created_at).toLocaleString()}
                          </div>
                        </div>
                      </div>
                    </button>
                  ))
                )}
              </div>
            </div>
          )}
        </div>
        <UILanguageSelector compact />
        <WorkbenchUserMenu onRecharge={onRecharge} />
        </div>
      </div>

      <div className="relative flex min-h-0 flex-1">
        <div className="flex min-h-0 min-w-0 flex-1 flex-col">
      {/* Scrollable main */}
      <div className={`flex-1 px-3 sm:px-5 w-full ${hasConversation ? "overflow-y-auto pb-5 sm:pb-6" : "overflow-y-auto max-lg:overflow-y-auto pb-2 sm:pb-3"} min-h-0`}>
        {messages.length === 0 && !taskOutput && !taskStatus ? (
          <div className="flex min-h-full flex-col">
            <div className="my-auto w-full py-3 max-lg:py-0">
              {/* Hero banner */}
              <div className={clsx("soft-card w-full max-w-[980px] mx-auto p-4 sm:p-10 text-center mb-3 max-lg:mb-3", (isImage || isVideo) && "tech-card")}>
                <div className="tech-icon w-10 h-10 sm:w-14 sm:h-14 rounded-xl sm:rounded-2xl bg-white border border-gray-100 flex items-center justify-center text-xl sm:text-2xl mx-auto mb-3 sm:mb-4 overflow-hidden shadow-sm dark:bg-white/10 dark:border-white/10">
                  {model.icon_url ? (
                    // eslint-disable-next-line @next/next/no-img-element
                    <img loading="lazy" decoding="async" src={model.icon_url} alt="" className="w-full h-full object-cover" />
                  ) : (
                    MODEL_ICONS[model.category] || "AI"
                  )}
                </div>
                <h1 className={clsx("text-base sm:text-xl font-bold text-gray-900 mb-1 sm:mb-1.5 dark:text-gray-100", (isImage || isVideo) && "tech-title")}>{modelName}</h1>
                <p className="text-gray-500 text-[12px] sm:text-[13px] max-w-md mx-auto leading-relaxed line-clamp-3 sm:line-clamp-none">
                  {modelDescription}
                </p>
                {model.tags?.length > 0 && (
                  <div className="flex flex-wrap justify-center gap-1 sm:gap-1.5 mt-2 sm:mt-3">
                    {model.tags.slice(0, 6).map((tagText) => (
                      <span key={tagText} className="px-1.5 sm:px-2 py-0.5 rounded-full bg-gray-100 text-gray-500 text-[10px] sm:text-xs dark:bg-white/10 dark:text-gray-300">
                        {td(`model.${model.code}.tag.${tagText}`, tagText)}
                      </span>
                    ))}
                  </div>
                )}
                <span className={`inline-block mt-2 sm:mt-3 px-2.5 sm:px-3 py-0.5 sm:py-1 rounded-full text-[10px] sm:text-xs font-medium ${tag.className}`}>
                  {modelCategoryLabel}
                </span>
              </div>

              {(isImage || isVideo) && (
                <div className="mx-auto mb-3 flex w-full max-w-[980px] justify-center max-lg:mb-3">
                  <div className="input-status-line">
                    <span className="typing-status-text">
                      {isVideo ? t("workspace.waitVideoInput") : t("workspace.waitImageInput")}
                    </span>
                    <span className="input-status-hint">
                      {t("workspace.submitHint")}
                    </span>
                  </div>
                </div>
              )}

              {/* Feature grid (multi-collab only) */}
              {isMultiCollab && (
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-2 sm:gap-3 w-full max-w-[980px] mx-auto max-lg:mb-1">
                  {(homeCards.length ? homeCards : []).map((f) => {
                    const title = td(`homeCard.${f.key}.title`, f.title);
                    const description = td(`homeCard.${f.key}.description`, f.description || "");
                    const bg =
                      f.theme === "amber"
                        ? "bg-amber-50 text-amber-600"
                        : f.theme === "purple"
                        ? "bg-purple-50 text-purple-600"
                        : f.theme === "blue"
                        ? "bg-blue-50 text-blue-600"
                        : f.theme === "pink"
                        ? "bg-pink-50 text-pink-600"
                        : f.theme === "green"
                        ? "bg-emerald-50 text-emerald-600"
                        : "bg-gray-50 text-gray-600";
                    return (
                      <div key={f.key} className="soft-card p-3 sm:p-4 flex gap-2.5 sm:gap-3 items-start">
                        <div className={`w-8 h-8 sm:w-10 sm:h-10 rounded-lg sm:rounded-xl flex items-center justify-center text-base sm:text-lg shrink-0 ${bg} overflow-hidden`}>
                          {f.icon_url ? (
                            // eslint-disable-next-line @next/next/no-img-element
                            <img loading="lazy" decoding="async" src={f.icon_url} alt="" className="w-full h-full object-cover" />
                          ) : (
                            f.icon_emoji || "AI"
                          )}
                        </div>
                        <div>
                          <h3 className="font-semibold text-sm text-gray-900 dark:text-gray-100">{title}</h3>
                          {description && <p className="text-xs text-gray-500 mt-1 leading-relaxed dark:text-gray-400">{description}</p>}
                        </div>
                      </div>
                    );
                  })}
                </div>
              )}
            </div>
          </div>
        ) : isChat ? (
          <div className="max-w-[980px] mx-auto space-y-4 py-4">
            {mmMode ? (
              <div className="soft-card p-4">
                {messages.map((msg, i) => (
                  msg.role === "user" ? (
                    <div key={`mm-user-${i}`} className="mb-4 flex justify-end">
                      <div className="max-w-[85%] rounded-2xl px-4 py-3 text-sm leading-relaxed bg-primary text-dark whitespace-pre-wrap">
                        <MessageAttachments files={msg.attachments} />
                        {msg.content}
                        <div className="mt-2 flex justify-end">
                          <CopyOutputButton
                            text={msg.content}
                            copied={copiedOutputKey === `mm-user-${i}`}
                            onCopy={() => handleCopyOutput(`mm-user-${i}`, msg.content)}
                          />
                        </div>
                      </div>
                    </div>
                  ) : msg.multiRound ? (
                    <PastMultiRound key={`mm-round-${i}`} snapshot={msg.multiRound} />
                  ) : null
                ))}
                <div className="flex items-center justify-between gap-3">
                  <div className="flex items-center gap-2">
                    <button
                      onClick={() => setMmActiveTab("answer")}
                      className={`h-8 px-3 rounded-xl text-sm border ${
                        mmActiveTab === "answer" ? "bg-primary/15 border-primary/30 text-gray-900 dark:text-gray-100" : "bg-white border-gray-200 text-gray-600 dark:bg-white/5 dark:border-white/10 dark:text-gray-300"
                      }`}
                    >
                      {t("channel.answer")}
                    </button>
                    <button
                      onClick={() => setMmActiveTab("summary")}
                      className={`h-8 px-3 rounded-xl text-sm border ${
                        mmActiveTab === "summary" ? "bg-primary/15 border-primary/30 text-gray-900 dark:text-gray-100" : "bg-white border-gray-200 text-gray-600 dark:bg-white/5 dark:border-white/10 dark:text-gray-300"
                      }`}
                    >
                      {t("channel.summary")}
                    </button>
                  </div>
                  <div className="flex items-center -space-x-2">
                    {mmResults.slice(0, 8).map((r) => (
                      <div key={r.model_code} className="w-8 h-8 rounded-xl bg-white border border-gray-100 overflow-hidden flex items-center justify-center shadow-sm">
                        {r.icon_url ? (
                          // eslint-disable-next-line @next/next/no-img-element
                          <img loading="lazy" decoding="async" src={r.icon_url} alt="" className="w-full h-full object-cover" />
                        ) : (
                          <span className="text-xs text-gray-400">AI</span>
                        )}
                      </div>
                    ))}
                  </div>
                </div>

                {mmActiveTab === "summary" ? (
                  <div className="mt-3 rounded-2xl bg-white border border-gray-100 px-4 py-4">
                    <RichMarkdown content={mmSummary} emptyText={ts(streaming ? UI_TEXT.summaryGenerating : UI_TEXT.noSummary)} />
                    <div className="mt-2 flex items-center justify-end">
                      <CopyOutputButton
                        text={mmSummary}
                        copied={copiedOutputKey === "mm-summary"}
                        onCopy={() => handleCopyOutput("mm-summary", mmSummary)}
                      />
                    </div>
                  </div>
                ) : (
                  <div className="mt-3 space-y-3">
                    {mmResults.length === 0 ? (
                      <div className="text-sm text-gray-500 px-2 py-6 text-center">{ts(UI_TEXT.waitingModel)}</div>
                    ) : (
                      mmResults.map((r) => (
                        <div key={r.model_code} className="bg-white border border-gray-100 rounded-2xl p-4">
                          <div className="flex items-center gap-3 mb-2">
                            <div className="w-9 h-9 rounded-xl bg-gray-50 border border-gray-200 overflow-hidden flex items-center justify-center">
                              {r.icon_url ? (
                                // eslint-disable-next-line @next/next/no-img-element
                                <img loading="lazy" decoding="async" src={r.icon_url} alt="" className="w-full h-full object-cover" />
                              ) : (
                                <span className="text-xs text-gray-400">AI</span>
                              )}
                            </div>
                            <div className="min-w-0">
                              <div className="text-sm font-semibold text-gray-900 truncate">{r.display_name}</div>
                              <div className="text-[11px] text-gray-400 truncate">{r.model_code}</div>
                            </div>
                          </div>
                          {r.error ? (
                            <div className="text-sm text-red-600">[{r.error.message}]</div>
                          ) : (
                            <>
                              <RichMarkdown content={r.content} emptyText={streaming ? ts(UI_TEXT.generating) : ""} />
                              <div className="mt-2 flex items-center justify-end">
                                <CopyOutputButton
                                  text={r.content}
                                  copied={copiedOutputKey === `mm-${r.model_code}`}
                                  onCopy={() => handleCopyOutput(`mm-${r.model_code}`, r.content)}
                                />
                              </div>
                            </>
                          )}
                        </div>
                      ))
                    )}
                  </div>
                )}
              </div>
            ) : (
              <>
                {messages.map((msg, i) => (
                  <div key={i} className={`flex ${msg.role === "user" ? "justify-end" : "justify-start"}`}>
                    <div
                      className={`max-w-[80%] rounded-2xl px-4 py-3 text-sm leading-relaxed ${
                        msg.role === "user" ? "bg-primary text-dark whitespace-pre-wrap" : "soft-card text-gray-800"
                      }`}
                    >
                      {msg.role === "user" ? (
                        <>
                          <MessageAttachments files={msg.attachments} />
                          {msg.content}
                          <div className="mt-2 flex items-center justify-end">
                            <CopyOutputButton
                              text={msg.content}
                              copied={copiedOutputKey === `msg-${i}`}
                              onCopy={() => handleCopyOutput(`msg-${i}`, msg.content)}
                            />
                          </div>
                        </>
                      ) : (
                        <>
                          {msg.reasoning_content && (
                            <details open={streaming && i === messages.length - 1} className="mb-3 rounded-xl border border-amber-200 bg-amber-50/70 px-3 py-2 text-xs text-amber-900">
                              <summary className="cursor-pointer font-semibold">{streaming && i === messages.length - 1 ? t("workspace.reasoningThinking") : t("workspace.reasoningComplete")}</summary>
                              <div className="mt-2 whitespace-pre-wrap leading-relaxed">{msg.reasoning_content}</div>
                            </details>
                          )}
                          <RichMarkdown content={msg.content} emptyText={streaming && i === messages.length - 1 ? ts(UI_TEXT.thinking) : ""} />
                          <div className="mt-2 flex items-center justify-end">
                            <CopyOutputButton
                              text={msg.content}
                              copied={copiedOutputKey === `msg-${i}`}
                              onCopy={() => handleCopyOutput(`msg-${i}`, msg.content)}
                            />
                          </div>
                        </>
                      )}
                    </div>
                  </div>
                ))}
                {chatError && (
                  <div role="alert" className="rounded-xl border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-700">
                    {chatError}
                  </div>
                )}
              </>
            )}
            <div ref={bottomRef} />
          </div>
        ) : (
          <div className="max-w-[980px] mx-auto py-4">
            {taskStatus && (
              <div id="task-status-card" className="soft-card scroll-mb-6 p-5 mb-4 text-sm">
                <div className="flex items-center justify-between gap-3">
                  <div className="min-w-0 flex-1">
                    <span className="text-gray-500">{ts(UI_TEXT.taskStatus)}:</span>
                    <span className={`ml-1 font-medium ${isFailedStatus(taskStatus) ? "text-red-500 dark:text-red-300" : ""}`}>{ts(statusLabel(taskStatus))}</span>
                  </div>
                  <div className="flex items-center gap-2 text-xs text-gray-400">
                    {isSucceededStatus(taskStatus) && isImage && taskImages.length > 0 && (
                      <span>{taskImages.length} {ts(UI_TEXT.imageUnit)}</span>
                    )}
                    {isSucceededStatus(taskStatus) && isVideo && taskVideos.length > 0 && (
                      <span>{taskVideos.length} {ts("个视频")}</span>
                    )}
                    {!isSucceededStatus(taskStatus) && !isFailedStatus(taskStatus) && (
                      <span>{Math.round(taskProgress)}%</span>
                    )}
                  </div>
                </div>
                {isFailedStatus(taskStatus) && taskError ? (
                  <p className="mt-3 break-words text-sm leading-6 text-red-500 dark:text-red-300">
                    {taskError}
                    {tierUpgrade ? (
                      <Link href="/app/plans" className="ml-2 font-medium underline underline-offset-2">{td("tier.upgrade", "去升级")}</Link>
                    ) : null}
                  </p>
                ) : null}
                {!isSucceededStatus(taskStatus) && !isFailedStatus(taskStatus) && (
                  <div className="mt-4 h-2 overflow-hidden rounded-full bg-gray-100">
                    <div
                      className="h-full rounded-full bg-secondary transition-all duration-500"
                      style={{ width: `${Math.min(100, Math.max(4, taskProgress))}%` }}
                    />
                  </div>
                )}
              </div>
            )}
            {isVideo && (taskVideos.length > 0 || taskOutput) && (
              <ModelMediaResultGrid type="video" videos={taskVideos.length > 0 ? taskVideos : [{ url: taskOutput || "" }]} />
            )}
            {taskOutput && isAudio && (
              <audio src={taskOutput} controls className="w-full max-w-lg" />
            )}
            {isImage && taskImages.length > 0 && (
              <ModelMediaResultGrid type="image" images={taskImages} />
            )}
            {isImage && taskImages.length === 0 && taskStatus && !isSucceededStatus(taskStatus) && !isFailedStatus(taskStatus) && (
              <ModelMediaPendingGrid type="image" count={imageCount} />
            )}
            {isImage && isSucceededStatus(taskStatus) && taskImages.length === 0 && (
              <div className="soft-card p-5 text-sm text-amber-700 bg-amber-50 border border-amber-100">
                {ts(UI_TEXT.noImageResult)}
              </div>
            )}
          </div>
        )}
      </div>

      {/* Input section */}
      <div className="max-h-[46vh] shrink-0 overflow-y-auto px-3 sm:px-5 pt-2 max-lg:pt-2 pb-4 sm:pb-6 max-lg:pb-4">
        <div className="w-full max-w-[980px] mx-auto">
          {composerError ? (
            <p role="alert" className="mb-2 px-1 text-sm leading-6 text-red-500 dark:text-red-300">
              {composerError}
              {tierUpgrade ? (
                <Link href="/app/plans" className="ml-2 font-medium underline underline-offset-2">{td("tier.upgrade", "去升级")}</Link>
              ) : null}
            </p>
          ) : null}
          <div className="flex items-center justify-between text-xs text-gray-400 mb-2 px-1">
            <div className="flex items-center gap-1.5">
            <Plus size={12} />
            {t("workspace.quickStart")}
            </div>
            <span className="text-[11px] text-gray-400">
              {bottom.role_name ? `Role: ${bottom.role_name}` : ""}
            </span>
          </div>
          <div className="soft-input overflow-hidden">
            {isChat ? (
              <div className="px-3 sm:px-4 py-2 border-b border-gray-50">
                <div className="flex items-center gap-2 sm:gap-3">
                  <div className="flex-1 min-w-0 flex flex-wrap items-center gap-1.5 sm:gap-2">
                    <ChatTopTools value={bottom} onChange={setBottom} showUpload={false} />
                    <SchemaForm schema={workbenchInputSchema} values={params} onChange={setParams} placement="top" />
                    {isMultiCollab && (
                      <div className="flex lg:hidden items-center gap-1 h-9 shrink-0">
                        {/* compact collaborator logos */}
                        <div className="scroll-x-only flex flex-nowrap items-center -space-x-1 max-w-[120px] sm:max-w-[160px]">
                          {answerBadges.map((b, i) => (
                            <BadgeCircle key={b.code + i} badge={b} size={22} />
                          ))}
                          {summaryBadge && (
                            <div className="ml-0.5">
                              <BadgeCircle badge={summaryBadge} size={22} />
                            </div>
                          )}
                        </div>
                      </div>
                    )}
                  </div>
                  <InputToolbarMeta onPricing={() => setPricingOpen(true)} />
                </div>
              </div>
            ) : (
              <div className="px-3 sm:px-4 py-2.5 border-b border-gray-50 space-y-3">
                {isImage ? (
                  <div className="flex flex-col gap-2.5">
                    <div className="flex items-center gap-2 sm:gap-3">
                      <div className="flex flex-1 min-w-0 flex-wrap items-center gap-1.5 sm:gap-2">
                        <ChatTopTools
                          value={bottom}
                          onChange={setBottom}
                          showUpload={false}
                          referencePickMode
                          referenceImages={refImages}
                          onReferenceImagesChange={setRefImages}
                          maxReferenceImages={maxRefImages}
                        />
                        <SchemaForm schema={workbenchInputSchema} values={params} onChange={setParams} placement="top" />
                      </div>
                      <InputToolbarMeta
                        onPricing={() => setPricingOpen(true)}
                        pricingLabel={mediaPricingLabel}
                        costHint={estimatedCost != null ? t("workspace.estimatePerRun", { value: estimatedCost.toFixed(2) }) : null}
                      />
                    </div>
                  </div>
                ) : isVideo ? (
                  <div className="flex flex-col gap-2.5">
                    <div className="flex items-center gap-2 sm:gap-3">
                      <div className="flex flex-1 min-w-0 flex-wrap items-center gap-1.5 sm:gap-2">
                        {isFramePairUpload ? (
                          <>
                            <ChatTopTools
                              value={bottom}
                              onChange={setBottom}
                              showUpload={false}
                              showRole={false}
                              referencePickMode
                              referenceImages={veoFirstFrameAssets}
                              onReferenceImagesChange={(images) =>
                                setVideoMedia((prev) => ({ ...prev, first_frame: images[0] || null }))
                              }
                              maxReferenceImages={1}
                              assetLibraryLabel={`${t("video.firstFrame")} · ${t("asset.library")}`}
                            />
                            {videoConfig.upload_profile !== "first_frame" && <ChatTopTools
                              value={bottom}
                              onChange={setBottom}
                              showUpload={false}
                              showRole={isVeoFramePair}
                              referencePickMode
                              referenceImages={veoLastFrameAssets}
                              onReferenceImagesChange={(images) =>
                                setVideoMedia((prev) => ({ ...prev, last_frame: images[0] || null }))
                              }
                              maxReferenceImages={1}
                              assetLibraryLabel={`${t("video.lastFrame")} · ${t("asset.library")}`}
                            />}
                            {!isVeoFramePair && videoConfig.upload_profile !== "first_frame" && maxVideoAssetRefs > 0 ? (
                              <ChatTopTools
                                value={bottom}
                                onChange={setBottom}
                                showUpload={false}
                                referencePickMode
                                referenceImages={videoMedia.reference_images}
                                onReferenceImagesChange={(images) =>
                                  setVideoMedia((prev) => ({ ...prev, reference_images: images }))
                                }
                                maxReferenceImages={maxVideoAssetRefs}
                                assetLibraryLabel={`${t("video.referenceImage")} · ${t("asset.library")}`}
                              />
                            ) : null}
                          </>
                        ) : (isGatewayVideo || isAliyunMultimodal || isAliyunHappyHorse) ? (
                          <>
                            {isGatewayVideo && videoMaterialMode === "text" && (
                              <ChatTopTools value={bottom} onChange={setBottom} showUpload={false} showRole={false} />
                            )}
                            {(videoMaterialMode === "first_frame" || videoMaterialMode === "first_last") && (
                              <ChatTopTools
                                value={bottom}
                                onChange={setBottom}
                                showUpload={false}
                                showRole={false}
                                referencePickMode
                                referenceImages={veoFirstFrameAssets}
                                onReferenceImagesChange={(images) => setVideoMedia((prev) => ({ ...prev, first_frame: images[0] || null }))}
                                maxReferenceImages={1}
                                assetLibraryLabel={`${t("video.firstFrame")} · ${t("asset.library")}`}
                              />
                            )}
                            {videoMaterialMode === "first_last" && (
                              <ChatTopTools
                                value={bottom}
                                onChange={setBottom}
                                showUpload={false}
                                showRole={false}
                                referencePickMode
                                referenceImages={veoLastFrameAssets}
                                onReferenceImagesChange={(images) => setVideoMedia((prev) => ({ ...prev, last_frame: images[0] || null }))}
                                maxReferenceImages={1}
                                assetLibraryLabel={`${t("video.lastFrame")} · ${t("asset.library")}`}
                              />
                            )}
                            {(videoMaterialMode === "reference" || videoMaterialMode.split("_").includes("image")) && (
                              <ChatTopTools
                                value={bottom}
                                onChange={setBottom}
                                showUpload={false}
                                showRole={false}
                                referencePickMode
                                referenceImages={videoMedia.reference_images}
                                onReferenceImagesChange={(images) => setVideoMedia((prev) => ({ ...prev, reference_images: images.slice(0, videoReferenceCapacity(videoConfig, prev, videoMaterialMode).reference_images) }))}
                                maxReferenceImages={videoReferenceBudget.reference_images}
                                assetLibraryLabel={`${t("video.referenceImage")} · ${t("asset.library")}`}
                              />
                            )}
                            {isGatewayVideo && (["video", "audio"] as const).map((kind) => {
                              const slot = kind === "video" ? "reference_videos" : "reference_audios";
                              const max = videoReferenceBudget[slot];
                              if ((videoConfig[slot]?.max ?? 0) <= 0 || !(videoMaterialMode === "reference" || videoMaterialMode.split("_").includes(kind))) return null;
                              return <ChatTopTools
                                key={kind}
                                value={bottom}
                                onChange={setBottom}
                                showUpload={false}
                                showRole={false}
                                referencePickMode
                                referenceAssetKind={kind}
                                referenceImages={videoMedia[slot]}
                                onReferenceImagesChange={(items) => setVideoMedia((prev) => ({ ...prev, [slot]: items.slice(0, videoReferenceCapacity(videoConfig, prev, videoMaterialMode)[slot]) }))}
                                maxReferenceImages={max}
                                assetLibraryLabel={`${t(kind === "video" ? "video.referenceVideo" : "video.referenceAudio")} · ${t("asset.library")}`}
                              />;
                            })}
                            {isGatewayVideo && (
                              <ChatTopTools value={bottom} onChange={setBottom} showUpload={false} showAssets={false} />
                            )}
                          </>
                        ) : maxVideoAssetRefs > 0 ? (
                          <ChatTopTools
                            value={bottom}
                            onChange={setBottom}
                            showUpload={false}
                            referencePickMode
                            referenceImages={videoMedia.reference_images}
                            onReferenceImagesChange={(imgs) =>
                              setVideoMedia((prev) => ({ ...prev, reference_images: imgs }))
                            }
                            maxReferenceImages={maxVideoAssetRefs}
                          />
                        ) : null}
                        <VideoTopControls
                          schema={workbenchInputSchema}
                          values={params}
                          onChange={setParams}
                          videoConfig={videoConfig}
                        />
                      </div>
                      <InputToolbarMeta
                        onPricing={() => setPricingOpen(true)}
                        pricingLabel={mediaPricingLabel}
                        costHint={videoCostHint}
                      />
                    </div>
                  </div>
                ) : isAudio ? (
                  <div className="flex items-center gap-2 sm:gap-3">
                    <div className="flex items-center gap-2 min-w-0 flex-1 min-h-9 flex-wrap">
                      <AudioTopControls
                        schema={workbenchInputSchema}
                        values={params}
                        onChange={setParams}
                        audioConfig={audioConfig}
                      />
                    </div>
                    <InputToolbarMeta
                      onPricing={() => setPricingOpen(true)}
                      pricingLabel={mediaPricingLabel}
                      costHint={
                        model.price_rule?.billing_type === "per_token" || audioConfig.billing_hint !== "estimated"
                          ? undefined
                          : estimatedCost != null
                            ? t("workspace.estimatePerRun", { value: estimatedCost.toFixed(2) })
                            : null
                      }
                    />
                  </div>
                ) : (
                  <>
                    <SchemaForm schema={workbenchInputSchema} values={params} onChange={setParams} placement="top" />
                    {hasSchemaFields && (
                      <SchemaForm schema={workbenchInputSchema} values={params} onChange={setParams} placement="default" />
                    )}
                  </>
                )}
              </div>
            )}
            {isChat ? (
              <div className="flex flex-col">
                <div className="px-3 pt-3 sm:px-4">
                  {isChatSingle && !acceptsImages && <p className="mb-2 text-xs text-gray-500 dark:text-gray-400">{ts("当前模型不支持图片理解")}</p>}
                  <ChatTopTools value={bottom} onChange={setBottom} showAssets={false} showRole={false} uploadVariant="card" accept={chatAttachmentAccept(!isChatSingle || acceptsImages)} blockImages={isChatSingle && !acceptsImages} imageBlockedMessage={ts("当前模型不支持图片理解")} />
                </div>
                <textarea
                  value={prompt}
                  onChange={(e) => setPrompt(e.target.value)}
                  placeholder={promptPlaceholder}
                  rows={3}
                  className="w-full resize-none bg-transparent px-4 py-3 text-sm placeholder:text-gray-400 focus:outline-none"
                  onKeyDown={(e) => {
                    if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing && e.keyCode !== 229) {
                      e.preventDefault();
                      submit();
                    }
                  }}
                />
              </div>
            ) : isSeedance2 && videoMaterialMode === "draft_task" ? (
              <div className="px-3 py-3 sm:px-4">
                <VideoUploadArea
                  config={videoUploadConfig}
                  media={videoMedia}
                  onChange={setVideoMedia}
                  onError={setComposerError}
                  mode={videoMaterialMode}
                  draftTaskId={String(params.draft_task_id || "")}
                  onDraftTaskIdChange={(value) => setParams({ ...params, draft_task_id: value })}
                />
              </div>
            ) : isEnhancedVideoMaterial && videoMaterialMode !== "text" ? (
              <div className={clsx("flex flex-col", !stackVideoInput && "md:flex-row md:items-stretch")}>
                <div className={clsx("w-full min-w-0 px-3 pt-3 sm:px-4", !stackVideoInput && "pb-3 md:w-auto md:max-w-[62%] md:flex-none md:pr-1")}>
                  <VideoUploadArea
                    references={videoMentionsEnabled ? promptReferences : undefined} config={videoUploadConfig}
                    media={videoMedia}
                    onChange={setVideoMedia}
                    onError={setComposerError}
                    mode={videoMaterialMode}
                    showBudgetNotice={!isGrokVideo && !isZexMiniMax}
                    portraitAssetId={String(params.portrait_asset_id || "")}
                    portraitAssetType={params.portrait_asset_type === "video" ? "video" : "image"}
                    onPortraitAssetIdChange={isGatewayVideo ? undefined : (value) => setParams({ ...params, portrait_asset_id: value })}
                    onPortraitAssetTypeChange={isGatewayVideo ? undefined : (value) => setParams({ ...params, portrait_asset_type: value })}
                  />
                </div>
                <div className="flex min-w-0 flex-1 flex-col">
                  <VideoPromptTextarea enabled={videoMentionsEnabled} references={promptReferences} onValueChange={setPrompt}
                    value={prompt}
                    onChange={(e) => setPrompt(e.target.value)}
                    placeholder={promptPlaceholder}
                    rows={5}
                    className="min-h-28 w-full min-w-0 flex-1 resize-none bg-transparent px-4 py-3 text-sm placeholder:text-gray-400 focus:outline-none"
                    onKeyDown={(e) => {
                      if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing && e.keyCode !== 229) {
                        e.preventDefault();
                        submit();
                      }
                    }}
                  />
                </div>
              </div>
            ) : isVideo ? (
              <div className="flex flex-col">
                <div className="px-3 pt-3 sm:px-4">
                  <VideoUploadArea references={videoMentionsEnabled ? promptReferences : undefined} config={videoUploadConfig} media={videoMedia} onChange={setVideoMedia} onError={setComposerError} mode={isEnhancedVideoMaterial ? videoMaterialMode : undefined} />
                </div>
                <VideoPromptTextarea enabled={videoMentionsEnabled} references={promptReferences} onValueChange={setPrompt}
                  value={prompt}
                  onChange={(e) => setPrompt(e.target.value)}
                  placeholder={promptPlaceholder}
                  rows={stackVideoInput ? 5 : 4}
                  className="w-full resize-none bg-transparent px-4 py-3 text-sm placeholder:text-gray-400 focus:outline-none"
                  onKeyDown={(e) => {
                    if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing && e.keyCode !== 229) { e.preventDefault(); submit(); }
                  }}
                />
              </div>
            ) : isImage ? (
              <div className="flex flex-col">
                <div className="scroll-x-only flex h-16 w-full flex-nowrap items-center gap-2 px-3 pt-2 sm:px-4">
                  {refImages.map((img, i) => (
                    <div key={img.url} className="relative h-14 w-14 shrink-0 overflow-hidden rounded-xl border border-gray-200 bg-gray-100">
                      {/* eslint-disable-next-line @next/next/no-img-element */}
                      <img loading="lazy" decoding="async" src={img.url} alt={img.name} className="h-full w-full object-cover" />
                      <button type="button" onClick={() => setRefImages((prev) => prev.filter((_, idx) => idx !== i))} className="absolute right-0.5 top-0.5 flex h-5 w-5 items-center justify-center rounded-full bg-black/70 text-white" title={t("common.remove")}><X size={12} /></button>
                    </div>
                  ))}
                  {maxRefImages > 0 && refImages.length < maxRefImages ? (
                    <label className={`${REFERENCE_UPLOAD_CARD_CLASS} cursor-pointer transition hover:border-primary/40 hover:bg-primary/5 dark:border-white/10 dark:bg-white/5 dark:text-gray-300 dark:hover:bg-primary/10`}>
                      <Plus size={17} /><span className="text-[10px] whitespace-nowrap">{t("common.reference")} {refImages.length}/{maxRefImages}</span>
                      <span className="max-w-24 truncate text-[9px] leading-tight">{acceptTypeLabel(IMAGE_FILE_ACCEPT)}</span>
                      <input type="file" accept={IMAGE_FILE_ACCEPT} multiple className="hidden" disabled={uploading} onChange={(e) => { handleUpload(e.target.files); e.target.value = ""; }} />
                    </label>
                  ) : maxRefImages <= 0 ? <span className="text-xs text-gray-400">{t("model.referenceUnsupported")}</span> : null}
                </div>
                <textarea
                  value={prompt}
                  onChange={(e) => setPrompt(e.target.value)}
                  placeholder={promptPlaceholder}
                  rows={3}
                  className="w-full resize-none bg-transparent px-4 py-3 text-sm placeholder:text-gray-400 focus:outline-none"
                  onKeyDown={(e) => { if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing && e.keyCode !== 229) { e.preventDefault(); submit(); } }}
                />
              </div>
            ) : isAudio && audioConfig.input_layout === "dual" ? (
              <div className="flex flex-col">
                {audioConfig.show_upload && <div className="px-3 pt-3 sm:px-4"><AudioUploadButton url={audioRef?.url} name={audioRef?.name} onChange={setAudioRef} onError={setComposerError} /></div>}
              <div className="grid grid-cols-1 divide-y divide-gray-50 md:grid-cols-2 md:divide-x md:divide-y-0">
                <textarea
                  value={prompt}
                  onChange={(e) => setPrompt(e.target.value)}
                  placeholder={audioConfig.prompt_hint ? ts(audioConfig.prompt_hint) : t("workspace.placeholder.audio")}
                  rows={5}
                  className="w-full px-4 py-3 text-sm resize-none focus:outline-none bg-transparent placeholder:text-gray-400"
                  onKeyDown={(e) => {
                    if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing && e.keyCode !== 229) {
                      e.preventDefault();
                      submit();
                    }
                  }}
                />
                <textarea
                  value={audioSecondaryPrompt}
                  onChange={(e) => setAudioSecondaryPrompt(e.target.value)}
                  placeholder={
                    audioConfig.secondary_prompt_hint ? ts(audioConfig.secondary_prompt_hint) : ts("请输入音乐描述...")
                  }
                  rows={5}
                  className="w-full px-4 py-3 text-sm resize-none focus:outline-none bg-transparent placeholder:text-gray-400"
                  onKeyDown={(e) => {
                    if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing && e.keyCode !== 229) {
                      e.preventDefault();
                      submit();
                    }
                  }}
                />
              </div>
              </div>
            ) : isAudio ? (
              <div className="flex flex-col">
                {audioConfig.show_upload && <div className="px-3 pt-3 sm:px-4"><AudioUploadButton url={audioRef?.url} name={audioRef?.name} onChange={setAudioRef} onError={setComposerError} /></div>}
                <textarea value={prompt} onChange={(e) => setPrompt(e.target.value)} placeholder={promptPlaceholder} rows={4} className="w-full resize-none bg-transparent px-4 py-3 text-sm placeholder:text-gray-400 focus:outline-none" onKeyDown={(e) => { if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing && e.keyCode !== 229) { e.preventDefault(); submit(); } }} />
              </div>
            ) : (
              <div className="flex flex-col">
                {maxRefImages > 0 && (
                  <div className="flex flex-wrap items-center gap-2 px-3 pt-3 sm:px-4">
                    {refImages.map((img, i) => <div key={img.url} className="relative h-14 w-14 overflow-hidden rounded-xl border border-gray-200">{/* eslint-disable-next-line @next/next/no-img-element */}<img loading="lazy" decoding="async" src={img.url} alt={img.name} className="h-full w-full object-cover" /><button type="button" onClick={() => setRefImages((prev) => prev.filter((_, idx) => idx !== i))} className="absolute right-0.5 top-0.5 flex h-5 w-5 items-center justify-center rounded-full bg-black/70 text-white"><X size={11} /></button></div>)}
                    {refImages.length < maxRefImages && <label className="flex h-14 min-w-20 shrink-0 cursor-pointer flex-col items-center justify-center gap-1 rounded-xl border border-dashed border-gray-200 bg-gray-50 px-2 text-gray-400 transition hover:border-primary/40 hover:bg-primary/5 dark:border-white/10 dark:bg-white/5 dark:text-gray-300 dark:hover:bg-primary/10"><Plus size={17}/><span className="whitespace-nowrap text-[10px]">{uploading ? t("common.uploading") : t("common.reference")} {refImages.length}/{maxRefImages}</span><input type="file" accept="image/png,image/jpeg,image/webp,image/gif" multiple className="hidden" disabled={uploading} onChange={(e) => { handleUpload(e.target.files); e.target.value = ""; }} /></label>}
                  </div>
                )}
                <textarea
                  value={prompt}
                  onChange={(e) => setPrompt(e.target.value)}
                  placeholder={promptPlaceholder}
                  rows={3}
                  className="w-full resize-none bg-transparent px-4 py-3 text-sm placeholder:text-gray-400 focus:outline-none"
                  onKeyDown={(e) => {
                    if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing && e.keyCode !== 229) {
                      e.preventDefault();
                      submit();
                    }
                  }}
                />
              </div>
            )}
            <div
              className={
                isMultiCollab
                  ? "flex flex-col gap-2 px-3 sm:px-4 py-2.5 border-t border-gray-50 sm:flex-row sm:items-center sm:justify-between"
                  : "flex items-center justify-between gap-2 px-3 sm:px-4 py-2.5 border-t border-gray-50"
              }
            >
              <div
                className={
                  isMultiCollab
                    ? "w-full min-w-0 scroll-x-only sm:flex-1 sm:overflow-visible"
                    : "scroll-x-only flex flex-1 min-w-0 flex-nowrap items-center gap-1.5 overflow-x-auto sm:flex-wrap sm:gap-2 sm:overflow-visible"
                }
              >
                {isMultiCollab && <BottomBar value={bottom} onChange={setBottom} showWebSearch={false} showTimeout={false} />}
                {isChatSingle && (
                  <>
                    {capDeepThink && (
                      <button
                        type="button"
                        onClick={() => setDeepThink((enabled) => !enabled)}
                        aria-pressed={deepThink}
                        className={`h-9 rounded-xl border px-3 text-sm ${
                          deepThink
                            ? "border-primary/30 bg-primary/10 text-primary"
                            : "border-gray-200 bg-gray-50 text-gray-600 dark:border-white/10 dark:bg-white/5 dark:text-gray-300"
                        }`}
                      >
                        {t("workspace.deepThink")}
                      </button>
                    )}
                    {capWebSearch && (
                      <button
                        type="button"
                        onClick={() => setBottom({ ...bottom, web_search: !bottom.web_search })}
                        className={`h-9 px-3 rounded-xl border text-sm ${
                          bottom.web_search
                            ? "bg-primary/10 border-primary/30 text-primary"
                            : "bg-gray-50 border-gray-200 text-gray-600 dark:border-white/10 dark:bg-white/5 dark:text-gray-300"
                        }`}
                      >
                        {webSearchLabel(locale)}
                      </button>
                    )}
                  </>
                )}
                {isImage && (
                  <>
                    <ImageGenerationToolbar
                      count={imageCount}
                      onCountChange={(value) => {
                        const next = clampGenerationCount(value, imageCountMax);
                        setImageCount(next.count);
                        setParams((current) => ({ ...current, count: next.count, n: next.count }));
                        if (next.clamped) setComposerError(locale.toLowerCase().startsWith("zh") ? `生成数量已调整为 ${next.count}` : `Count adjusted to ${next.count}`);
                      }}
                      ratio={imageRatio}
                      onRatioChange={setImageRatio}
                      imageSize={imageSize}
                      onImageSizeChange={setImageSize}
                      exactSize={isAliyunQwenImage ? String(params.size || "auto") : undefined}
                      onExactSizeChange={isAliyunQwenImage && !imageProperties.size ? (value) => setParams({ ...params, size: value }) : undefined}
                      countOptions={imageCountOptions}
                      countMax={imageCountMax}
                      countAllowCustom={imageRuntime.count_allow_custom !== false}
                      showCount={!schemaProperties(imageOptionSchema).count && !schemaProperties(imageOptionSchema).n}
                      showRatio={!schemaProperties(imageOptionSchema).aspect_ratio && !schemaProperties(imageOptionSchema).size}
                      sizeTiers={imageSizeTiers}
                      ratios={isOpenAIImages ? (["1:1", "3:2", "2:3"] as ImageAspectRatio[]) : imageRatios}
                      allowAutoRatio={imageAllowsAutoRatio}
                      showSizeTier={!schemaProperties(imageOptionSchema).image_size && !schemaProperties(imageOptionSchema).size && !isOpenAIImages && imageRuntime.show_size_tier !== false}
                    />
                    <VideoOptionToolbar
                      schema={imageOptionSchema}
                      values={params}
                      videoConfig={{ count_options: imageCountOptions, count_max: imageCountMax, count_allow_custom: imageRuntime.count_allow_custom !== false }}
                      countUnit={t("unit.image")}
                      onChange={setParams}
                    />
                    <GenerationLanguageMenu languages={generationLanguages} value={languageCode} onChange={setLanguageCode} />
                  </>
                )}
                {isVideo && (
                  <>
                    {(videoConfig.show_channel || videoConfig.show_web_search) && (
                      <BottomBar
                        value={bottom}
                        onChange={setBottom}
                        showChannel={videoConfig.show_channel !== false}
                        showWebSearch={!!videoConfig.show_web_search}
                        showTimeout={false}
                      />
                    )}
                    <VideoOptionToolbar
                      schema={workbenchInputSchema}
                      values={params}
                      onChange={setParams}
                      videoConfig={videoConfig}
                      lockedOption={resolutionLock}
                    />
                    <GenerationLanguageMenu languages={generationLanguages} value={languageCode} onChange={setLanguageCode} />
                  </>
                )}
                {isAudio && (
                  <>
                    {(audioConfig.show_channel || audioConfig.show_web_search) && (
                      <BottomBar
                        value={bottom}
                        onChange={setBottom}
                        showChannel={audioConfig.show_channel !== false}
                        showWebSearch={!!audioConfig.show_web_search}
                        showTimeout={false}
                      />
                    )}
                    <AudioOptionToolbar
                      schema={workbenchInputSchema}
                      values={params}
                      onChange={setParams}
                      audioConfig={audioConfig}
                    />
                  </>
                )}
                {estimatedCost !== null && !isVideo && !isImage && !isAudio && !isMultiCollab && (
                  <span className="text-xs text-primary ml-1">
                    {t("workspace.estimateAmount", { value: estimatedCost.toFixed(4) })}
                  </span>
                )}
              </div>
              <div className={isMultiCollab ? "flex items-center justify-between gap-2 w-full sm:w-auto shrink-0" : "flex items-center gap-2 shrink-0"}>
                {tierUsage && (isVideo || isImage) && (
                  <span data-testid="tier-concurrency" className={`whitespace-nowrap text-xs ${tierAtLimit ? "text-red-500" : "text-gray-400"}`}>
                    {td("tier.usage", "进行中 {active}/{max}", { active: tierUsage.active_jobs, max: tierUsage.max_concurrent_jobs })}
                  </span>
                )}
                {showWatermarkHint && isVideo && (
                  <span data-testid="tier-watermark-hint" className="whitespace-nowrap text-xs text-amber-500">
                    {td("tier.plan.withWatermark", "作品含水印")}
                  </span>
                )}
                {estimatedCost !== null && isMultiCollab && (
                  <span className="text-xs text-primary whitespace-nowrap">
                    {t("workspace.estimateAmount", { value: estimatedCost.toFixed(4) })}
                  </span>
                )}
                {estimatedCost === null && estimateError && isMultiCollab && (
                  <span className="text-xs text-amber-500 whitespace-nowrap">
                    {t("workspace.modelPriceMissing")}
                  </span>
                )}
              <button
                onClick={() => {
                  if (streaming && isChat) {
                    chatAbortRef.current?.abort();
                    return;
                  }
                  submit();
                }}
                disabled={
                  ((isVideo || isImage) && tierAtLimit) ||
                  (streaming && !isChat) ||
                  (!streaming && (isVideo
                    ? videoConfig.prompt_required !== false && !prompt.trim()
                    : isAudio
                      ? audioConfig.prompt_required !== false && !prompt.trim()
                      : !prompt.trim()))
                }
                aria-label={streaming && isChat ? ts("停止") : ts("发送")}
                className="w-9 h-9 rounded-full bg-secondary text-white flex items-center justify-center hover:bg-secondary/90 disabled:opacity-40 transition shadow-md shrink-0"
              >
                {streaming && isChat ? <Square size={14} /> : <ArrowUp size={18} />}
              </button>
              </div>
            </div>
          </div>
        </div>
      </div>
        </div>
      </div>

      {/* Floating model badges - bottom right */}
      {isMultiCollab && (
        <>
          {/* Full badge (desktop, enough space) */}
          {!compactBadge && (
            <button type="button" onClick={openModelSelector} className={`fixed ${badgeBottom} right-8 soft-card px-3 py-2 shadow-lg z-10 hidden lg:flex flex-col gap-2 w-[160px] text-left transition hover:border-primary/30 hover:shadow-xl`} title={t("channel.customizeModels")}>
              <div className="flex items-center justify-between gap-1">
                <div className="flex items-center gap-1 text-xs font-medium text-gray-700 shrink-0 dark:text-gray-200"><Settings2 size={12} />{t("channel.answer")}</div>
                <div className="flex -space-x-2">
                  {visibleAnswerBadges.map((b, i) => (
                    <div key={b.code + i} style={{ zIndex: visibleAnswerBadges.length - i }}>
                      <BadgeCircle badge={b} size={28} />
                    </div>
                  ))}
                  {answerBadges.length === 0 && <div className="text-[11px] text-gray-400">{t("channel.unconfigured")}</div>}
                </div>
              </div>
              {answerBadges.length > 4 && <div className="-mt-1 text-right text-[10px] text-gray-400">+{answerBadges.length - 4}</div>}
              <div className="h-px bg-gray-100 dark:bg-white/10" />
              <div className="flex items-center justify-between gap-1">
                <div className="text-xs text-gray-500 shrink-0">{t("channel.summary")}</div>
                <div className="flex">
                  {summaryBadge ? (
                    <BadgeCircle badge={summaryBadge} size={28} />
                  ) : (
                    <div className="text-[11px] text-gray-400">{t("channel.unconfigured")}</div>
                  )}
                </div>
              </div>
            </button>
          )}

          {/* Compact badge (small/zoomed screens) */}
          {compactBadge && (
            <>
              <button
                type="button"
                onClick={openModelSelector}
                className={`fixed ${badgeBottom} right-4 z-10 soft-card w-10 h-10 flex items-center justify-center shadow-lg max-lg:hidden`}
                title={`${t("channel.answer")} / ${t("channel.summary")}`}
              >
                {summaryBadge ? (
                  <BadgeCircle badge={summaryBadge} size={32} />
                ) : answerBadges[0] ? (
                  <BadgeCircle badge={answerBadges[0]} size={32} />
                ) : (
                  <div className="text-[11px] text-gray-400">MM</div>
                )}
              </button>
            </>
          )}

          {badgeOpen && (
            <div className="fixed inset-0 z-[70] flex items-center justify-center bg-black/45 p-4" onClick={() => setBadgeOpen(false)}>
              <div role="dialog" aria-modal="true" className="flex max-h-[86vh] w-full max-w-2xl flex-col overflow-hidden rounded-2xl bg-white shadow-2xl dark:border dark:border-white/10 dark:bg-gray-900" onClick={(event) => event.stopPropagation()}>
                <div className="flex items-start justify-between gap-4 border-b border-gray-100 px-5 py-4 dark:border-white/10">
                  <div>
                    <div className="text-base font-bold text-gray-900 dark:text-gray-100">{t("channel.customizeModels")}</div>
                    <div className="mt-1 text-xs text-gray-500 dark:text-gray-400">{t("channel.selectionDescription")}</div>
                  </div>
                  <button type="button" className="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl border border-gray-200 bg-gray-50 text-gray-500 dark:border-white/10 dark:bg-white/5 dark:text-gray-300" onClick={() => setBadgeOpen(false)} aria-label={t("common.close")}>
                    <X size={16} />
                  </button>
                </div>

                <div className="min-h-0 flex-1 space-y-5 overflow-y-auto p-5">
                  <div className="relative">
                    <input
                      value={modelSearch}
                      onChange={(event) => setModelSearch(event.target.value)}
                      placeholder={t("channel.searchModels")}
                      className="w-full rounded-xl border border-gray-200 bg-gray-50 px-3 py-2.5 pr-9 text-sm outline-none focus:border-primary dark:border-white/10 dark:bg-white/5 dark:text-gray-100"
                    />
                    {modelSearch ? (
                      <button type="button" aria-label={t("common.clear")} onClick={() => setModelSearch("")} className="absolute right-2 top-1/2 -translate-y-1/2 text-gray-400 hover:text-gray-700">
                        <X size={14} />
                      </button>
                    ) : null}
                  </div>

                  <section>
                    <div className="mb-2 flex items-center justify-between gap-3">
                      <div>
                        <div className="text-sm font-semibold text-gray-900 dark:text-gray-100">{t("channel.answerModels")}</div>
                        <div className="mt-0.5 text-xs text-gray-400">{t("channel.answerSelectionHint")}</div>
                      </div>
                      <span className="rounded-full bg-primary/10 px-2 py-1 text-xs font-semibold text-primary">{draftAnswerCodes.length}/8</span>
                    </div>
                    <div className="grid gap-2 sm:grid-cols-2">
                      {filteredChatModels.map((item) => {
                        const checked = draftAnswerCodes.includes(item.code);
                        return (
                          <button key={`answer-${item.code}`} type="button" onClick={() => toggleDraftAnswer(item.code)} className={`flex min-w-0 items-center gap-3 rounded-xl border p-3 text-left transition ${checked ? "border-primary bg-primary/10" : "border-gray-200 hover:border-primary/30 dark:border-white/10 dark:bg-white/5"}`}>
                            <BadgeCircle badge={{ code: item.code, icon: item.icon_url, label: item.display_name }} size={34} />
                            <div className="min-w-0 flex-1">
                              <div className="truncate text-sm font-semibold text-gray-900 dark:text-gray-100">{item.display_name}</div>
                              <div className="truncate text-[11px] text-gray-400">{item.code}</div>
                            </div>
                            <span className={`flex h-5 w-5 shrink-0 items-center justify-center rounded-md border ${checked ? "border-primary bg-primary text-white" : "border-gray-300 dark:border-white/20"}`}>{checked ? <Check size={13} /> : null}</span>
                          </button>
                        );
                      })}
                    </div>
                  </section>

                  <section>
                    <div className="mb-2">
                      <div className="text-sm font-semibold text-gray-900 dark:text-gray-100">{t("channel.summaryModels")}</div>
                      <div className="mt-0.5 text-xs text-gray-400">{t("channel.summarySelectionHint")}</div>
                    </div>
                    <div className="grid gap-2 sm:grid-cols-2">
                      {filteredChatModels.map((item) => {
                        const checked = draftSummaryCode === item.code;
                        return (
                          <button key={`summary-${item.code}`} type="button" onClick={() => { setDraftSummaryCode(item.code); setModelSelectionError(""); }} className={`flex min-w-0 items-center gap-3 rounded-xl border p-3 text-left transition ${checked ? "border-secondary bg-secondary/10" : "border-gray-200 hover:border-secondary/30 dark:border-white/10 dark:bg-white/5"}`}>
                            <BadgeCircle badge={{ code: item.code, icon: item.icon_url, label: item.display_name }} size={34} />
                            <div className="min-w-0 flex-1">
                              <div className="truncate text-sm font-semibold text-gray-900 dark:text-gray-100">{item.display_name}</div>
                              <div className="truncate text-[11px] text-gray-400">{item.code}</div>
                            </div>
                            <span className={`h-5 w-5 shrink-0 rounded-full border-[5px] ${checked ? "border-secondary bg-white" : "border-gray-300 bg-transparent dark:border-white/20"}`} />
                          </button>
                        );
                      })}
                    </div>
                  </section>

                  {filteredChatModels.length === 0 && <div className="rounded-xl border border-dashed border-gray-200 py-8 text-center text-sm text-gray-400 dark:border-white/10">{t("channel.unconfigured")}</div>}
                  {modelSelectionError && <div className="rounded-xl bg-red-50 px-3 py-2 text-sm text-red-600 dark:bg-red-500/10 dark:text-red-300">{modelSelectionError}</div>}
                </div>

                <div className="flex items-center justify-end gap-2 border-t border-gray-100 px-5 py-4 dark:border-white/10">
                  <button type="button" onClick={() => setBadgeOpen(false)} className="rounded-xl border border-gray-200 px-4 py-2 text-sm text-gray-600 dark:border-white/10 dark:text-gray-300">{t("common.cancel")}</button>
                  <button type="button" onClick={applyModelSelection} disabled={draftAnswerCodes.length < 2 || !draftSummaryCode} className="rounded-xl bg-primary px-4 py-2 text-sm font-semibold text-dark disabled:cursor-not-allowed disabled:opacity-40">{t("channel.useCombination")}</button>
                </div>
              </div>
            </div>
          )}
        </>
      )}

      {pricingOpen && <PricingModal open={pricingOpen} onClose={() => setPricingOpen(false)} currentModelCode={model.code} />}
    </div>
  );
}
