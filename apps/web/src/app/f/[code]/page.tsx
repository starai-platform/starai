import type { Metadata } from "next";
import { PublicFormPage } from "@/components/forms/PublicFormPage";
import { getPublicSystemConfig } from "@/lib/public-config";
import { resolveWorkbenchTheme, workbenchThemeScript } from "@/lib/workbench-theme";

export const metadata: Metadata = {
  robots: { index: false, follow: false },
  referrer: "no-referrer",
};

export default async function FormPage({ params }: { params: Promise<{ code: string }> }) {
  const [{ code }, config] = await Promise.all([params, getPublicSystemConfig()]);
  const theme = resolveWorkbenchTheme(null, config.workbench_default_theme);
  return <>
    <script dangerouslySetInnerHTML={{ __html: workbenchThemeScript(theme) }} />
    <PublicFormPage key={code} code={code} theme={theme} />
  </>;
}
