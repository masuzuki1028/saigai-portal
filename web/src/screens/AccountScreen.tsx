"use client";

import { useEffect, useState, type FormEvent } from "react";

import { AppShell } from "@/components/AppShell";
import { errorMessage } from "@/lib/api/client";
import { useAuth } from "@/lib/auth/AuthProvider";

/**
 * アカウント設定（docs/03 C-07）。家族に見せる名前（docs/12 7章 C-05）と退会（全データの削除）。
 * メールアドレスの変更・MFA・パスキー・ログイン履歴は、あとで追加する。退会すると Cognito のユーザーも削除する。
 */
export function AccountScreen() {
  const { api, logout } = useAuth();
  const [confirm, setConfirm] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (confirm !== "削除") return setError("確認のため「削除」と入力してください");
    setBusy(true);
    const { error } = await api.POST("/me/delete", { body: { confirm: "delete" } });
    setBusy(false);
    if (error) return setError(errorMessage(error));
    logout("deleted"); // AppShell がトップ（/?deleted=1）に移す
  };

  return (
    <AppShell title="アカウント" back="/app">
      <DisplayNameSection />
      <section aria-labelledby="delete-heading" className="form">
        <h2 id="delete-heading">退会</h2>
        <p>
          登録した地点・タイムライン・通知の設定をすべて削除します。家族の管理者のときは、一番前から参加しているメンバーに管理者を引き継ぎます（ほかにメンバーがいなければ家族と家族の地点も削除します）。<strong>元に戻すことはできません。</strong>
        </p>
        <form onSubmit={submit} className="form" noValidate>
          {error && (
            <p role="alert" className="error">
              {error}
            </p>
          )}
          <label>
            確認のため「削除」と入力してください
            <input value={confirm} onChange={(e) => setConfirm(e.target.value)} autoComplete="off" />
          </label>
          <button type="submit" className="danger" disabled={busy}>
            {busy ? "削除しています…" : "退会してデータを削除する"}
          </button>
        </form>
      </section>
    </AppShell>
  );
}

const NAME_MAX = 20;

/** 家族のメンバーに見せる名前（docs/12 3章）。メールアドレスは家族にも見せないため、名前は利用者が自分で決める */
function DisplayNameSection() {
  const { api, token } = useAuth();
  const [name, setName] = useState("");
  const [message, setMessage] = useState<{ ok: boolean; text: string } | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (token) void api.GET("/me").then(({ data }) => setName(data?.displayName ?? ""));
  }, [api, token]);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    const n = name.trim();
    if (n.length > NAME_MAX) return setMessage({ ok: false, text: `名前は${NAME_MAX}文字以内で入力してください` });
    setBusy(true);
    const { data, error } = await api.PUT("/me", { body: { displayName: n } });
    setBusy(false);
    if (error || !data) return setMessage({ ok: false, text: errorMessage(error) });
    setName(data.displayName ?? "");
    setMessage({ ok: true, text: n ? "家族に見せる名前を保存しました" : "家族に見せる名前を消しました" });
  };

  return (
    <section aria-labelledby="name-heading" className="form">
      <h2 id="name-heading">家族に見せる名前</h2>
      <form onSubmit={submit} className="form" noValidate>
        {message && (
          <p role={message.ok ? "status" : "alert"} className={message.ok ? "success" : "error"}>
            {message.text}
          </p>
        )}
        <label>
          名前（任意・{NAME_MAX}文字まで）
          <input value={name} maxLength={NAME_MAX} onChange={(e) => setName(e.target.value)} placeholder="例: たろう、母" autoComplete="nickname" />
          <span className="muted">家族のメンバーの一覧に表示されます。設定しないと「メンバー1」のように表示されます。</span>
        </label>
        <button type="submit" disabled={busy}>
          {busy ? "保存しています…" : "保存"}
        </button>
      </form>
    </section>
  );
}
