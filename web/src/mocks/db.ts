import type { Family, Location, TimelineItem } from "@/lib/api/client";

import { scenarios, type ScenarioName } from "./fixtures";

/** モック API のデータ。シナリオを読み込み、登録・更新・削除はメモリ上で反映する */
export const db = {
  scenario: "normal" as ScenarioName,
  locations: new Map<string, Location>(),
  timelines: new Map<string, TimelineItem[]>(),
  emailEnabled: true,
  testNotifications: 0,
  deleted: false,
  /** 家族に見せる名前（未設定なら undefined） */
  displayName: undefined as string | undefined,
  /** ログイン中の利用者の家族（入っていなければ null）。件数は locations から数える */
  family: null as Omit<Family, "locationCount"> | null,
  /** 家族の地点のうち、ほかのメンバーが登録したもの（member は削除できない。docs/12 4.2） */
  familyOthers: new Set<string>(),
  /** 作った招待のトークン */
  invites: new Set<string>(),
};

export function loadScenario(name: ScenarioName) {
  const sc = scenarios[name];
  db.scenario = name;
  db.locations = new Map(sc.locations.map((l) => [l.id, structuredClone(l)]));
  db.timelines = new Map(Object.entries(sc.timelines).map(([k, v]) => [k, structuredClone(v)]));
  db.emailEnabled = true;
  db.testNotifications = 0;
  db.deleted = false;
  db.displayName = sc.displayName;
  db.family = sc.family ? structuredClone(sc.family) : null;
  db.familyOthers = new Set(sc.familyOthers ?? []);
  db.invites = new Set();
}

let seq = 0;
/** ULID の形式（26文字）のダミー ID */
export function newId(): string {
  seq += 1;
  return ("01JNEW" + String(seq).padStart(20, "0")).slice(0, 26);
}

loadScenario("normal");
