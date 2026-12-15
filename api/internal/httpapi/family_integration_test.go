//go:build integration

package httpapi_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/masuzuki1028/saigai-portal/api/internal/apigen"
	"github.com/masuzuki1028/saigai-portal/api/internal/store"
)

// familyCases は家族の API（認可テストの対象一覧。allCases に含める）。
func familyCases(locID, memberID string) []authzCase {
	return []authzCase{
		{http.MethodPut, "/api/me", map[string]any{"displayName": "母"}},
		{http.MethodGet, "/api/family", nil},
		{http.MethodPost, "/api/family", map[string]any{"name": "鈴木家"}},
		{http.MethodPatch, "/api/family", map[string]any{"name": "鈴木家"}},
		{http.MethodPost, "/api/family/delete", map[string]any{"confirm": "delete"}},
		{http.MethodPost, "/api/family/invites", nil},
		{http.MethodPost, "/api/family/leave", nil},
		{http.MethodDelete, "/api/family/members/" + memberID, nil},
		{http.MethodPost, "/api/invites/accept", map[string]any{"token": strings.Repeat("a", 43)}},
		{http.MethodPost, "/api/locations/" + locID + "/move-to-family", nil},
	}
}

func decode[T any](t *testing.T, body []byte) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatalf("decode: %v %s", err, body)
	}
	return v
}

func mustCode(t *testing.T, want int, code int, body []byte, what string) {
	t.Helper()
	if code != want {
		t.Fatalf("%s: %d（want %d）%s", what, code, want, body)
	}
}

// createFamily は owner の家族を作り、member を招待して参加させる。
func createFamily(t *testing.T, srv *httptest.Server, owner string, members ...string) {
	t.Helper()
	code, body := call(t, srv, http.MethodPost, "/api/family", owner, map[string]any{"name": "鈴木家"})
	mustCode(t, http.StatusCreated, code, body, owner+" が家族を作る")
	for _, m := range members {
		join(t, srv, owner, m)
	}
}

func invite(t *testing.T, srv *httptest.Server, owner string) string {
	t.Helper()
	code, body := call(t, srv, http.MethodPost, "/api/family/invites", owner, nil)
	mustCode(t, http.StatusCreated, code, body, "招待を作る")
	return decode[apigen.FamilyInvite](t, body).Token
}

func join(t *testing.T, srv *httptest.Server, owner, member string) {
	t.Helper()
	code, body := call(t, srv, http.MethodPost, "/api/invites/accept", member, map[string]any{"token": invite(t, srv, owner)})
	mustCode(t, http.StatusOK, code, body, member+" が招待を受け入れる")
}

func createFamilyLocation(t *testing.T, srv *httptest.Server, token string) apigen.Location {
	t.Helper()
	in := map[string]any{"name": "実家", "coord": map[string]any{"lat": 37.4462, "lon": 138.8512}, "radiusM": 3000, "owner": "family"}
	code, body := call(t, srv, http.MethodPost, "/api/locations", token, in)
	mustCode(t, http.StatusCreated, code, body, token+" が家族の地点を登録する")
	return decode[apigen.Location](t, body)
}

func memberIDOf(t *testing.T, srv *httptest.Server, viewer string, isMe func(apigen.FamilyMember) bool) string {
	t.Helper()
	_, body := call(t, srv, http.MethodGet, "/api/family", viewer, nil)
	for _, m := range decode[apigen.Family](t, body).Members {
		if isMe(m) {
			return m.MemberId
		}
	}
	t.Fatal("メンバーが見つからない")
	return ""
}

