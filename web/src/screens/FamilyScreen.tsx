"use client";

import Link from "next/link";
import { useCallback, useEffect, useState, type FormEvent } from "react";

import { AppShell } from "@/components/AppShell";
import { errorMessage, type Family, type FamilyMember } from "@/lib/api/client";
import { useAuth } from "@/lib/auth/AuthProvider";
import { inviteUrl } from "@/lib/family/pendingInvite";

const NAME_MAX = 20;

/** メンバーの表示名。名前を設定していない人は「メンバー1」のように番号で呼ぶ（メールアドレスは見せない。docs/12 3章） */
export function memberLabels(members: FamilyMember[]): Map<string, string> {
  let n = 0;
  return new Map(members.map((m) => [m.memberId, m.displayName ?? `メンバー${++n}`]));
}

function formatDateTime(iso: string): string {
  return new Date(iso).toLocaleString("ja-JP", { month: "numeric", day: "numeric", hour: "2-digit", minute: "2-digit" });
}

/** 家族グループ（docs/03 C-06、docs/12 7章） */
export function FamilyScreen() {
  const { api, token } = useAuth();
  const [family, setFamily] = useState<Family | null | undefined>(undefined);
  const [hasName, setHasName] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  const load = useCallback(async () => {
    const [f, me] = await Promise.all([api.GET("/family"), api.GET("/me")]);
    if (me.data) setHasName(!!me.data.displayName);
    if (f.response?.status === 404) return setFamily(null);
    if (f.error || !f.data) return setError(errorMessage(f.error));
    setFamily(f.data);
  }, [api]);

  useEffect(() => {
    if (token) void load();
  }, [load, token]);

  const done = (msg: string | null, f: Family | null) => {
    setError(null);
    setNotice(msg);
    setFamily(f);
  };

  return (
    <AppShell title="家族" back="/app">
      {error && (
        <p role="alert" className="error">
          {error}
        </p>
      )}
      {notice && (
        <p role="status" className="success">
          {notice}
        </p>
      )}
      {family === undefined ? (
        <p className="muted">読み込んでいます…</p>
      ) : family === null ? (
        <CreateFamily onCreated={(f) => done("家族を作りました。招待リンクを作って家族に送りましょう", f)} onError={setError} />
      ) : (
        <>
          <FamilyOverview family={family} hasName={hasName} onChange={(f) => done(null, f)} onError={setError} />
          {family.role === "owner" ? (
            <>
              <InviteSection family={family} onError={setError} />
              <DeleteFamily onDeleted={() => done("家族を削除しました", null)} onError={setError} />
            </>
          ) : (
            <LeaveFamily onLeft={() => done("家族から抜けました", null)} onError={setError} />
          )}
        </>
      )}
    </AppShell>
  );
}

type Callbacks = { onError: (msg: string) => void };

function CreateFamily({ onCreated, onError }: Callbacks & { onCreated: (f: Family) => void }) {
  const { api } = useAuth();
  const [name, setName] = useState("");
  const [busy, setBusy] = useState(false);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    const n = name.trim();
    if (!n || n.length > NAME_MAX) return onError(`家族の名前は1〜${NAME_MAX}文字で入力してください`);
    setBusy(true);
    const { data, error } = await api.POST("/family", { body: { name: n } });
    setBusy(false);
    if (error || !data) return onError(errorMessage(error));
    onCreated(data);
  };

  return (
    <section aria-labelledby="create-heading" className="form">
      <h2 id="create-heading">家族で地点を見守る</h2>
      <p>家族のグループを作ると、実家や子どもの学校などの地点を家族で一緒に見られます。警報や地震の通知も、メールの通知をオンにしている家族全員に届きます。</p>
      <p className="muted">招待リンクを受け取った方は、そのリンクを開いてください。参加できるのは1つの家族だけです。</p>
      <form onSubmit={submit} className="form" noValidate>
        <label>
          家族の名前
          <input value={name} maxLength={NAME_MAX} onChange={(e) => setName(e.target.value)} placeholder="例: 山田家" />
        </label>
        <button type="submit" disabled={busy}>
          {busy ? "作っています…" : "家族を作る"}
        </button>
      </form>
    </section>
  );
}

function FamilyOverview({ family, hasName, onChange, onError }: Callbacks & { family: Family; hasName: boolean; onChange: (f: Family) => void }) {
  const { api } = useAuth();
  const [editing, setEditing] = useState(false);
  const [name, setName] = useState(family.name);
  const labels = memberLabels(family.members);
  const owner = family.role === "owner";

  const rename = async (e: FormEvent) => {
    e.preventDefault();
    const n = name.trim();
    if (!n || n.length > NAME_MAX) return onError(`家族の名前は1〜${NAME_MAX}文字で入力してください`);
    const { data, error } = await api.PATCH("/family", { body: { name: n } });
    if (error || !data) return onError(errorMessage(error));
    setEditing(false);
    onChange(data);
  };

  const remove = async (m: FamilyMember) => {
    if (!window.confirm(`${labels.get(m.memberId)} さんを家族から外しますか？家族の地点が見られなくなります`)) return;
    const { error } = await api.DELETE("/family/members/{memberId}", { params: { path: { memberId: m.memberId } } });
    if (error) return onError(errorMessage(error));
    onChange({ ...family, members: family.members.filter((x) => x.memberId !== m.memberId) });
  };

  return (
    <section aria-labelledby="family-heading" className="form">
      {editing ? (
        <form onSubmit={rename} className="inline" noValidate>
          <label className="grow">
            家族の名前
            <input value={name} maxLength={NAME_MAX} onChange={(e) => setName(e.target.value)} />
          </label>
          <button type="submit">保存</button>
          <button type="button" className="secondary" onClick={() => setEditing(false)}>
            やめる
          </button>
        </form>
      ) : (
        <div className="toolbar">
          <h2 id="family-heading">{family.name}</h2>
          {owner && (
            <button type="button" className="link" onClick={() => setEditing(true)}>
              名前を変える
            </button>
          )}
        </div>
      )}
      <p className="muted">
        メンバー {family.members.length}/{family.memberLimit}人・家族の地点 {family.locationCount}/{family.locationLimit}件（
        <Link href="/app">ホームで見る</Link>）
      </p>
      {!hasName && (
        <p className="notice">
          家族には、あなたは番号（「メンバー1」など）で表示されます。<Link href="/app/settings/account">家族に見せる名前を設定する</Link>
        </p>
      )}
      <ul className="members" aria-label="メンバー">
        {family.members.map((m) => (
          <li key={m.memberId}>
            <span>
              {labels.get(m.memberId)}
              {m.isMe && "（あなた）"}
            </span>
            <span className="muted">{m.role === "owner" ? "管理者" : "メンバー"}</span>
            {owner && !m.isMe && (
              <button type="button" className="link" onClick={() => remove(m)} aria-label={`${labels.get(m.memberId)} さんを外す`}>
                外す
              </button>
            )}
          </li>
        ))}
      </ul>
    </section>
  );
}

