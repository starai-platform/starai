export interface AnnouncementAction {
  form_closed?: boolean;
  href?: string;
  action_label?: string;
  open_mode?: "auto" | "same" | "new";
}

export interface BannerStyle {
  accent?: string;
  start?: string;
  end?: string;
  text?: string;
  button?: string;
  button_text?: string;
}

export type BannerPlacement = "home" | "workbench";

// Keep both ends readable, with a maximum scrolling speed of 42 CSS pixels per second.
export function bannerTitleTimeline(textWidth: number, availableWidth: number) {
  const distance = Math.max(0, textWidth - availableWidth);
  const holdMs = 1200;
  const duration = Math.max(5000, 2 * holdMs + (distance / 42) * 1000);
  const hold = holdMs / duration;
  const end = `translateX(-${distance}px)`;
  const frames = distance
    ? [
        { transform: "translateX(0)", offset: 0 },
        { transform: "translateX(0)", offset: hold },
        { transform: end, offset: 1 - hold },
        { transform: end, offset: 1 },
      ]
    : [];
  return { frames, duration };
}

// The title and its clipping container can resize independently (fonts, CTA, viewport).
// Use one timeline for scrolling and rotation so a long title always finishes first.
export function bindBannerTitle(text: HTMLElement, advance?: () => void) {
  const viewport = text.parentElement!;
  const reduced = window.matchMedia("(prefers-reduced-motion: reduce)");
  let motion: Animation | undefined;
  let paused = false;
  const update = () => {
    motion?.cancel();
    motion = undefined;
    if (reduced.matches) return;
    viewport.scrollLeft = 0;
    const { frames, duration } = bannerTitleTimeline(text.offsetWidth, viewport.clientWidth);
    if (!frames.length && !advance) return;
    motion = text.animate(frames, { duration, iterations: advance ? 1 : Infinity, fill: "forwards" });
    if (advance) motion.onfinish = advance;
    if (paused) motion.pause();
  };
  const observer = new ResizeObserver(update);
  observer.observe(viewport);
  observer.observe(text);
  reduced.addEventListener("change", update);
  return {
    setPaused(value: boolean) {
      paused = value;
      if (paused) motion?.pause();
      else motion?.play();
    },
    disconnect() {
      observer.disconnect();
      reduced.removeEventListener("change", update);
      motion?.cancel();
    },
  };
}

export interface AnnouncementSettings {
  kind: "normal" | "forced" | "banner";
  target_type: "none" | "url" | "form";
  target_url?: string;
  form_id?: number;
  form_title?: string;
  banner_style?: BannerStyle;
  placements?: BannerPlacement[];
  delivery_paused?: boolean;
  priority?: number;
  last_pushed_at?: string;
}

// Use the same colour validation and contrast calculation in the editor and public banner.
export function validBannerColor(value?: string): value is string {
  return !!value && /^#[a-f0-9]{6}$/i.test(value);
}

function luminance(hex: string) {
  return [1, 3, 5].reduce((sum, i, n) => {
    const c = parseInt(hex.slice(i, i + 2), 16) / 255;
    return sum + [0.2126, 0.7152, 0.0722][n] * (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4);
  }, 0);
}

function mix(a: string, b: string, amount: number) {
  return (
    "#" +
    [1, 3, 5]
      .map((i) =>
        Math.round(parseInt(a.slice(i, i + 2), 16) * amount + parseInt(b.slice(i, i + 2), 16) * (1 - amount))
          .toString(16)
          .padStart(2, "0"),
      )
      .join("")
  );
}

function readable(backgrounds: string[], wanted?: string) {
  return [wanted, "#111827", "#ffffff", "#000000"].find(
    (color) =>
      validBannerColor(color) &&
      backgrounds.every((bg) => {
        const a = luminance(bg),
          b = luminance(color);
        return (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05) >= 4.5;
      }),
  );
}

export function bannerPalette(style: BannerStyle = {}, dark = false) {
  const accent = validBannerColor(style.accent) ? style.accent : "#12D6A3";
  const panel = dark ? "#111827" : "#ffffff";
  const start = validBannerColor(style.start) ? style.start : mix(accent, panel, 0.16);
  const end = validBannerColor(style.end) ? style.end : mix(accent, panel, 0.12);
  const middle = style.start || style.end ? mix(start, end, 0.5) : mix(accent, panel, 0.05);
  const stops = [start, middle, end];
  const text = readable([...stops, mix(start, middle, 0.5), mix(middle, end, 0.5)], style.text);
  const button = validBannerColor(style.button) ? style.button : accent;
  const buttonText = readable([button], style.button_text)!;
  return {
    background: text ? "linear-gradient(105deg, " + stops.join(", ") + ")" : start,
    text: text || readable([start])!,
    border: mix(accent, panel, 0.22),
    button,
    buttonText,
    adjusted:
      !text || !!(style.text && text !== style.text) || !!(style.button_text && buttonText !== style.button_text),
  };
}

export function safeAnnouncementHref(value?: string): string | undefined {
  if (!value || /[\\\u0000-\u001f\u007f]/.test(value)) return;
  if (/^\/(?!\/)/.test(value)) return value;
  try {
    const url = new URL(value);
    if (url.protocol === "https:" && !url.username && !url.password) return url.href;
  } catch {
    /* Invalid targets render as plain text. */
  }
}
