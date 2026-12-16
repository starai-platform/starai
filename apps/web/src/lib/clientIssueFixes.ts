export const NICKNAME_MAX_RUNES = 64;

const WITHDRAWAL_STATUS_ZH: Record<string, string> = {
  pending: "待审核",
  approved: "已通过",
  paid: "已打款",
  rejected: "已拒绝",
  cancelled: "已取消",
};

export function withdrawalStatusLabel(status: string, locale: string) {
  if (!locale.toLowerCase().startsWith("zh")) return status;
  return WITHDRAWAL_STATUS_ZH[status] || status;
}

export function nicknameTooLong(nickname: string) {
  return Array.from(nickname).length > NICKNAME_MAX_RUNES;
}

export function profileDisplayName(loggedIn: boolean, nickname: string | null | undefined) {
  if (!loggedIn) return "";
  const trimmed = (nickname || "").trim();
  return trimmed;
}

export function samePassword(oldPassword: string, newPassword: string) {
  return oldPassword.length > 0 && oldPassword === newPassword;
}

export function resolveApiTokenName(name: string, locale: string) {
  const trimmed = name.trim();
  if (trimmed) return trimmed;
  return locale.toLowerCase().startsWith("zh") ? "默认密钥" : "Default key";
}

export function displayTokenCurrency(currency?: string) {
  const value = (currency || "").trim();
  if (!value || value.toUpperCase() === "POINT" || value.toLowerCase() === "compute") return "算力";
  if (value.toUpperCase() === "CNY") return "¥";
  if (value.toUpperCase() === "USD") return "$";
  return value;
}

export function formatTokenAmount(currency: string | undefined, amount: string, computeLabel = "算力") {
  const display = displayTokenCurrency(currency);
  return display === "算力" ? `${amount} ${computeLabel}` : `${display}${amount}`;
}

export function upstreamCostToCompute(
  rate: number | null,
  rule: { points_per_cny?: unknown; platform_multiplier?: unknown } | null | undefined,
) {
  if (rate === null || !Number.isFinite(rate)) return null;
  const points = Number(rule?.points_per_cny);
  const multiplier = Number(rule?.platform_multiplier);
  const pointsFactor = Number.isFinite(points) && points > 0 ? points : 1;
  const multiplierFactor = Number.isFinite(multiplier) && multiplier > 0 ? multiplier : 1;
  return rate * pointsFactor * multiplierFactor;
}

export function imageCountLimit(modelCode: string, configuredMax: number) {
  const code = modelCode.toLowerCase();
  const isGptImage2 = code.includes("gpt-image-2") && !code.includes("2.5") && !code.includes("2-5");
  const max = Math.max(1, Number.isFinite(configuredMax) && configuredMax > 0 ? configuredMax : 1);
  return isGptImage2 ? Math.min(max, 10) : max;
}

export function clampGenerationCount(value: number, max: number) {
  const limit = Math.max(1, max);
  if (!Number.isFinite(value) || value < 1) return { count: 1, clamped: value !== 1 };
  if (value > limit) return { count: limit, clamped: true };
  return { count: Math.floor(value), clamped: false };
}

export function webSearchLabel(locale: string) {
  return locale.toLowerCase().startsWith("zh") ? "联网搜索" : "Web search";
}

const IMAGE_ATTACHMENT = /\.(png|jpe?g|gif|webp|bmp|svg)$/i;

export function modelAcceptsImages(capabilities: { vision?: boolean; image_input?: boolean; multimodal?: boolean } | null | undefined) {
  const caps = capabilities || {};
  if (typeof caps.vision === "boolean") return caps.vision;
  if (typeof caps.image_input === "boolean") return caps.image_input;
  if (typeof caps.multimodal === "boolean") return caps.multimodal;
  return false;
}

export function chatAttachmentAccept(acceptsImages: boolean) {
  const documents = "video/*,audio/*,.pdf,.doc,.docx,.txt,.md";
  return acceptsImages ? `image/*,${documents}` : documents;
}

export function isImageAttachment(name: string, mimeType?: string) {
  if ((mimeType || "").toLowerCase().startsWith("image/")) return true;
  return IMAGE_ATTACHMENT.test(name || "");
}

export function canSendCustomMedia(type: string, modelCode: string) {
  if (type !== "speech" && type !== "music") return true;
  return modelCode.trim().length > 0;
}

export function appendSuggestion(current: string, suggestion: string) {
  const next = suggestion.trim();
  if (!next) return current;
  const existing = current.trim();
  if (!existing) return next;
  return `${existing} ${next}`;
}

export function galleryStatusText(status: string | undefined, locale: string) {
  if (!locale.toLowerCase().startsWith("zh")) return status || "none";
  if (status === "pending") return "待审核";
  if (status === "approved") return "已通过";
  return "";
}

export function publishAlreadySent(status: string | undefined) {
  return status === "pending" || status === "approved";
}
