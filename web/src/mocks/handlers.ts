import { http, HttpResponse } from "msw";

import type { ApiError, Family, Location, LocationInput, LocationUpdate } from "@/lib/api/client";
import { ADDRESS_SEARCH_URL } from "@/lib/geo/addressSearch";

import { db, newId } from "./db";
import { defaultSettings, EXPIRED_INVITE } from "./fixtures";

const api = (path: string) => `*/api${path}`;
const err = (status: number, code: string, message: string) => HttpResponse.json<ApiError>({ code, message }, { status });

function authed(request: Request) {
  return /^Bearer local-/.test(request.headers.get("Authorization") ?? "");
}

const LIMIT = 3;
const INVITE_TOKEN = /^[A-Za-z0-9_-]{43}$/;

const personalCount = () => [...db.locations.values()].filter((l) => l.owner !== "family").length;
const familyCount = () => [...db.locations.values()].filter((l) => l.owner === "family").length;

/** 本物の API と同じく、家族の地点を先に、各地点に削除できるか（canDelete）を付けて返す（docs/12 5章） */
function view(l: Location): Location {
  if (l.owner !== "family") return { ...l, owner: "personal", canDelete: true };
  return { ...l, canDelete: db.family?.role === "owner" || !db.familyOthers.has(l.id) };
}

/** 家族に入っていなければ見えない（家族の地点は 404） */
function visible(id: string): Location | undefined {
  const l = db.locations.get(id);
  return l && (l.owner !== "family" || db.family) ? l : undefined;
}

function familyBody(): Family | null {
  return db.family && { ...db.family, locationCount: familyCount() };
}

function dropFamily() {
  for (const [id, l] of db.locations) if (l.owner === "family") db.locations.delete(id);
  db.family = null;
  db.familyOthers.clear();
  db.invites.clear();
}

const notInFamily = () => err(404, "not_found", "見つかりません");
const ownerOnly = () => err(403, "forbidden", "この操作は家族の管理者だけができます");

/** 国土地理院の住所検索のモック（テストから外部サービスを呼ばない） */
const addresses = [
  { title: "新潟県長岡市城内町", lon: 138.851746, lat: 37.445873 },
  { title: "新潟県新潟市中央区西堀通", lon: 139.0364, lat: 37.9161 },
  { title: "東京都千代田区丸の内", lon: 139.7671, lat: 35.6812 },
];

