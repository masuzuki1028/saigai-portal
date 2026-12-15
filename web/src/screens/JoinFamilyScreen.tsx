"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";

import { AppShell } from "@/components/AppShell";
import { errorMessage } from "@/lib/api/client";
import { useAuth } from "@/lib/auth/AuthProvider";
import { clearPendingInvite, pendingInvite } from "@/lib/family/pendingInvite";

/** 招待を受け入れて家族に参加する（docs/03 P-08）。招待リンク（/invite）からログインを経て来る */
export function JoinFamilyScreen() {
  const { api } = useAuth();
  const router = useRouter();
  const [token] = useState(pendingInvite);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const join = async () => {
    if (!token) return;
    setBusy(true);
    const { error, response } = await api.POST("/invites/accept", { body: { token } });
    setBusy(false);
    // 使えない招待・すでに家族に入っているときは、トークンを持ち続けない
    if (!error || response.status === 410 || response.status === 409 || response.status === 400) clearPendingInvite();
    if (error) return setError(errorMessage(error));
    router.replace("/app/family");
  };

  const cancel = () => {
    clearPendingInvite();
    router.replace("/app");
  };

  return (
    <AppShell title="家族に参加" back="/app">
      {!token ? (
        <>
          <p className="error" role="alert">
            招待が見つかりません。届いた招待リンクをもう一度開いてください。
          </p>
          <p>
            <Link href="/app/family">家族の画面へ</Link>
          </p>
        </>
      ) : (
        <section className="form" aria-labelledby="join-heading">
          <h2 id="join-heading">家族のグループに参加しますか？</h2>
          <ul>
            <li>家族が登録した地点を、ホームとタイムラインで一緒に見られます</li>
            <li>メールの通知をオンにしていれば、家族の地点の警報・地震の通知も届きます</li>
            <li>家族のメンバーには、アカウントで設定した「家族に見せる名前」だけが表示されます（メールアドレスは見えません）</li>
          </ul>
          {error && (
            <p role="alert" className="error">
              {error}
            </p>
          )}
          <button type="button" onClick={join} disabled={busy || !!error}>
            {busy ? "参加しています…" : "参加する"}
          </button>
          <button type="button" className="secondary" onClick={cancel}>
            参加しない
          </button>
        </section>
      )}
    </AppShell>
  );
}
