"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useEffect, useState } from "react";

import { useAuth } from "@/lib/auth/AuthProvider";
import { JOIN_PATH, savePendingInvite } from "@/lib/family/pendingInvite";

/**
 * 招待リンクを開いた画面（/invite#<token>。docs/03 P-08、docs/12 4.3）。ログインしなくても開ける。
 * フラグメントのトークンを sessionStorage に移して URL から消し、ログインのあとで参加を確かめる画面に進む。
 */
export function InviteScreen() {
  const { mode, token, login } = useAuth();
  const router = useRouter();
  const [state, setState] = useState<"reading" | "ok" | "invalid">("reading");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    const t = window.location.hash.slice(1);
    // トークンを画面の URL（履歴・ブックマーク・共有）に残さない
    if (t) window.history.replaceState(null, "", window.location.pathname);
    setState(savePendingInvite(t) ? "ok" : "invalid");
  }, []);

  useEffect(() => {
    if (state === "ok" && token) router.replace(JOIN_PATH);
  }, [state, token, router]);

  return (
    <main className="main narrow">
      <h1>家族への招待</h1>
      {state === "invalid" && (
        <p role="alert" className="error">
          招待リンクが正しくありません。届いたリンクをそのまま開いてください。
        </p>
      )}
      {state === "ok" && !token && (
        <>
          <p>家族のグループに招待されています。参加すると、家族が登録した地点（実家・学校など）を一緒に見守れます。</p>
          <p className="muted">ログイン（はじめての方は新規登録）のあとで、参加するかを確かめます。</p>
          {mode === "cognito" ? (
            <button
              type="button"
              disabled={busy}
              onClick={() => {
                setBusy(true);
                void login(JOIN_PATH);
              }}
            >
              {busy ? "ログイン画面に移動しています…" : "ログイン・新規登録して参加する"}
            </button>
          ) : (
            <Link href="/login" className="button">
              ログインして参加する
            </Link>
          )}
        </>
      )}
      <p>
        <Link href="/">トップに戻る</Link>
      </p>
    </main>
  );
}