// 家族の地点は家族のメンバーだけが見られ、家族でない人には存在も見えない（docs/12 4.2）。
func TestFamilyLocationAuthorization(t *testing.T) {
	srv, _ := newServer(t)
	createFamily(t, srv, "alice", "bob")
	fam := createFamilyLocation(t, srv, "alice")
	if fam.Owner == nil || *fam.Owner != apigen.LocationOwnerFamily {
		t.Errorf("家族の地点の owner: %+v", fam.Owner)
	}
	upd := map[string]any{"name": "実家（長岡）", "coord": map[string]any{"lat": 37.4462, "lon": 138.8512}, "radiusM": 3000, "version": 1}

	// member の bob: 閲覧・更新・タイムラインはできる。一覧にも出る
	for _, c := range []authzCase{
		{http.MethodGet, "/api/locations/" + fam.Id, nil},
		{http.MethodGet, "/api/locations/" + fam.Id + "/timeline", nil},
		{http.MethodPut, "/api/locations/" + fam.Id, upd},
	} {
		if code, body := call(t, srv, c.method, c.path, "bob", c.body); code != http.StatusOK {
			t.Errorf("bob（member）が家族の地点に %s %s: %d %s", c.method, c.path, code, body)
		}
	}
	if _, body := call(t, srv, http.MethodGet, "/api/locations", "bob", nil); !strings.Contains(string(body), fam.Id) {
		t.Errorf("bob の一覧に家族の地点がない: %s", body)
	}
	// member は、ほかの人が登録した家族の地点を削除できない
	_, body := call(t, srv, http.MethodGet, "/api/locations/"+fam.Id, "bob", nil)
	if l := decode[apigen.Location](t, body); l.CanDelete == nil || *l.CanDelete {
		t.Errorf("bob の canDelete: %v", l.CanDelete)
	}
	if code, body := call(t, srv, http.MethodDelete, "/api/locations/"+fam.Id, "bob", nil); code != http.StatusForbidden {
		t.Errorf("bob が alice の登録した家族の地点を削除: %d %s", code, body)
	}

	// 家族でない carol: すべて 404。一覧にも出ない
	upd["version"] = 2
	for _, c := range []authzCase{
		{http.MethodGet, "/api/locations/" + fam.Id, nil},
		{http.MethodGet, "/api/locations/" + fam.Id + "/timeline", nil},
		{http.MethodPut, "/api/locations/" + fam.Id, upd},
		{http.MethodDelete, "/api/locations/" + fam.Id, nil},
		{http.MethodPost, "/api/locations/" + fam.Id + "/move-to-family", nil},
	} {
		if code, body := call(t, srv, c.method, c.path, "carol", c.body); code != http.StatusNotFound {
			t.Errorf("carol（家族でない）が家族の地点に %s %s: %d %s", c.method, c.path, code, body)
		}
	}
	if _, body := call(t, srv, http.MethodGet, "/api/locations", "carol", nil); strings.Contains(string(body), fam.Id) {
		t.Errorf("carol の一覧に家族の地点が出ている: %s", body)
	}

	// 家族の地点を登録した bob は、自分の地点を削除できる。owner は誰の地点でも削除できる
	bobs := createFamilyLocation(t, srv, "bob")
	if code, body := call(t, srv, http.MethodDelete, "/api/locations/"+bobs.Id, "bob", nil); code != http.StatusNoContent {
		t.Errorf("bob が自分の登録した家族の地点を削除: %d %s", code, body)
	}
	if code, body := call(t, srv, http.MethodDelete, "/api/locations/"+fam.Id, "alice", nil); code != http.StatusNoContent {
		t.Errorf("owner が家族の地点を削除: %d %s", code, body)
	}

	// 個人の地点は、家族にも見えない
	alicePersonal := createLocation(t, srv, "alice")
	if code, _ := call(t, srv, http.MethodGet, "/api/locations/"+alicePersonal.Id, "bob", nil); code != http.StatusNotFound {
		t.Errorf("bob が alice の個人の地点を見られた: %d", code)
	}
	// 家族に入っていない人は家族の地点を登録できない
	in := map[string]any{"name": "x", "coord": map[string]any{"lat": 37.4462, "lon": 138.8512}, "radiusM": 3000, "owner": "family"}
	if code, _ := call(t, srv, http.MethodPost, "/api/locations", "carol", in); code != http.StatusConflict {
		t.Errorf("carol が家族の地点を登録: %d", code)
	}
}

