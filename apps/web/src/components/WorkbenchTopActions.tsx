"use client";

import { NotificationBell } from "./NotificationBell";
import { UILanguageSelector } from "./UILanguageSelector";
import { WorkbenchUserMenu } from "./WorkbenchUserMenu";

export function WorkbenchTopActions({ onRecharge }: { onRecharge?: () => void }) {
  return (
    <div className="relative z-40 flex shrink-0 items-center gap-2">
      <NotificationBell />
      <UILanguageSelector compact />
      <WorkbenchUserMenu onRecharge={onRecharge} />
    </div>
  );
}
