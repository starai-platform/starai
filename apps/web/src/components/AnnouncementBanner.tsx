"use client";

import {
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type CSSProperties,
  type MouseEventHandler,
} from "react";
import { ChevronRight, Megaphone, X } from "lucide-react";
import {
  bannerPalette,
  bindBannerTitle,
  safeAnnouncementHref,
  type Announcement,
  type AnnouncementAction,
  type BannerPlacement,
} from "@starai/shared-types";
import { api } from "@/lib/api";
import { useI18n } from "@/i18n/I18nProvider";

const closedKey = "starai_banner_closed_this_visit";
let closedInMemory = false;
const labels: Record<string, string[]> = {
  "zh-CN": ["活动", "关闭横幅", "立即报名", "查看详情"],
  "en-US": ["Events", "Dismiss banner", "Sign up", "View details"],
  "ja-JP": ["イベント", "バナーを閉じる", "申し込む", "詳細を見る"],
  "ko-KR": ["이벤트", "배너 닫기", "신청하기", "자세히 보기"],
  "vi-VN": ["Sự kiện", "Đóng biểu ngữ", "Đăng ký", "Xem chi tiết"],
};

function useBannerLabels() {
  const { locale } = useI18n();
  return labels[locale] || labels["en-US"];
}

function isNewTab(item: AnnouncementAction, workbench: boolean) {
  return item.open_mode === "new" || (item.open_mode !== "same" && (workbench || !!item.href?.startsWith("https://")));
}

export function AnnouncementLink({
  item,
  onClick,
}: {
  item: AnnouncementAction;
  onClick?: MouseEventHandler<HTMLAnchorElement>;
}) {
  const words = useBannerLabels();
  const href = safeAnnouncementHref(item.href);
  if (!href) return null;
  return (
    <a
      href={href}
      target={isNewTab(item, true) ? "_blank" : "_self"}
      rel="noopener noreferrer"
      onClick={onClick}
      className="mt-2 inline-flex items-center gap-1 text-sm font-semibold text-emerald-700 hover:underline dark:text-primary"
    >
      {item.action_label || words[href.startsWith("/f/") && !item.form_closed ? 2 : 3]} <ChevronRight size={14} />
    </a>
  );
}

type BannerResult = { items?: Announcement[]; server_time: string };