// 家族の操作の権限（docs/12 4.2 の2つ目の表）。
func TestFamilyRoles(t *testing.T) {
	srv, _ := newServer(t)
	createFamily(t, srv, "alice", "bob")
	aliceID := memberIDOf(t, srv, "alice", func(m apigen.FamilyMember) bool { return m.IsMe })

	ownerOnly := []authzCase{
		{http.MethodPatch, "/api/family", map[string]any{"name": "乗っ取り"}},
		{http.MethodPost, "/api/family/invites", nil},
		{http.MethodDelete, "/api/family/members/" + aliceID, nil},
		{http.MethodPost, "/api/family/delete", map[string]any{"confirm": "delete"}},
	}
	for _, c := range ownerOnly {
		if code, body := call(t, srv, c.method, c.path, "bob", c.body); code != http.StatusForbidden {
			t.Errorf("bob（member）が %s %s: %d %s", c.method, c.path, code, body)
		}
	}
	// 家族でない carol には、家族があることも見えない
	for _, c := range append(ownerOnly, authzCase{http.MethodGet, "/api/family", nil}, authzCase{http.MethodPost, "/api/family/leave", nil}) {
		if code, body := call(t, srv, c.method, c.path, "carol", c.body); code != http.StatusNotFound {
			t.Errorf("carol（家族でない）が %s %s: %d %s", c.method, c.path, code, body)
		}
	}
	// 家族は変わっていない
	_, body := call(t, srv, http.MethodGet, "/api/family", "alice", nil)
	if f := decode[apigen.Family](t, body); f.Name != "鈴木家" || len(f.Members) != 2 {
		t.Errorf("家族が変わった: %+v", f)
	}
	// owner は抜けられず、自分も外せない
	if code, _ := call(t, srv, http.MethodPost, "/api/family/leave", "alice", nil); code != http.StatusConflict {
		t.Errorf("owner が抜けた: %d", code)
	}
	if code, _ := call(t, srv, http.MethodDelete, "/api/family/members/"+aliceID, "alice", nil); code != http.StatusConflict {
		t.Errorf("owner が自分を外した: %d", code)
	}
	// メンバーの一覧にメールアドレスや userId は出ない
	if strings.Contains(string(body), "@") || strings.Contains(string(body), "userId") {
		t.Errorf("メンバーの一覧に個人情報が出ている: %s", body)
	}
}

// 招待は1つで1人だけ、72時間で失効する（docs/12 D4）。1人が入れる家族は1つだけ（D1）。
func TestFamilyInvites(t *testing.T) {
	srv, _, st := newServerWithStore(t)
	createFamily(t, srv, "alice")
	token := invite(t, srv, "alice")
	if code, body := call(t, srv, http.MethodPost, "/api/invites/accept", "bob", map[string]any{"token": token}); code != http.StatusOK {
		t.Fatalf("bob が参加: %d %s", code, body)
	}
	// 使い終わった招待は使えない
	if code, _ := call(t, srv, http.MethodPost, "/api/invites/accept", "carol", map[string]any{"token": token}); code != http.StatusGone {
		t.Errorf("使い終わった招待で carol が参加: %d", code)
	}
	// 存在しない招待も、区別せずに 410
	if code, _ := call(t, srv, http.MethodPost, "/api/invites/accept", "carol", map[string]any{"token": strings.Repeat("b", 43)}); code != http.StatusGone {
		t.Errorf("存在しない招待: %d", code)
	}
	// 期限切れの招待は使えない（TTL で消える前でも）
	expired := invite(t, srv, "alice")
	now := time.Now
	st.Now = func() time.Time { return now().Add(store.InviteTTL + time.Minute) }
	if code, _ := call(t, srv, http.MethodPost, "/api/invites/accept", "carol", map[string]any{"token": expired}); code != http.StatusGone {
		t.Errorf("期限切れの招待で参加: %d", code)
	}
	st.Now = now

	// すでに家族に入っている人は、別の家族に入れず、家族も作れない
	createFamily(t, srv, "dave")
	other := invite(t, srv, "dave")
	if code, _ := call(t, srv, http.MethodPost, "/api/invites/accept", "bob", map[string]any{"token": other}); code != http.StatusConflict {
		t.Errorf("bob が2つ目の家族に参加: %d", code)
	}
	if code, _ := call(t, srv, http.MethodPost, "/api/family", "bob", map[string]any{"name": "別の家"}); code != http.StatusConflict {
		t.Errorf("bob が家族を作った: %d", code)
	}
	// 断られた招待は、まだ使える
	if code, body := call(t, srv, http.MethodPost, "/api/invites/accept", "carol", map[string]any{"token": other}); code != http.StatusOK {
		t.Errorf("carol が dave の家族に参加: %d %s", code, body)
	}
}

