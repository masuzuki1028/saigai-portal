"use client";

import { useRouter } from "next/navigation";
import { useEffect, useState } from "react";

import { AppShell } from "@/components/AppShell";
import { initialValue, LocationForm, type LocationFormValue } from "@/components/LocationForm";
import { errorMessage, type HazardSettings, type Location, type LocationOwner } from "@/lib/api/client";
import { useAuth } from "@/lib/auth/AuthProvider";

/** 新しい地点の初期値（docs/01_concept_overview.md 4.2） */
export const DEFAULT_SETTINGS: HazardSettings = {
  rain: { display: 2, notify: 3 },
  flood: { display: 2, notify: 3 },
  landslide: { display: 3, notify: 3 },
  earthquake: { displayMinIntensity: "3", notifyMinIntensity: "5-" },
  tsunami: { display: 2, notify: 3 },
};

/** 地点の登録・編集。id がなければ新規登録。docs/03 C-04 */
export function LocationEditScreen({ id }: { id: string | null }) {
  const { api, token } = useAuth();
  const router = useRouter();
  const [loc, setLoc] = useState<Location | null>(null);
  const [loadError, setLoadError] = useState<string | null>(null);
  /** 新規登録で選べる登録先（家族に入っていなければ null。docs/12 7章 C-03） */
  const [owners, setOwners] = useState<{ personal: boolean; family: boolean } | null>(null);
  const [owner, setOwner] = useState<LocationOwner>("personal");

  useEffect(() => {
    if (id || !token) return;
    void (async () => {
      const [me, locs] = await Promise.all([api.GET("/me"), api.GET("/locations")]);
      if (!me.data?.inFamily || !locs.data) return;
      const f = await api.GET("/family");
      if (!f.data) return;
      const personalCount = locs.data.items.filter((l) => l.owner !== "family").length;
      const room = { personal: personalCount < me.data.locationLimit, family: f.data.locationCount < f.data.locationLimit };
      setOwners(room);
      setOwner(room.personal ? "personal" : "family");
    })();
  }, [api, id, token]);

  useEffect(() => {
    if (!id || !token) return;
    void api.GET("/locations/{locationId}", { params: { path: { locationId: id } } }).then(({ data, error }) => {
      if (error || !data) setLoadError(errorMessage(error));
      else setLoc(data);
    });
  }, [api, id, token]);

  const submit = async (v: LocationFormValue & { coord: { lat: number; lon: number } }): Promise<string | null> => {
    const body = { name: v.name.trim(), coord: v.coord, radiusM: v.radiusM, hazardSettings: v.hazardSettings, ...(v.address.trim() ? { address: v.address.trim() } : {}) };
    const res = id && loc
      ? await api.PUT("/locations/{locationId}", { params: { path: { locationId: id } }, body: { ...body, version: loc.version } })
      : await api.POST("/locations", { body: owners ? { ...body, owner } : body });
    if (res.error || !res.data) return errorMessage(res.error);
    router.push(`/app/location?id=${res.data.id}`);
    return null;
  };

  const remove = async () => {
    if (!id || !window.confirm("この地点を削除しますか？タイムラインも見られなくなります")) return;
    const { error } = await api.DELETE("/locations/{locationId}", { params: { path: { locationId: id } } });
    if (error) return setLoadError(errorMessage(error));
    router.push("/app");
  };

  const editing = !!id;
  return (
    <AppShell title={editing ? "地点を編集" : "地点を登録"} back={editing ? `/app/location?id=${id}` : "/app"}>
      {loadError && (
        <p role="alert" className="error">
          {loadError}
        </p>
      )}
      {(!editing || loc) && (
        <LocationForm
          key={loc?.id ?? "new"}
          initial={initialValue(DEFAULT_SETTINGS, loc ?? undefined)}
          isCoastal={loc?.isCoastal ?? false}
          submitLabel={editing ? "保存" : "登録"}
          extra={
            owners && (
              <fieldset>
                <legend>だれと見るか</legend>
                <div className="radios">
                  <label className="radio">
                    <input type="radio" name="owner" checked={owner === "personal"} disabled={!owners.personal} onChange={() => setOwner("personal")} />
                    自分だけ{!owners.personal && "（上限に達しています）"}
                  </label>
                  <label className="radio">
                    <input type="radio" name="owner" checked={owner === "family"} disabled={!owners.family} onChange={() => setOwner("family")} />
                    家族と共有{!owners.family && "（上限に達しています）"}
                  </label>
                </div>
                <span className="muted">家族と共有すると、家族全員のホームに表示され、通知も家族に届きます。</span>
              </fieldset>
            )
          }
          onSubmit={submit}
        />
      )}
      {editing && loc && loc.canDelete !== false && (
        <button type="button" className="danger" onClick={remove}>
          この地点を削除
        </button>
      )}
      {editing && loc?.canDelete === false && <p className="muted">家族の地点は、家族の管理者と登録した人だけが削除できます。</p>}
    </AppShell>
  );
}
