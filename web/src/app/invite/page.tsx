import type { Metadata } from "next";

import { InviteScreen } from "@/screens/InviteScreen";

// 招待リンクのページを検索に出さず、リファラーも送らない（トークンはフラグメントにあるが念のため）
export const metadata: Metadata = { title: "家族への招待 | saigai-timeline", robots: { index: false }, referrer: "no-referrer" };

export default function Page() {
  return <InviteScreen />;
}