/** 本物の API（api/openapi.yaml）と同じ形で応答するモック */
export const handlers = [
  // 発表区域の形（静的ファイル）。Vitest では public/ を配信しないため小さな形を返す。
  // ブラウザ（dev:mock・E2E）では本物の public/geo/warn/*.json をそのまま使う
  ...(typeof window !== "undefined" && "serviceWorker" in navigator
    ? []
    : [
        http.get("*/geo/warn/:pref", () =>
          HttpResponse.json({
            type: "FeatureCollection",
            features: [
              { type: "Feature", properties: { code: "1520200", name: "新潟県長岡市" }, geometry: { type: "MultiPolygon", coordinates: [[[[138.8, 37.4], [138.9, 37.4], [138.9, 37.5], [138.8, 37.4]]]] } },
              { type: "Feature", properties: { code: "1310100", name: "東京都千代田区" }, geometry: { type: "MultiPolygon", coordinates: [[[[139.7, 35.6], [139.8, 35.6], [139.8, 35.7], [139.7, 35.6]]]] } },
            ],
          }),
        ),
      ]),
  http.get(ADDRESS_SEARCH_URL, ({ request }) => {
    const q = new URL(request.url).searchParams.get("q") ?? "";
    const hits = addresses.filter((a) => q && a.title.includes(q.replace(/\s/g, "")));
    return HttpResponse.json(
      hits.map((a) => ({ type: "Feature", geometry: { type: "Point", coordinates: [a.lon, a.lat] }, properties: { addressCode: "", title: a.title } })),
    );
  }),

  http.get(api("/health"), () => HttpResponse.json({ status: "ok" })),

  http.get(api("/me"), ({ request }) => {
    if (!authed(request)) return err(401, "unauthorized", "ログインが必要です");
    return HttpResponse.json({
      userId: "01JMOCKUSER000000000000000",
      plan: "free",
      locationLimit: LIMIT,
      inFamily: !!db.family,
      ...(db.displayName ? { displayName: db.displayName } : {}),
    });
  }),

  http.put(api("/me"), async ({ request }) => {
    if (!authed(request)) return err(401, "unauthorized", "ログインが必要です");
    const body = (await request.json()) as { displayName?: string };
    const name = body.displayName?.trim() ?? "";
    if (name.length > 20) return err(400, "bad_request", "名前は20文字以内で入力してください");
    db.displayName = name || undefined;
    const me = db.family?.members.find((m) => m.isMe);
    if (me) me.displayName = db.displayName;
    return HttpResponse.json({ userId: "01JMOCKUSER000000000000000", plan: "free", locationLimit: LIMIT, inFamily: !!db.family, ...(db.displayName ? { displayName: db.displayName } : {}) });
  }),

  http.get(api("/me/notification-settings"), ({ request }) => {
    if (!authed(request)) return err(401, "unauthorized", "ログインが必要です");
    return HttpResponse.json({ emailEnabled: db.emailEnabled });
  }),

  http.put(api("/me/notification-settings"), async ({ request }) => {
    if (!authed(request)) return err(401, "unauthorized", "ログインが必要です");
    const body = (await request.json()) as { emailEnabled: boolean };
    db.emailEnabled = body.emailEnabled;
    return HttpResponse.json({ emailEnabled: db.emailEnabled });
  }),

  http.post(api("/me/notification-settings/test"), ({ request }) => {
    if (!authed(request)) return err(401, "unauthorized", "ログインが必要です");
    if (!db.emailEnabled) return err(409, "email_disabled", "メール通知がオフになっています");
    db.testNotifications += 1;
    return new HttpResponse(null, { status: 202 });
  }),

  http.post(api("/me/delete"), async ({ request }) => {
    if (!authed(request)) return err(401, "unauthorized", "ログインが必要です");
    const body = (await request.json()) as { confirm?: string };
    if (body.confirm !== "delete") return err(400, "bad_request", "入力が正しくありません");
    db.locations.clear();
    db.timelines.clear();
    dropFamily();
    db.deleted = true;
    return new HttpResponse(null, { status: 204 });
  }),

  http.get(api("/locations"), ({ request }) => {
    if (!authed(request)) return err(401, "unauthorized", "ログインが必要です");
    const all = [...db.locations.values()].filter((l) => l.owner !== "family" || db.family);
    const items = [...all.filter((l) => l.owner === "family"), ...all.filter((l) => l.owner !== "family")].map(view);
    return HttpResponse.json({ items });
  }),

  http.post(api("/locations"), async ({ request }) => {
    if (!authed(request)) return err(401, "unauthorized", "ログインが必要です");
    const body = (await request.json()) as LocationInput;
    const family = body.owner === "family";
    if (family && !db.family) return err(409, "not_in_family", "家族に入っていません");
    if (family && familyCount() >= db.family!.locationLimit) return err(409, "limit_exceeded", `家族の地点は ${db.family!.locationLimit} 件までです`);
    if (!family && personalCount() >= LIMIT) return err(409, "limit_exceeded", `登録できる地点は ${LIMIT} 件までです`);
    if (!body.name?.trim()) return err(400, "bad_request", "名前は1〜40文字で入力してください");
    const now = new Date().toISOString();
    const loc = {
      id: newId(),
      name: body.name.trim(),
      coord: body.coord,
      address: body.address,
      radiusM: body.radiusM,
      geohash6: "xn76ur",
      areaName: "長岡市",
      isCoastal: false,
      hazardSettings: body.hazardSettings ?? defaultSettings,
      currentLevels: [],
      owner: family ? ("family" as const) : ("personal" as const),
      version: 1,
      createdAt: now,
      updatedAt: now,
    };
    db.locations.set(loc.id, loc);
    db.timelines.set(loc.id, []);
    return HttpResponse.json(view(loc), { status: 201 });
  }),

  http.get(api("/locations/:id"), ({ request, params }) => {
    if (!authed(request)) return err(401, "unauthorized", "ログインが必要です");
    const loc = visible(String(params.id));
    return loc ? HttpResponse.json(view(loc)) : err(404, "not_found", "見つかりません");
  }),

  http.put(api("/locations/:id"), async ({ request, params }) => {
    if (!authed(request)) return err(401, "unauthorized", "ログインが必要です");
    const loc = visible(String(params.id));
    if (!loc) return err(404, "not_found", "見つかりません");
    const body = (await request.json()) as LocationUpdate;
    if (body.version !== loc.version) return err(409, "conflict", "ほかの画面で更新されています。読み込み直してください");
    const updated = {
      ...loc,
      name: body.name.trim(),
      coord: body.coord,
      address: body.address,
      radiusM: body.radiusM,
      hazardSettings: body.hazardSettings ?? loc.hazardSettings,
      version: loc.version + 1,
      updatedAt: new Date().toISOString(),
    };
    db.locations.set(loc.id, updated);
    return HttpResponse.json(view(updated));
  }),

  http.delete(api("/locations/:id"), ({ request, params }) => {
    if (!authed(request)) return err(401, "unauthorized", "ログインが必要です");
    const loc = visible(String(params.id));
    if (!loc) return err(404, "not_found", "見つかりません");
    if (!view(loc).canDelete) return err(403, "forbidden", "家族の地点は、管理者と登録した人だけが削除できます");
    db.locations.delete(loc.id);
    return new HttpResponse(null, { status: 204 });
  }),

  http.get(api("/locations/:id/timeline"), ({ request, params }) => {
    if (!authed(request)) return err(401, "unauthorized", "ログインが必要です");
    const id = String(params.id);
    if (!visible(id)) return err(404, "not_found", "見つかりません");
    return HttpResponse.json({ items: db.timelines.get(id) ?? [] });
  }),

  http.post(api("/locations/:id/move-to-family"), ({ request, params }) => {
    if (!authed(request)) return err(401, "unauthorized", "ログインが必要です");
    const loc = db.locations.get(String(params.id));
    if (!loc || loc.owner === "family") return err(404, "not_found", "見つかりません");
    if (!db.family) return err(409, "not_in_family", "家族に入っていません");
    if (familyCount() >= db.family.locationLimit) return err(409, "limit_exceeded", `家族の地点は ${db.family.locationLimit} 件までです`);
    const moved = { ...loc, owner: "family" as const, version: loc.version + 1, updatedAt: new Date().toISOString() };
    db.locations.set(loc.id, moved);
    return HttpResponse.json(view(moved));
  }),

  // 家族（docs/12 5章）
  http.get(api("/family"), ({ request }) => {
    if (!authed(request)) return err(401, "unauthorized", "ログインが必要です");
    const f = familyBody();
    return f ? HttpResponse.json(f) : notInFamily();
  }),

  http.post(api("/family"), async ({ request }) => {
    if (!authed(request)) return err(401, "unauthorized", "ログインが必要です");
    const name = ((await request.json()) as { name?: string }).name?.trim() ?? "";
    if (!name || name.length > 20) return err(400, "bad_request", "家族の名前は1〜20文字で入力してください");
    if (db.family) return err(409, "in_family", "すでに家族に入っています");
    db.family = {
      name,
      role: "owner",
      memberLimit: 10,
      locationLimit: 5,
      members: [{ memberId: newId(), role: "owner", isMe: true, joinedAt: new Date().toISOString(), ...(db.displayName ? { displayName: db.displayName } : {}) }],
    };
    return HttpResponse.json(familyBody(), { status: 201 });
  }),

  http.patch(api("/family"), async ({ request }) => {
    if (!authed(request)) return err(401, "unauthorized", "ログインが必要です");
    if (!db.family) return notInFamily();
    if (db.family.role !== "owner") return ownerOnly();
    const name = ((await request.json()) as { name?: string }).name?.trim() ?? "";
    if (!name || name.length > 20) return err(400, "bad_request", "家族の名前は1〜20文字で入力してください");
    db.family.name = name;
    return HttpResponse.json(familyBody());
  }),

  http.post(api("/family/delete"), async ({ request }) => {
    if (!authed(request)) return err(401, "unauthorized", "ログインが必要です");
    if (!db.family) return notInFamily();
    if (db.family.role !== "owner") return ownerOnly();
    if (((await request.json()) as { confirm?: string }).confirm !== "delete") return err(400, "bad_request", "入力が正しくありません");
    dropFamily();
    return new HttpResponse(null, { status: 204 });
  }),

  http.post(api("/family/invites"), ({ request }) => {
    if (!authed(request)) return err(401, "unauthorized", "ログインが必要です");
    if (!db.family) return notInFamily();
    if (db.family.role !== "owner") return ownerOnly();
    if (db.invites.size >= 5 || db.family.members.length + db.invites.size >= db.family.memberLimit) {
      return err(409, "limit_exceeded", "家族の人数か、有効な招待の数が上限に達しています");
    }
    // 43文字の URL で使える文字（本物は 256 ビットの乱数）
    const token = `mock${newId()}`.padEnd(43, "x").slice(0, 43);
    db.invites.add(token);
    return HttpResponse.json({ token, expiresAt: new Date(Date.now() + 72 * 3600_000).toISOString() }, { status: 201 });
  }),

  http.post(api("/family/leave"), ({ request }) => {
    if (!authed(request)) return err(401, "unauthorized", "ログインが必要です");
    if (!db.family) return notInFamily();
    if (db.family.role === "owner") return err(409, "owner_cannot_leave", "管理者は抜けられません。家族を削除してください");
    dropFamily();
    return new HttpResponse(null, { status: 204 });
  }),

  http.delete(api("/family/members/:memberId"), ({ request, params }) => {
    if (!authed(request)) return err(401, "unauthorized", "ログインが必要です");
    if (!db.family) return notInFamily();
    if (db.family.role !== "owner") return ownerOnly();
    const m = db.family.members.find((x) => x.memberId === params.memberId);
    if (!m) return notInFamily();
    if (m.isMe) return err(409, "cannot_remove_self", "自分は外せません");
    db.family.members = db.family.members.filter((x) => x !== m);
    return new HttpResponse(null, { status: 204 });
  }),

  http.post(api("/invites/accept"), async ({ request }) => {
    if (!authed(request)) return err(401, "unauthorized", "ログインが必要です");
    const token = ((await request.json()) as { token?: string }).token ?? "";
    if (!INVITE_TOKEN.test(token)) return err(400, "bad_request", "入力が正しくありません");
    if (db.family) return err(409, "in_family", "すでに家族に入っています");
    if (EXPIRED_INVITE.localeCompare(token) === 0) return err(410, "invite_invalid", "この招待は使えません。招待した人に新しいリンクを作ってもらってください");
    db.family = {
      name: "山田家",
      role: "member",
      memberLimit: 10,
      locationLimit: 5,
      members: [
        { memberId: "01JMEMBEROWNER000000000000", displayName: "花子", role: "owner", isMe: false, joinedAt: "2026-11-01T00:00:00.000Z" },
        { memberId: newId(), role: "member", isMe: true, joinedAt: new Date().toISOString(), ...(db.displayName ? { displayName: db.displayName } : {}) },
      ],
    };
    return HttpResponse.json(familyBody());
  }),
];
