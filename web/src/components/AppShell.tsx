"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useEffect, type ReactNode } from "react";

import { useAuth } from "@/lib/auth/AuthProvider";

import { Disclaimer } from "./Disclaimer";

/** ログインが必要な画面の枠。未ログインならログイン画面へ移る */
export function AppShell({ title, back, children }: { title: string; back?: string; children: ReactNode }) {
  const { mode, token, userLabel, lastLogout, restoring, logout } = useAuth();
  const router = useRouter();
  useEffect(() => {
    if (token || restoring) return;
    // Cognito のときは、ログアウト・退会で Cognito のログアウト画面を経由してトップに戻る
    if (mode === "cognito" && (lastLogout === "user" || lastLogout === "deleted")) return;
    router.replace(lastLogout === "deleted" ? "/?deleted=1" : "/login");
  }, [mode, token, lastLogout, restoring, router]);
  if (!token) return restoring ? <p className="main">ログインしています…</p> : null;
  return (
    <>
      <header className="header">
        {back ? (
          <Link href={back} className="back" aria-label="戻る">
            ←
          </Link>
        ) : (
          <Link href="/app" className="brand">
            saigai-timeline
          </Link>
        )}
        <h1>{title}</h1>
        <nav aria-label="アカウント" className="header-nav">
          <Link href="/app/family">家族</Link>
          <Link href="/app/settings/notifications">通知</Link>
          <Link href="/app/settings/account">アカウント</Link>
          <button type="button" className="link" onClick={() => logout()}>
            ログアウト{userLabel ? `（${userLabel}）` : ""}
          </button>
        </nav>
      </header>
      <main className="main">{children}</main>
      <footer className="footer">
        <Disclaimer />
        <p>
          出典: 気象庁 / 地図: 国土地理院 · <Link href="/disclaimer">免責・出典</Link> · <Link href="/terms">利用規約</Link> ·{" "}
          <Link href="/privacy">プライバシーポリシー</Link>
        </p>
      </footer>
    </>
  );
}
