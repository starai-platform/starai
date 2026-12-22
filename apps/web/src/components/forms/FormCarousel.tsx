"use client";

import { useEffect, useRef, useState } from "react";
import type { FormBlock } from "@starai/shared-types";
import type { FormLabels } from "./labels";
import { safeFormLink } from "./answers";

export function FormCarousel({ block, labels }: { block: FormBlock; labels: FormLabels }) {
  const [broken, setBroken] = useState<string[]>([]);
  const [index, setIndex] = useState(0);
  const [hover, setHover] = useState(false);
  const [focused, setFocused] = useState(false);
  const [suspended, setSuspended] = useState(true);
  const start = useRef<{ x: number; y: number } | null>(null);
  const swiped = useRef(false);
  const slides = (block.slides || []).filter(s => s.url && !broken.includes(s.url));
  const total = slides.length;
  const current = index % (total || 1);
  const slide = slides[current];
  const interval = block.interval_ms ?? 5000;
  const rotate = total > 1 && interval > 0 && !hover && !focused && !suspended;

  useEffect(() => {
    const motion = window.matchMedia("(prefers-reduced-motion: reduce)");
    const sync = () => setSuspended(document.hidden || motion.matches);
    sync();
    motion.addEventListener("change", sync);
    document.addEventListener("visibilitychange", sync);
    return () => {
      motion.removeEventListener("change", sync);
      document.removeEventListener("visibilitychange", sync);
    };
  }, []);
  useEffect(() => {
    if (!rotate) return;
    const timer = setTimeout(() => setIndex((current + 1) % total), Math.max(2000, interval));
    return () => clearTimeout(timer);
  }, [current, interval, total, rotate]);

  if (!slide) return null;
  const move = (step: number) => setIndex((current + step + total) % total);
  const link = safeFormLink(slide.link);
  const image = (
    // eslint-disable-next-line @next/next/no-img-element
    <img src={slide.url} alt={slide.alt || block.label || labels.image}
      className="block h-auto w-full"
      referrerPolicy="no-referrer" draggable={false} onError={() => setBroken(old => [...old, slide.url])} />
  );
  return (
    <section className="relative w-full touch-pan-y overflow-hidden rounded-2xl bg-gray-100 dark:bg-gray-800"
      aria-label={block.label || labels.image}
      onMouseEnter={() => setHover(true)} onMouseLeave={() => setHover(false)}
      onFocus={() => setFocused(true)} onBlur={e => { if (!e.currentTarget.contains(e.relatedTarget)) setFocused(false); }}
      onKeyDown={e => {
        if (e.key === "ArrowLeft" || e.key === "ArrowRight") {
          e.preventDefault();
          move(e.key === "ArrowRight" ? 1 : -1);
        }
      }}
      onTouchStart={e => {
        swiped.current = false;
        start.current = { x: e.touches[0].clientX, y: e.touches[0].clientY };
      }}
      onTouchEnd={e => {
        if (!start.current || total < 2) return;
        const dx = e.changedTouches[0].clientX - start.current.x;
        const dy = e.changedTouches[0].clientY - start.current.y;
        if (Math.abs(dx) > 40 && Math.abs(dx) > Math.abs(dy)) {
          swiped.current = true;
          move(dx < 0 ? 1 : -1);
        }
        start.current = null;
      }}
      onClickCapture={e => {
        if (swiped.current && e.detail) { e.preventDefault(); e.stopPropagation(); }
        swiped.current = false;
      }}>
      {link ? <a className="block w-full" href={link} target="_blank" rel="noopener noreferrer">{image}</a> : image}
      {total > 1 && (
        <div className="absolute inset-x-0 bottom-0 mx-auto flex w-fit items-center">
          {slides.map((s, i) => (
            <button key={i} type="button" className="grid h-11 w-7 place-items-center" onClick={() => setIndex(i)}
              aria-label={(s.alt || labels.image) + " " + (i + 1) + "/" + total} aria-current={i === current}>
              <span className={i === current ? "h-2 w-5 rounded-full bg-white shadow ring-1 ring-black/20" : "size-2 rounded-full bg-white/60 shadow ring-1 ring-black/20"} />
            </button>
          ))}
        </div>
      )}
    </section>
  );
}