// メンバーは10人まで。招待中の人数も数える（docs/12 D5）。
func TestFamilyMemberLimit(t *testing.T) {
	srv, _ := newServer(t)
	createFamily(t, srv, "owner")
	for i := 1; i < store.FamilyMemberLimit; i++ {
		join(t, srv, "owner", "m"+string(rune('a'+i)))
	}
	if code, _ := call(t, srv, http.MethodPost, "/api/family/invites", "owner", nil); code != http.StatusConflict {
		t.Errorf("上限を超えて招待を作れた: %d", code)
	}
}

// 外されたメンバーは家族の地点を見られなくなり、新しく家族を作れる。
func TestRemoveMemberAndLeave(t *testing.T) {
	srv, _ := newServer(t)
	createFamily(t, srv, "alice", "bob", "carol")
	fam := createFamilyLocation(t, srv, "bob")
	// どれが bob かは家族の画面からは名前でしか分からないため、名前を付けてから外す
	call(t, srv, http.MethodPut, "/api/me", "bob", map[string]any{"displayName": "ぼぶ"})
	bobID := memberIDOf(t, srv, "alice", func(m apigen.FamilyMember) bool { return m.DisplayName != nil && *m.DisplayName == "ぼぶ" })
	if code, body := call(t, srv, http.MethodDelete, "/api/family/members/"+bobID, "alice", nil); code != http.StatusNoContent {
		t.Fatalf("bob を外す: %d %s", code, body)
	}
	if code, _ := call(t, srv, http.MethodGet, "/api/locations/"+fam.Id, "bob", nil); code != http.StatusNotFound {
		t.Errorf("外された bob が家族の地点を見られる: %d", code)
	}
	if code, _ := call(t, srv, http.MethodGet, "/api/family", "bob", nil); code != http.StatusNotFound {
		t.Errorf("外された bob に家族が見える: %d", code)
	}
	// bob が登録した家族の地点は家族に残る
	if code, _ := call(t, srv, http.MethodGet, "/api/locations/"+fam.Id, "alice", nil); code != http.StatusOK {
		t.Errorf("bob の登録した家族の地点が消えた: %d", code)
	}
	if code, body := call(t, srv, http.MethodPost, "/api/family", "bob", map[string]any{"name": "新しい家"}); code != http.StatusCreated {
		t.Errorf("外された bob が家族を作れない: %d %s", code, body)
	}
	// member は自分で抜けられる
	if code, _ := call(t, srv, http.MethodPost, "/api/family/leave", "carol", nil); code != http.StatusNoContent {
		t.Errorf("carol が抜ける: %d", code)
	}
	_, body := call(t, srv, http.MethodGet, "/api/family", "alice", nil)
	if f := decode[apigen.Family](t, body); len(f.Members) != 1 {
		t.Errorf("メンバーの数: %+v", f.Members)
	}
}

// 個人の地点を家族に移すと、タイムラインごと家族の地点になる（docs/12 D2）。
func TestMoveLocationToFamily(t *testing.T) {
	srv, _ := newServer(t)
	own := createLocation(t, srv, "alice")
	if code, _ := call(t, srv, http.MethodPost, "/api/locations/"+own.Id+"/move-to-family", "alice", nil); code != http.StatusConflict {
		t.Errorf("家族に入っていないのに移せた: %d", code)
	}
	createFamily(t, srv, "alice", "bob")
	// 他人（bob）は alice の個人の地点を移せない
	if code, _ := call(t, srv, http.MethodPost, "/api/locations/"+own.Id+"/move-to-family", "bob", nil); code != http.StatusNotFound {
		t.Errorf("bob が alice の地点を移した: %d", code)
	}
	code, body := call(t, srv, http.MethodPost, "/api/locations/"+own.Id+"/move-to-family", "alice", nil)
	mustCode(t, http.StatusOK, code, body, "家族に移す")
	moved := decode[apigen.Location](t, body)
	if moved.Id != own.Id || moved.Owner == nil || *moved.Owner != apigen.LocationOwnerFamily || moved.Address == nil || *moved.Address != "新潟県長岡市" {
		t.Errorf("移した地点: %+v", moved)
	}
	// 家族の bob に見え、家族の地点はもう個人には戻せない（2回目は 404）
	if code, _ := call(t, srv, http.MethodGet, "/api/locations/"+own.Id+"/timeline", "bob", nil); code != http.StatusOK {
		t.Errorf("bob が移した地点のタイムラインを見られない: %d", code)
	}
	if code, _ := call(t, srv, http.MethodPost, "/api/locations/"+own.Id+"/move-to-family", "alice", nil); code != http.StatusNotFound {
		t.Errorf("家族の地点をもう一度移せた: %d", code)
	}
	// 家族の地点は5件まで
	for i := 1; i < store.FamilyLocationLimit; i++ {
		createFamilyLocation(t, srv, "alice")
	}
	another := createLocation(t, srv, "alice")
	if code, _ := call(t, srv, http.MethodPost, "/api/locations/"+another.Id+"/move-to-family", "alice", nil); code != http.StatusConflict {
		t.Errorf("上限を超えて移せた: %d", code)
	}
}

