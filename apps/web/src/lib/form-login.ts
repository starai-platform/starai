const RETURN_KEY = "starai_form_login";
const RETURN_TTL = 10 * 60_000;

export function formSource(search: string): string {
  const source = new URLSearchParams(search).get("source") ?? "";
  return /^[a-zA-Z0-9_.-]{1,180}$/.test(source) ? source : "";
}

// Only a local form route can override the normal /app login destination.
export function formReturnPath(value?: string): string {
  if (!value) return "";
  const [path, query] = value.split("?", 2);
  if (!/^\/f\/[a-zA-Z0-9_-]{1,128}$/.test(path)) return "";
  const source = formSource(query || "");
  return source ? `${path}?source=${source}` : path;
}

export function rememberOAuthForm(path: string) {
  try {
    const to = formReturnPath(path);
    if (to) sessionStorage.setItem(RETURN_KEY, JSON.stringify({ to, expires: Date.now() + RETURN_TTL }));
    else sessionStorage.removeItem(RETURN_KEY);
  } catch { /* OAuth still works if the browser blocks storage. */ }
}

export function consumeOAuthForm(): string {
  try {
    const raw = sessionStorage.getItem(RETURN_KEY);
    sessionStorage.removeItem(RETURN_KEY);
    if (!raw) return "";
    const { to, expires } = JSON.parse(raw);
    return typeof expires === "number" && expires > Date.now() ? formReturnPath(to) : "";
  } catch {
    return "";
  }
}
