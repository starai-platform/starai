export function creativeAgentVisible(
  agent: { name?: string; description?: string } | null | undefined,
  query: string
) {
  if (!agent) return false;
  const q = query.trim().toLowerCase();
  if (!q) return true;
  return `${agent.name || ""} ${agent.description || ""} agent 通用智能体`.toLowerCase().includes(q);
}

export function shouldConfirmNewTask(state: {
  prompt?: string;
  messages?: unknown[];
  taskOutput?: string | null;
  taskImages?: unknown[];
  taskVideos?: unknown[];
}) {
  return Boolean(
    state.prompt?.trim()
    || state.messages?.length
    || state.taskOutput
    || state.taskImages?.length
    || state.taskVideos?.length
  );
}

export function openedHistoryPrompt() {
  return "";
}

export function withSecondsSettlementNote(billingType: string | undefined, estimate: string, note: string) {
  if (billingType !== "per_second" || !estimate || !note) return estimate;
  return `${estimate} · ${note}`;
}

export function notificationWorkPath(workPublicID?: string) {
  const id = (workPublicID || "").trim();
  if (!id) return "";
  return `/app/works?work=${encodeURIComponent(id)}`;
}

export function acceptTypeLabel(accept: string) {
  return accept.split(",").map((part) => part.trim()).filter(Boolean).join(", ");
}

export const CHAT_FILE_ACCEPT = "image/*,video/*,audio/*,.pdf,.doc,.docx,.txt,.md";
export const IMAGE_FILE_ACCEPT = "image/png,image/jpeg,image/webp,image/gif";

export const REFERENCE_UPLOAD_CARD_CLASS = "flex h-14 min-w-20 shrink-0 flex-col items-center justify-center gap-1 rounded-xl border border-dashed border-gray-200 bg-gray-50 px-2 text-gray-400";

export function activeTaskStorageKey(modelCode: string) {
  return `starai-open-task:${modelCode}`;
}

export function mediaSubmitClearsInput(status: string) {
  const normalized = status.toLowerCase();
  return normalized !== "failed" && normalized !== "error" && normalized !== "canceled" && normalized !== "cancelled";
}

export function terminalTaskProgress(status: string, reported: number) {
  const normalized = status.toLowerCase();
  if (normalized === "succeeded" || normalized === "success" || normalized === "completed") return 100;
  return reported;
}
