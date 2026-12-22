"use client";

import { useCallback, useEffect, useRef, useState, type CSSProperties, type FormEvent } from "react";
import dynamic from "next/dynamic";
import Link from "next/link";
import { ArrowRight, CalendarClock, Check, Clock, LoaderCircle, LogIn, RotateCw, Users } from "lucide-react";
import type { PublicForm } from "@starai/shared-types";
import { SiteBrand } from "@/components/SiteBrand";
import { UILanguageSelector } from "@/components/UILanguageSelector";
import { useI18n } from "@/i18n/I18nProvider";
import { api } from "@/lib/api";
import { resolveWorkbenchTheme, type WorkbenchTheme } from "@/lib/workbench-theme";
import { answerError, buttonColors, initialAnswers, isField, safeFormLink } from "./answers";
import { formLabels, type FormLabels } from "./labels";
import { FormRequestError, getForm, newRequestKey, submitForm } from "./request";
import { FormCarousel } from "./FormCarousel";
import { FormField, fieldStyle } from "./FormField";

const LoginModal = dynamic(() => import("@/components/LoginModal").then(m => m.LoginModal));
const primary = "flex min-h-12 w-full items-center justify-center gap-2 rounded-xl px-4 py-3 text-base font-semibold transition hover:brightness-95 disabled:opacity-60";
const secondary = "inline-flex min-h-11 items-center justify-center gap-2 rounded-xl border border-gray-200 px-4 text-sm font-medium hover:bg-gray-50 dark:border-white/15 dark:hover:bg-white/5";
const muted = "text-sm text-gray-600 dark:text-gray-400";

export function PublicFormPage({ code, theme }: { code: string; theme: WorkbenchTheme }) {
  const { t, locale } = useI18n();
  const labels = formLabels(locale);
  const [form, setForm] = useState<PublicForm>();
  const [error, setError] = useState<"unavailable" | "retry" | "rate">();
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    const sync = () => {
      let value = null;
      try { value = localStorage.getItem("theme"); } catch { /* use site preference */ }
      document.documentElement.classList.toggle("dark", resolveWorkbenchTheme(value, theme) === "dark");
    };
    sync();
    window.addEventListener("storage", sync);
    return () => window.removeEventListener("storage", sync);
  }, [theme]);
  useEffect(() => {
    let live = true;
    setError(undefined);
    getForm(code).then(result => {
      if (live) setForm(result);
    }).catch(e => {
      if (live) setError(e instanceof FormRequestError && (e.reason === "unavailable" || e.reason === "rate") ? e.reason : "retry");
    });
    return () => { live = false; };
  }, [code, attempt]);
  useEffect(() => {
    if (!form) return;
    const original = document.title;
    document.title = form.design.title + " · " + original;
    return () => { document.title = original; };
  }, [form]);
  return (
    <main className="min-h-dvh bg-[#EEF1F6] px-4 pb-[calc(env(safe-area-inset-bottom)+2.5rem)] text-gray-950 dark:bg-gray-950 dark:text-gray-100">
      <div className="mx-auto max-w-[720px]">
        <header className="relative z-10 flex items-center justify-between gap-3 py-4 sm:py-6">
          <SiteBrand href={form?.logged_in ? "/app" : "/"} subtitle="" nameClassName="text-lg" />
          <UILanguageSelector compact />
        </header>
        <article className="soft-card overflow-hidden p-5 [overflow-wrap:anywhere] sm:p-8">
          {form ? <FormContent form={form} setForm={setForm} labels={labels} /> :
            <div className="flex min-h-60 flex-col items-center justify-center gap-5 text-center" role="status">
              {error ? <>
                <h1 className="text-lg font-semibold">{labels[error]}</h1>
              {error === "unavailable" ? <Link className={secondary} href="/">{t("common.backHome")}</Link> :
                  <button type="button" className={secondary} onClick={() => setAttempt(n => n + 1)}><RotateCw size={16} />{t("common.retry")}</button>}
              </> : <><LoaderCircle size={24} className="animate-spin text-primary" />{t("common.loading")}</>}
            </div>}
        </article>
      </div>
    </main>
  );
}

