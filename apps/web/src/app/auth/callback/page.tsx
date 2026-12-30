"use client";

import { useEffect, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import { api } from "@/lib/api";
import { useAuthStore } from "@/store/auth";
import type { User } from "@starai/shared-types";
import { useI18n } from "@/i18n/I18nProvider";
import { consumeOAuthForm } from "@/lib/form-login";
import { formLabels } from "@/components/forms/labels";

export default function OAuthCallbackPage() {
  const router = useRouter();
  const { setAuth } = useAuthStore();
  const { ts, locale } = useI18n();
  const [error, setError] = useState("");
  const destination = useRef<string | null>(null);

  useEffect(() => {
    destination.current ??= consumeOAuthForm();
    const hash = new URLSearchParams(window.location.hash.replace(/^#/, ""));
    const errMsg = hash.get("error");
    const session = hash.get("session");
    if (errMsg) {
      setError(errMsg);
      return;
    }
    if (!session) {
      setError(ts("缺少登录凭证，请重新登录"));
      return;
    }
    let active = true;
    api<User>("/api/me")
      .then((user) => {
        if (!active) return;
        setAuth("", user);
        router.replace(destination.current || "/app");
      })
      .catch((e) => {
        if (!active) return;
        try { localStorage.removeItem("starai_session"); } catch { /* storage disabled */ }
        setError(e instanceof Error ? e.message : ts("登录失败，请重试"));
      });
    return () => { active = false; };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  return (
    <div className="min-h-screen flex items-center justify-center bg-gray-50 p-6">
      <div className="bg-white rounded-3xl border border-gray-100 shadow-sm p-10 w-full max-w-sm text-center">
        {error ? (
          <>
            <div className="text-4xl mb-4">⚠️</div>
            <div className="text-base font-semibold text-gray-900">{ts("登录失败")}</div>
            <div className="text-sm text-gray-500 mt-2 break-all">{error}</div>
            <button
              onClick={() => router.replace(destination.current || "/")}
              className="mt-6 w-full py-3 rounded-xl bg-primary text-dark font-semibold hover:bg-primary/90 transition"
            >
              {destination.current ? formLabels(locale).back : ts("返回首页重新登录")}
            </button>
          </>
        ) : (
          <>
            <div className="w-10 h-10 mx-auto rounded-full border-2 border-gray-200 border-t-gray-900 animate-spin" />
            <div className="text-sm text-gray-500 mt-5">{ts("正在完成登录，请稍候...")}</div>
          </>
        )}
      </div>
    </div>
  );
}