export function AnnouncementBanner({ placement }: { placement: BannerPlacement }) {
  const words = useBannerLabels();
  const [closed, setClosed] = useState(false);
  const [items, setItems] = useState<Announcement[]>([]);
  const [selected, setSelected] = useState<number>();
  const [paused, setPaused] = useState(false);
  const [visible, setVisible] = useState(false);
  const section = useRef<HTMLElement>(null);
  const current = items.find((item) => item.id === selected) || items[0];
  const hasBanner = !!current;
  const workbench = placement === "workbench";
  const nextId = items.length > 1 ? items[(items.indexOf(current) + 1) % items.length].id : undefined;
  const title = useRef<HTMLSpanElement>(null);
  const motion = useRef<ReturnType<typeof bindBannerTitle> | null>(null);

  useEffect(() => {
    if (closed || closedInMemory) return;
    const dismissed = () => {
      try {
        return sessionStorage.getItem(closedKey) === "1";
      } catch {
        return closedInMemory;
      }
    };
    if (dismissed()) return;
    let active = true;
    let pending = false;
    let lastLoad = 0;
    let expiry: ReturnType<typeof setTimeout>;
    const controller = new AbortController();
    const refresh = async () => {
      if (pending || document.hidden || Date.now() - lastLoad < 1500) return;
      pending = true;
      lastLoad = Date.now();
      try {
        const result = await api<BannerResult>("/api/announcements/banners?placement=" + placement, {
          signal: controller.signal,
          cache: "no-store",
        });
        if (!active) return;
        const list = result.items || [];
        const offset = Date.parse(result.server_time) - Date.now() || 0;
        const update = () => {
          if (!active) return;
          const now = Date.now() + offset;
          const live = list.filter((a) => !a.ends_at || Date.parse(a.ends_at) > now);
          setItems(live);
          const ms = Math.min(...live.map((a) => (a.ends_at ? Date.parse(a.ends_at) - now : Infinity)));
          if (ms < 120000) expiry = setTimeout(update, ms + 10);
        };
        clearTimeout(expiry);
        update();
      } catch {
        if (active) {
          clearTimeout(expiry);
          setItems([]);
        }
      } finally {
        pending = false;
      }
    };
    const sync = () => {
      // A restored back/forward-cache page may predate a close on another route.
      if (dismissed()) {
        setClosed(true);
        return;
      }
      setVisible(!document.hidden && !document.fullscreenElement);
      if (!document.hidden) void refresh();
    };
    sync();
    const timer = setInterval(refresh, 60000);
    document.addEventListener("visibilitychange", sync);
    document.addEventListener("fullscreenchange", sync);
    window.addEventListener("focus", sync);
    window.addEventListener("pageshow", sync);
    return () => {
      active = false;
      clearInterval(timer);
      clearTimeout(expiry);
      controller.abort();
      document.removeEventListener("visibilitychange", sync);
      document.removeEventListener("fullscreenchange", sync);
      window.removeEventListener("focus", sync);
      window.removeEventListener("pageshow", sync);
    };
  }, [closed, placement]);

  const href = safeAnnouncementHref(current?.href);
  useLayoutEffect(() => {
    if (!title.current || closed) return;
    motion.current = bindBannerTitle(title.current, nextId === undefined ? undefined : () => setSelected(nextId));
    return () => {
      motion.current?.disconnect();
      motion.current = null;
    };
  }, [closed, current?.id, current?.title, href, nextId]);

  useLayoutEffect(() => {
    motion.current?.setPaused(!visible || paused);
  }, [visible, paused, current?.id, current?.title, href, nextId]);

  useLayoutEffect(() => {
    const node = section.current;
    if (!workbench || !node || closed) return;
    const root = document.documentElement;
    const update = () => root.style.setProperty("--banner-height", node.offsetHeight + "px");
    update();
    const observer = new ResizeObserver(update);
    observer.observe(node);
    return () => {
      observer.disconnect();
      root.style.removeProperty("--banner-height");
    };
  }, [workbench, closed, hasBanner]);

  if (closed || !current) return null;
  const dismiss = () => {
    closedInMemory = true;
    try {
      sessionStorage.setItem(closedKey, "1");
    } catch {
      /* memory fallback */
    }
    setClosed(true);
  };
  const light = bannerPalette(current.banner_style, !workbench);
  const dark = bannerPalette(current.banner_style, true);
  const colors = {
    "--banner-light": light.background,
    "--banner-dark": dark.background,
    "--banner-text": light.text,
    "--banner-text-dark": dark.text,
    "--banner-line": light.border,
    "--banner-line-dark": dark.border,
  } as CSSProperties;
  const message = (
    <span key={current.id} className="campaign-message inline-flex min-w-0 items-center justify-center gap-2 sm:gap-3">
      <span
        className="min-w-0 overflow-hidden whitespace-nowrap font-medium leading-[18px] motion-reduce:overflow-x-auto"
        title={current.title}
      >
        <span className="block w-max" ref={title}>{current.title}</span>
      </span>
      {href && (
        <span
          className="inline-flex max-w-[min(38vw,16rem)] shrink-0 items-center rounded-full px-2 py-1 text-xs font-semibold sm:px-3"
          style={{ backgroundColor: light.button, color: light.buttonText }}
        >
          <span className="truncate">
            {current.action_label || words[current.target_type === "form" && !current.form_closed ? 2 : 3]}
          </span>
          <ChevronRight className="shrink-0" size={14} />
        </span>
      )}
    </span>
  );
  return (
    <section
      ref={section}
      aria-label={words[0]}
      style={colors}
      className="campaign-banner sticky top-0 z-[45] flex min-h-11 w-full shrink-0 items-center px-1 text-sm sm:px-3"
      onMouseEnter={() => setPaused(true)}
      onMouseLeave={(e) => setPaused(e.currentTarget.contains(document.activeElement))}
      onFocus={() => setPaused(true)}
      onBlur={(e) => setPaused(e.currentTarget.matches(":hover") || e.currentTarget.contains(e.relatedTarget))}
    >
      {href ? (
        <a
          className="flex min-h-11 min-w-0 flex-1 items-center py-1 no-underline"
          href={href}
          target={isNewTab(current, workbench) ? "_blank" : "_self"}
          rel="noopener noreferrer"
        >
          <Megaphone size={16} className="mx-2 shrink-0 sm:mx-3" aria-hidden />
          <span className="flex min-w-0 flex-1 justify-center">{message}</span>
        </a>
      ) : (
        <div className="flex min-w-0 flex-1 items-center py-1">
          <Megaphone size={16} className="mx-2 shrink-0 sm:mx-3" aria-hidden />
          <span className="flex min-w-0 flex-1 justify-center">{message}</span>
        </div>
      )}
      <button
        type="button"
        aria-label={words[1]}
        onClick={dismiss}
        className="grid h-11 w-11 shrink-0 place-items-center rounded-full hover:bg-black/10"
      >
        <X size={16} />
      </button>
    </section>
  );
}
