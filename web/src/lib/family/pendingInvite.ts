/**
 * 招待リンク（/invite#<token>）のトークンを、ログインの往復の間だけ sessionStorage に置く（docs/12 4.3・7章）。
 * トークンは URL のフラグメントに置くため、サーバー・CloudFront のログ・リファラーに残らない。
 * ログインの戻り先（state）にも入れない。参加・取りやめ・形の誤りのときはすぐに消す。
 */
const KEY = "saigai.pendingInvite";

/** 招待のトークンの形（256 ビットの乱数を URL で使える base64 にした 43 文字） */
export const INVITE_TOKEN = /^[A-Za-z0-9_-]{43}$/;

/** 参加の確認をする画面 */
export const JOIN_PATH = "/app/family/join";

export function savePendingInvite(token: string): boolean {
  if (!INVITE_TOKEN.test(token)) return false;
  try {
    window.sessionStorage.setItem(KEY, token);
    return true;
  } catch {
    return false;
  }
}

export function pendingInvite(): string | null {
  try {
    const t = window.sessionStorage.getItem(KEY);
    return t && INVITE_TOKEN.test(t) ? t : null;
  } catch {
    return null;
  }
}

export function clearPendingInvite(): void {
  try {
    window.sessionStorage.removeItem(KEY);
  } catch {
    /* 保存できない環境では何もしない */
  }
}

/** 招待リンクの URL。トークンはフラグメントに置く */
export function inviteUrl(token: string, origin = window.location.origin): string {
  return `${origin}/invite#${token}`;
}