function FormContent({ form, setForm, labels }: { form: PublicForm; setForm: (data: PublicForm) => void; labels: FormLabels }) {
  const { locale, t, formatNumber } = useI18n();
  const { design, availability, receipt } = form;
  const blocks = design.blocks || [];
  const rules = design.rules;
  const active = !receipt && availability === "open";
  const needsLogin = active && rules.access === "login" && !form.logged_in;
  const needsCaptcha = active && !needsLogin && !form.logged_in && rules.captcha !== false;
  const [login, setLogin] = useState(false);
  const [answers, setAnswers] = useState(() => initialAnswers(blocks));
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(false);
  const [challenge, setChallenge] = useState<{ id: string; image_svg: string }>();
  const [captcha, setCaptcha] = useState("");
  const [captchaFailed, setCaptchaFailed] = useState(false);
  const [refresh, setRefresh] = useState(0);
  const idempotency = useRef("");
  const locked = useRef(false);
  const colors = buttonColors(design.accent_color);
  const successLink = safeFormLink(design.success_url);
  const time = (date: string) => new Date(date).toLocaleString(locale, { dateStyle: "medium", timeStyle: "short" });
  const toTop = () => window.scrollTo({ top: 0 });

  useEffect(() => {
    if (!needsCaptcha) return;
    let live = true;
    setCaptcha("");
    setChallenge(undefined);
    setCaptchaFailed(false);
    api<{ id: string; image_svg: string }>("/api/auth/captcha", { cache: "no-store" })
      .then(data => { if (live) setChallenge(data); })
      .catch(() => { if (live) setCaptchaFailed(true); });
    return () => { live = false; };
  }, [needsCaptcha, refresh]);

  const reload = useCallback(async () => {
    const latest = await getForm(form.code);
    if (latest.version !== form.version) {
      setAnswers(prev => initialAnswers(latest.design.blocks || [], form.design.blocks, prev));
      setErrors({});
      idempotency.current = "";
      setNotice(labels.changed);
      toTop();
    }
    setForm(latest);
  }, [form.code, form.version, form.design.blocks, setForm, labels.changed]);

  useEffect(() => {
    if (availability !== "upcoming" || !rules.starts_at || receipt) return;
    const delay = Math.min(86_400_000, Math.max(1000, Date.parse(rules.starts_at) - Date.now() + 500));
    const timer = window.setTimeout(() => reload().catch(() => setNotice(labels.retry)), delay);
    return () => clearTimeout(timer);
  }, [availability, rules?.starts_at, receipt, reload, labels.retry]);

  function showErrors(next: Record<string, string>) {
    setErrors(next);
    const first = Object.keys(next)[0];
    requestAnimationFrame(() => {
      const row = document.getElementById("field-" + first);
      row?.scrollIntoView({ block: "center" });
      row?.querySelector<HTMLElement>("input, textarea, select")?.focus({ preventScroll: true });
    });
  }

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (!active || needsLogin || locked.current) return;
    setNotice("");
    const next: Record<string, string> = {};
    for (const block of blocks.filter(isField)) {
      const error = answerError(block, answers[block.id], labels);
      if (error) next[block.id] = error;
    }
    if (needsCaptcha && (!challenge || !captcha.trim())) next["$captcha"] = t("login.enterCaptcha");
    if (Object.keys(next).length) return showErrors(next);
    setErrors({});
    locked.current = true;
    setBusy(true);
    try {
      // A lost response can be retried with the same key. Editing an answer
      // starts a new request; refreshing just the captcha never changes the key.
      idempotency.current ||= newRequestKey();
      const result = await submitForm(form, answers, idempotency.current, needsCaptcha && challenge ? { id: challenge.id, code: captcha.trim() } : undefined);
      setForm({ ...form, receipt: result });
      setAnswers({});
      setCaptcha("");
      toTop();
    } catch (error) {
      const failure = error instanceof FormRequestError ? error : new FormRequestError("retry");
      if (needsCaptcha && failure.reason !== "retry") setRefresh(n => n + 1);
      switch (failure.reason) {
        case "login_required":
          setForm({ ...form, logged_in: false });
          setLogin(true);
          break;
        case "version_changed": case "full": case "paused": case "upcoming": case "ended": case "archived":
          await reload().catch(() => setNotice(labels.retry));
          toTop();
          break;
        case "duplicate":
          setNotice(labels.duplicate);
          if (form.logged_in) await reload().catch(() => {});
          break;
        case "captcha_invalid": showErrors({ "$captcha": labels.captcha }); break;
        case "field_invalid":
          if (failure.field) showErrors({ [failure.field]: labels.invalid });
          else setNotice(labels.invalid);
          break;
        case "idempotency_conflict": case "invalid": setNotice(labels.invalid); break;
        case "rate": case "unavailable": setNotice(labels[failure.reason]); break;
        default: setNotice(labels.retry);
      }
    } finally {
      locked.current = false;
      setBusy(false);
    }
  }

  return (
    <div className="space-y-6" style={{ "--form-accent": colors.backgroundColor } as CSSProperties}>
      {!receipt && blocks[0]?.type === "carousel" &&
        <FormCarousel key={form.version} block={blocks[0]} labels={labels} />}
      <div className="space-y-3">
        <h1 className="text-2xl font-bold leading-tight tracking-tight sm:text-3xl">{design.title}</h1>
        {design.event_info && <p className="flex items-start gap-2 whitespace-pre-line text-sm font-medium"><CalendarClock size={17} className="mt-0.5 shrink-0" />{design.event_info}</p>}
        {!receipt && design.description && <p className="whitespace-pre-line text-sm leading-6 text-gray-700 dark:text-gray-300">{design.description}</p>}
        {!receipt && (rules?.starts_at || rules?.ends_at || (rules?.show_remaining && form.remaining != null)) &&
          <div className={"flex flex-wrap gap-x-5 gap-y-2 " + muted}>
            {rules.starts_at && <span className="flex items-center gap-2"><Clock size={15} />{labels.starts} · {time(rules.starts_at)}</span>}
            {rules.ends_at && <span className="flex items-center gap-2"><Clock size={15} />{labels.ends} · {time(rules.ends_at)}</span>}
            {rules.show_remaining && form.remaining != null && <span className="flex items-center gap-2"><Users size={15} />{labels.remaining} · {formatNumber(form.remaining)}</span>}
          </div>}
      </div>
      {receipt ? (
        <div className="space-y-5 border-t border-gray-100 pt-6 text-center dark:border-white/10" role="status">
          <div className="mx-auto grid size-14 place-items-center rounded-full" style={colors}><Check size={28} /></div>
          <h2 className="text-xl font-semibold">{labels.success}</h2>
          {design.success_message && <p className="whitespace-pre-line text-sm leading-6">{design.success_message}</p>}
          <dl className="space-y-2 rounded-2xl bg-gray-50 p-4 text-sm dark:bg-gray-950/60">
            <div className="flex flex-wrap justify-between gap-2"><dt className={muted}>{labels.receipt}</dt><dd className="select-all font-mono">{receipt.receipt_no}</dd></div>
            <div className="flex flex-wrap justify-between gap-2"><dt className={muted}>{labels.submitted}</dt><dd>{time(receipt.created_at)}</dd></div>
          </dl>
          {successLink && <a href={successLink} target="_blank" rel="noopener noreferrer" className={primary} style={colors}>{design.success_label || labels.details}<ArrowRight size={18} /></a>}
          <a className={secondary} href={form.logged_in ? "/app" : "/"}>{form.logged_in ? labels.home : t("common.backHome")}</a>
        </div>
      ) : availability !== "open" ? (
        <div role="status" className="space-y-4 rounded-2xl bg-gray-50 px-4 py-8 text-center dark:bg-gray-800">
          <h2 className="text-lg font-semibold">{availability === "draft" ? labels.unavailable : labels[availability]}</h2>
          {notice && <p className={muted}>{notice}</p>}
          {["upcoming", "full", "paused"].includes(availability) &&
            <button type="button" className={secondary} onClick={() => reload().catch(() => setNotice(labels.retry))}><RotateCw size={15} />{t("login.refresh")}</button>}
        </div>
      ) : (
        <form noValidate onSubmit={submit} className="border-t border-gray-100 pt-6 dark:border-white/10">
          {notice === labels.changed && <p role="alert" className="mb-5 rounded-xl bg-amber-50 p-3 text-sm text-amber-900">{notice}</p>}
          <fieldset disabled={busy} className="min-w-0 space-y-6">
            {blocks.map((block, index) => {
              if (block.type === "carousel") return index === 0 ? null : <FormCarousel key={form.version + "-" + block.id} block={block} labels={labels} />;
              if (block.type === "description") return <p key={block.id} className="whitespace-pre-line text-sm leading-6">{block.label}</p>;
              if (block.type === "heading") return <h2 key={block.id} className="border-l-4 pl-3 text-lg font-semibold" style={{ borderColor: colors.backgroundColor }}>{block.label}</h2>;
              if (needsLogin) return null;
              return (
                <div key={block.id} id={"field-" + block.id}>
                  <FormField block={block} labels={labels} value={answers[block.id]} error={errors[block.id]} onChange={value => {
                    idempotency.current = "";
                    setAnswers(prev => ({ ...prev, [block.id]: value }));
                    setErrors(prev => ({ ...prev, [block.id]: "" }));
                  }} />
                </div>
              );
            })}
            {needsCaptcha && <div id="field-$captcha" className="space-y-2">
              <label htmlFor="form-captcha" className="font-medium">{t("login.captcha")}<span className="ml-1 text-red-600 dark:text-red-400">*</span></label>
              <div className="flex flex-wrap items-center gap-2">
                <input id="form-captcha" autoComplete="off" className={fieldStyle + "min-w-[100px] flex-1 border-gray-200 dark:border-white/15"}
                  value={captcha} onChange={event => { setCaptcha(event.target.value); setErrors(prev => ({ ...prev, "$captcha": "" })); }} />
                <button type="button" className={secondary} aria-label={t("login.refresh")} onClick={() => setRefresh(n => n + 1)}>
                  {challenge &&
                    // eslint-disable-next-line @next/next/no-img-element
                    <img alt={t("login.captcha")} className="h-10 w-[120px] rounded bg-white" src={"data:image/svg+xml;charset=utf-8," + encodeURIComponent(challenge.image_svg)} />}
                  <RotateCw size={15} />
                </button>
              </div>
              {(captchaFailed || errors.$captcha) && <p role="alert" className="text-sm text-red-700 dark:text-red-300">{captchaFailed ? t("login.captchaLoadFailed") : errors.$captcha}</p>}
            </div>}
            {notice && notice !== labels.changed && <p role="alert" className="text-sm text-red-700 dark:text-red-300">{notice}</p>}
            {needsLogin ?
              <button type="button" className={primary} style={colors} onClick={() => setLogin(true)}><LogIn size={18} />{labels.login}</button> :
              <button type="submit" className={primary} style={colors} disabled={busy || (needsCaptcha && !challenge)}>
                {busy && <LoaderCircle size={18} className="animate-spin" />}{design.submit_label || labels.submit}
              </button>}
          </fieldset>
        </form>
      )}
      {login && <LoginModal open onClose={() => setLogin(false)} returnTo={window.location.pathname + window.location.search} />}
    </div>
  );
}
