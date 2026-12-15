"use client";

import Link from "next/link";
import { useCallback, useEffect, useState } from "react";

import { AppShell } from "@/components/AppShell";
import { LevelBadge } from "@/components/LevelBadge";
import { Timeline } from "@/components/Timeline";
import { errorMessage, type Location, type TimelineItem } from "@/lib/api/client";
import { useAuth } from "@/lib/auth/AuthProvider";
import { usePolling } from "@/lib/hooks/usePolling";

/** 地点タイムライン。docs/03 C-02 */
export function TimelineScreen({ id }: { id: string }) {
  const { api, token } = useAuth();
  const [loc, setLoc] = useState<Location | null>(null);
  const [items, setItems] = useState<TimelineItem[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [inFamily, setInFamily] = useState(false);
  const [notice, setNotice] = useState<string | null>(null);

  const load = useCallback(async () => {
    const params = { params: { path: { locationId: id } } };
    const [l, t] = await Promise.all([api.GET("/locations/{locationId}", params), api.GET("/locations/{locationId}/timeline", params)]);
    if (l.response?.status === 404) return setError("地点が見つかりません");
    if (l.error || !l.data || t.error || !t.data) return setError(errorMessage(l.error ?? t.error));
    setError(null);
    setLoc(l.data);
    setItems(t.data.items);
  }, [api, id]);

  useEffect(() => {
    if (token) void load();
  }, [load, token]);
  useEffect(() => {
    if (token) void api.GET("/me").then(({ data }) => setInFamily(!!data?.inFamily));
  }, [api, token]);

  /** 個人の地点を家族の地点に移す（一方向。docs/12 D2） */
  const share = async () => {
    if (!loc || !window.confirm("この地点を家族と共有しますか？家族全員が見られるようになり、通知も家族に届きます。共有をやめて自分だけの地点に戻すことはできません")) return;
    const { data, error } = await api.POST("/locations/{locationId}/move-to-family", { params: { path: { locationId: loc.id } } });
    if (error || !data) return setError(errorMessage(error));
    setLoc(data);
    setNotice("家族と共有しました");
  };
  usePolling(() => void load(), (loc?.currentLevels ?? []).some((c) => c.severity >= 3), !!token && !!loc);

  return (
    <AppShell title={loc ? `${loc.name}（半径${loc.radiusM / 1000}km）` : "タイムライン"} back="/app">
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
      {loc && (
        <>
          <div className="toolbar">
            <span className="muted">
              {loc.owner === "family" && <span className="owner-label">家族</span>} {loc.areaName}
              {loc.tsunamiAreaName && `・津波予報区: ${loc.tsunamiAreaName}`}
            </span>
            <Link href={`/app/map?id=${loc.id}`}>地図</Link>
            <Link href={`/app/location/edit?id=${loc.id}`}>編集</Link>
          </div>
          {inFamily && loc.owner !== "family" && (
            <p>
              <button type="button" className="secondary" onClick={share}>
                家族と共有する
              </button>
            </p>
          )}
          {loc.currentLevels.length > 0 && (
            <section aria-label="発表中の情報" className="current">
              {loc.currentLevels.map((c) => (
                <p key={c.hazard}>
                  <LevelBadge severity={c.severity} hazard={c.hazard} /> {c.title}
                </p>
              ))}
            </section>
          )}
          <Timeline items={items} />
        </>
      )}
    </AppShell>
  );
}
