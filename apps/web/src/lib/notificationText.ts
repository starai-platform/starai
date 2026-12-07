type TFn = (key: string, vars?: Record<string, string | number>) => string;

const TITLE_KEYS: Record<string, string> = {
  "生成完成": "notifications.generatedCompleted",
  "生成成功": "notifications.generatedCompleted",
  "任务完成": "notifications.taskCompleted",
  "任务成功": "notifications.taskCompleted",
  "生成失败": "notifications.generatedFailed",
  "任务失败": "notifications.taskFailed",
  "套餐即将到期": "notifications.planExpiring",
  "套餐购买成功": "notifications.planPurchased",
  "套餐升级成功": "notifications.planUpgraded",
};

const TYPE_KEYS: Record<string, string> = {
  generation_completed: "notifications.generatedCompleted",
  generation_failed: "notifications.generatedFailed",
  task_completed: "notifications.taskCompleted",
  task_failed: "notifications.taskFailed",
  plan_expiring: "notifications.planExpiring",
  plan_purchased: "notifications.planPurchased",
  plan_upgraded: "notifications.planUpgraded",
};

export function notificationTitle(t: TFn, title: string, type?: string) {
  const normalizedTitle = String(title || "").trim();
  const normalizedType = String(type || "").trim();
  const key = TITLE_KEYS[normalizedTitle] || TYPE_KEYS[normalizedType];
  return key ? t(key) : normalizedTitle;
}

/**
 * Plan expiry reminders carry data ({"plan","ends_at"}) so that the text can be shown in
 * the user's language and time zone. Other notifications are shown as sent.
 */
export function notificationContent(t: TFn, content: string, type?: string, locale?: string) {
  if (String(type || "").trim() !== "plan_expiring") return content;
  try {
    const data = JSON.parse(content) as { plan?: string; ends_at?: string };
    if (!data.plan || !data.ends_at) return content;
    const date = new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeStyle: "short" }).format(new Date(data.ends_at));
    return t("notifications.planExpiringContent", { plan: data.plan, date });
  } catch {
    return content;
  }
}