function InviteSection({ family, onError }: Callbacks & { family: Family }) {
  const { api } = useAuth();
  const [invite, setInvite] = useState<{ url: string; expiresAt: string } | null>(null);
  const [copied, setCopied] = useState(false);
  const [busy, setBusy] = useState(false);
  const full = family.members.length >= family.memberLimit;

  const create = async () => {
    setBusy(true);
    setCopied(false);
    const { data, error } = await api.POST("/family/invites");
    setBusy(false);
    if (error || !data) return onError(errorMessage(error));
    setInvite({ url: inviteUrl(data.token), expiresAt: data.expiresAt });
  };

  const copy = async () => {
    if (!invite) return;
    try {
      await navigator.clipboard.writeText(invite.url);
      setCopied(true);
    } catch {
      onError("コピーできませんでした。リンクを選んでコピーしてください");
    }
  };

  const share = async () => {
    if (!invite) return;
    try {
      await navigator.share({ title: "家族への招待", text: `「${family.name}」への招待です`, url: invite.url });
    } catch {
      /* 共有をやめたときも何もしない */
    }
  };

  return (
    <section aria-labelledby="invite-heading" className="form">
      <h2 id="invite-heading">家族を招待する</h2>
      <p className="muted">招待リンクは1つにつき1人だけが参加でき、72時間で使えなくなります。家族が2人なら2つ作ってください。</p>
      {full ? (
        <p>メンバーが上限（{family.memberLimit}人）に達しています。</p>
      ) : (
        <button type="button" onClick={create} disabled={busy}>
          {busy ? "作っています…" : invite ? "新しい招待リンクを作る" : "招待リンクを作る"}
        </button>
      )}
      {invite && (
        <div className="form">
          <label>
            招待リンク（{formatDateTime(invite.expiresAt)} まで）
            <input value={invite.url} readOnly onFocus={(e) => e.currentTarget.select()} />
          </label>
          <div className="inline">
            <button type="button" className="secondary" onClick={copy}>
              コピー
            </button>
            {typeof navigator !== "undefined" && "share" in navigator && (
              <button type="button" className="secondary" onClick={share}>
                共有
              </button>
            )}
          </div>
          {copied && (
            <p role="status" className="success">
              コピーしました。LINE やメールで家族に送ってください
            </p>
          )}
          <p className="muted">このリンクはこの画面でしか表示されません。届いた人以外に見せないでください。</p>
        </div>
      )}
    </section>
  );
}

function LeaveFamily({ onLeft, onError }: Callbacks & { onLeft: () => void }) {
  const { api } = useAuth();
  const leave = async () => {
    if (!window.confirm("家族から抜けますか？家族の地点が見られなくなります。あなたが登録した家族の地点は家族に残ります")) return;
    const { error } = await api.POST("/family/leave");
    if (error) return onError(errorMessage(error));
    onLeft();
  };
  return (
    <section aria-labelledby="leave-heading">
      <h2 id="leave-heading">家族から抜ける</h2>
      <button type="button" className="danger" onClick={leave}>
        家族から抜ける
      </button>
    </section>
  );
}

function DeleteFamily({ onDeleted, onError }: Callbacks & { onDeleted: () => void }) {
  const { api } = useAuth();
  const [confirm, setConfirm] = useState("");
  const [busy, setBusy] = useState(false);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (confirm !== "削除") return onError("確認のため「削除」と入力してください");
    setBusy(true);
    const { error } = await api.POST("/family/delete", { body: { confirm: "delete" } });
    setBusy(false);
    if (error) return onError(errorMessage(error));
    onDeleted();
  };

  return (
    <section aria-labelledby="delete-family-heading" className="form">
      <h2 id="delete-family-heading">家族を削除する</h2>
      <p>
        家族の地点とそのタイムラインもすべて削除し、メンバー全員が家族から外れます。<strong>元に戻すことはできません。</strong>
      </p>
      <form onSubmit={submit} className="form" noValidate>
        <label>
          確認のため「削除」と入力してください
          <input value={confirm} onChange={(e) => setConfirm(e.target.value)} autoComplete="off" />
        </label>
        <button type="submit" className="danger" disabled={busy}>
          {busy ? "削除しています…" : "家族を削除する"}
        </button>
      </form>
    </section>
  );
}