// owner が退会すると、一番前から参加しているメンバーが owner を引き継ぐ。ほかにいなければ家族ごと消える（docs/12 D6）。
func TestOwnerDeletesAccount(t *testing.T) {
	srv, _ := newServer(t)
	createFamily(t, srv, "alice", "bob", "carol")
	fam := createFamilyLocation(t, srv, "alice")
	if code, _ := call(t, srv, http.MethodPost, "/api/me/delete", "alice", map[string]any{"confirm": "delete"}); code != http.StatusNoContent {
		t.Fatalf("alice の退会: %d", code)
	}
	_, body := call(t, srv, http.MethodGet, "/api/family", "bob", nil)
	if f := decode[apigen.Family](t, body); f.Role != apigen.Owner || len(f.Members) != 2 {
		t.Errorf("bob が owner を引き継いでいない: %+v", f)
	}
	if code, _ := call(t, srv, http.MethodGet, "/api/locations/"+fam.Id, "carol", nil); code != http.StatusOK {
		t.Errorf("家族の地点が消えた: %d", code)
	}

	// ひとりだけの家族の owner が退会すると、家族と家族の地点が消える
	createFamily(t, srv, "dave")
	davesLoc := createFamilyLocation(t, srv, "dave")
	call(t, srv, http.MethodPost, "/api/me/delete", "dave", map[string]any{"confirm": "delete"})
	if code, _ := call(t, srv, http.MethodGet, "/api/locations/"+davesLoc.Id, "dave", nil); code != http.StatusNotFound {
		t.Errorf("退会した dave の家族の地点が残っている: %d", code)
	}
}

// 家族を削除すると、家族の地点も消え、メンバーは新しく家族を作れる。
func TestDeleteFamily(t *testing.T) {
	srv, _ := newServer(t)
	createFamily(t, srv, "alice", "bob")
	fam := createFamilyLocation(t, srv, "bob")
	pending := invite(t, srv, "alice")
	if code, _ := call(t, srv, http.MethodPost, "/api/family/delete", "alice", map[string]any{"confirm": "yes"}); code != http.StatusBadRequest {
		t.Errorf("確認の文字列が違うのに削除できた: %d", code)
	}
	if code, body := call(t, srv, http.MethodPost, "/api/family/delete", "alice", map[string]any{"confirm": "delete"}); code != http.StatusNoContent {
		t.Fatalf("家族の削除: %d %s", code, body)
	}
	if code, _ := call(t, srv, http.MethodGet, "/api/locations/"+fam.Id, "alice", nil); code != http.StatusNotFound {
		t.Errorf("家族の地点が残っている: %d", code)
	}
	if code, _ := call(t, srv, http.MethodPost, "/api/invites/accept", "carol", map[string]any{"token": pending}); code != http.StatusGone {
		t.Errorf("削除した家族の招待が使えた: %d", code)
	}
	if code, _ := call(t, srv, http.MethodPost, "/api/family", "bob", map[string]any{"name": "新しい家"}); code != http.StatusCreated {
		t.Errorf("bob が家族を作れない: %d", code)
	}
}
