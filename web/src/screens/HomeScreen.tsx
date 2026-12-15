"use client";

import Link from "next/link";
import { useCallback, useEffect, useState } from "react";

import { AppShell } from "@/components/AppShell";
import { LocationCard } from "@/components/LocationCard";
import { errorMessage, type Location } from "@/lib/api/client";
import { useAuth } from "@/lib/auth/AuthProvider";
import { usePolling } from "@/lib/hooks/usePolling";

/** ホーム（地点一覧）。docs/03 C-01 */
export function HomeScreen() {
  const { api, token } = useAuth();
  const [items, setItems] = useState<Location[] | null>(null);
  const [limit, setLimit] = useState(3);
  /** 家族の地点の上限（家族に入っていなければ null） */
  const [familyLimit, setFamilyLimit] = useState<number | null>(null);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    const [locs, me] = await Promise.all([api.GET("/locations"), api.GET("/me")]);
    if (locs.error || !locs.data) return setError(errorMessage(locs.error));
    setError(null);
    setItems(locs.data.items);
    if (me.data) setLimit(me.data.locationLimit);
    if (me.data?.inFamily) {
      const f = await api.GET("/family");
      setFamilyLimit(f.data?.locationLimit ?? null);
    } else setFamilyLimit(null);
  }, [api]);

  useEffect(() => {
    if (token) void load();
  }, [load, token]);
  const alerting = (items ?? []).filter((l) => l.currentLevels.some((c) => c.severity >= 3));
  // 個人の地点と家族の地点は別に数える（docs/12 D5）
  const personal = (items ?? []).filter((l) => l.owner !== "family").length;
  const shared = (items ?? []).length - personal;
  const canAdd = personal < limit || (familyLimit !== null && shared < familyLimit);
  usePolling(() => void load(), alerting.length > 0, !!token);

  return (
    <AppShell title="ホーム">
      {error && (
        <p role="alert" className="error">
          {error}
        </p>
      )}
      {alerting.length > 0 && (
        <p className="banner" role="status">
          警報以上の情報が出ている地点: {alerting.length}
        </p>
      )}
      {items === null ? (
        <p className="muted">読み込んでいます…</p>
      ) : (
        <>
          {items.length === 0 && <p className="empty">まだ地点が登録されていません。気になる場所を登録しましょう。</p>}
          <ul className="cards" aria-label="登録した地点">
            {items.map((l) => (
              <LocationCard key={l.id} loc={l} />
            ))}
          </ul>
          {canAdd ? (
            <Link href="/app/location/edit" className="button">
              ＋ 地点を追加
            </Link>
          ) : (
            <p className="muted">
              無料プランで登録できる地点は {limit} 件までです{familyLimit !== null && `（家族の地点は ${familyLimit} 件まで）`}。
            </p>
          )}
          {familyLimit === null && (
            <p className="muted">
              <Link href="/app/family">家族で地点を見守る</Link>（実家や子どもの学校などを家族と共有できます）
            </p>
          )}
        </>
      )}
    </AppShell>
  );
}
