package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/masuzuki1028/saigai-portal/api/internal/apigen"
	"github.com/masuzuki1028/saigai-portal/api/internal/store"
)

// access はログイン中の利用者が触れる範囲（docs/12_family_sharing.md 4.1）。
// 家族は User の目印（familyId）から引き、Membership があることを毎回確かめる。リクエストの ID は使わない。
type access struct {
	user   store.User
	member *store.Member // 家族に入っていなければ nil
}

func (s *Server) access(ctx context.Context) (access, error) {
	u, err := mustUser(ctx)
	if err != nil {
		return access{}, err
	}
	a := access{user: u}
	if u.FamilyID == "" {
		return a, nil
	}
	m, err := s.Store.GetMembership(ctx, u.FamilyID, u.ID)
	if errors.Is(err, store.ErrNotFound) {
		// 外された・家族が削除されたあとの古い目印。外しておく（家族を作り直す・招待を受け入れるときの妨げになるため）
		if err := s.Store.ClearFamilyIDIfMatches(ctx, u.ID, u.FamilyID); err != nil {
			return a, err
		}
		a.user.FamilyID = ""
		return a, nil
	}
	if err != nil {
		return a, err
	}
	a.member = &m
	return a, nil
}

func (a access) isOwner() bool { return a.member != nil && a.member.Role == store.RoleOwner }

// findLocation は、利用者が触れる地点を「自分の地点 → 家族の地点」の順に探す。どちらにもなければ ErrNotFound
// （他人の地点の ID を指定しても、存在の有無を漏らさないよう 404 にする。IDOR 対策）。
func (s *Server) findLocation(ctx context.Context, id string) (store.Location, access, error) {
	a, err := s.access(ctx)
	if err != nil {
		return store.Location{}, a, err
	}
	l, err := s.Store.GetLocation(ctx, a.user.OwnerKey(), id)
	if errors.Is(err, store.ErrNotFound) && a.member != nil {
		l, err = s.Store.GetLocation(ctx, store.FamilyOwnerKey(a.member.OrgID), id)
	}
	return l, a, err
}

// canDelete は地点を削除できるか。家族の地点は owner と、登録したメンバーだけ（docs/12 4.2）。
func (a access) canDelete(l store.Location) bool {
	if store.OrgIDFromOwnerKey(l.OwnerKey) == "" {
		return true // findLocation が返す個人の地点は、本人のものだけ
	}
	return a.isOwner() || (l.CreatedBy != "" && l.CreatedBy == a.user.ID)
}

func forbidden() apigen.ForbiddenJSONResponse {
	return apigen.ForbiddenJSONResponse(errBody("forbidden", "この操作は家族の管理者だけができます"))
}

func (s *Server) GetFamily(ctx context.Context, _ apigen.GetFamilyRequestObject) (apigen.GetFamilyResponseObject, error) {
	a, err := s.access(ctx)
	if err != nil {
		return nil, err
	}
	if a.member == nil {
		return apigen.GetFamily404JSONResponse{NotFoundJSONResponse: notFound()}, nil
	}
	f, err := s.familyResponse(ctx, a)
	if err != nil {
		return nil, err
	}
	return apigen.GetFamily200JSONResponse(f), nil
}

func (s *Server) CreateFamily(ctx context.Context, req apigen.CreateFamilyRequestObject) (apigen.CreateFamilyResponseObject, error) {
	a, err := s.access(ctx)
	if err != nil {
		return nil, err
	}
	name := trimName(req.Body.Name)
	if name == "" || len([]rune(name)) > 20 {
		return apigen.CreateFamily400JSONResponse{BadRequestJSONResponse: apigen.BadRequestJSONResponse(errBody("bad_request", "家族の名前は1〜20文字で入力してください"))}, nil
	}
	if a.member != nil {
		return apigen.CreateFamily409JSONResponse(errBody("in_family", "すでに家族に入っています")), nil
	}
	f, err := s.Store.CreateFamily(ctx, a.user, name)
	if errors.Is(err, store.ErrInFamily) {
		return apigen.CreateFamily409JSONResponse(errBody("in_family", "すでに家族に入っています")), nil
	}
	if err != nil {
		return nil, err
	}
	m, err := s.Store.GetMembership(ctx, f.ID, a.user.ID)
	if err != nil {
		return nil, err
	}
	a.member = &m
	out, err := s.familyResponse(ctx, a)
	if err != nil {
		return nil, err
	}
	s.Log.Info("family created", "userId", a.user.ID)
	return apigen.CreateFamily201JSONResponse(out), nil
}

func (s *Server) UpdateFamily(ctx context.Context, req apigen.UpdateFamilyRequestObject) (apigen.UpdateFamilyResponseObject, error) {
	a, err := s.access(ctx)
	if err != nil {
		return nil, err
	}
	if a.member == nil {
		return apigen.UpdateFamily404JSONResponse{NotFoundJSONResponse: notFound()}, nil
	}
	if !a.isOwner() {
		return apigen.UpdateFamily403JSONResponse{ForbiddenJSONResponse: forbidden()}, nil
	}
	name := trimName(req.Body.Name)
	if name == "" || len([]rune(name)) > 20 {
		return apigen.UpdateFamily400JSONResponse{BadRequestJSONResponse: apigen.BadRequestJSONResponse(errBody("bad_request", "家族の名前は1〜20文字で入力してください"))}, nil
	}
	if err := s.Store.RenameFamily(ctx, a.member.OrgID, name); err != nil {
		return nil, err
	}
	out, err := s.familyResponse(ctx, a)
	if err != nil {
		return nil, err
	}
	return apigen.UpdateFamily200JSONResponse(out), nil
}

func (s *Server) DeleteFamily(ctx context.Context, _ apigen.DeleteFamilyRequestObject) (apigen.DeleteFamilyResponseObject, error) {
	a, err := s.access(ctx)
	if err != nil {
		return nil, err
	}
	if a.member == nil {
		return apigen.DeleteFamily404JSONResponse{NotFoundJSONResponse: notFound()}, nil
	}
	if !a.isOwner() {
		return apigen.DeleteFamily403JSONResponse{ForbiddenJSONResponse: forbidden()}, nil
	}
	if err := s.Store.DeleteFamily(ctx, a.member.OrgID); err != nil {
		return nil, err
	}
	s.Log.Info("family deleted", "userId", a.user.ID)
	return apigen.DeleteFamily204Response{}, nil
}

// newInviteToken は招待のトークン（256ビットの乱数。URL で使える base64、43文字）と、DB に置くハッシュを返す。
func newInviteToken() (token, hash string, err error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", "", err
	}
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, hashToken(token), nil
}

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

func (s *Server) CreateFamilyInvite(ctx context.Context, _ apigen.CreateFamilyInviteRequestObject) (apigen.CreateFamilyInviteResponseObject, error) {
	a, err := s.access(ctx)
	if err != nil {
		return nil, err
	}
	if a.member == nil {
		return apigen.CreateFamilyInvite404JSONResponse{NotFoundJSONResponse: notFound()}, nil
	}
	if !a.isOwner() {
		return apigen.CreateFamilyInvite403JSONResponse{ForbiddenJSONResponse: forbidden()}, nil
	}
	token, hash, err := newInviteToken()
	if err != nil {
		return nil, err
	}
	inv, err := s.Store.CreateInvite(ctx, a.member.OrgID, a.user.ID, hash)
	if errors.Is(err, store.ErrFamilyFull) {
		return apigen.CreateFamilyInvite409JSONResponse(errBody("limit_exceeded", "家族の人数か、有効な招待の数が上限に達しています")), nil
	}
	if err != nil {
		return nil, err
	}
	// トークンはログに出さない（docs/07 3.5）
	s.Log.Info("family invite created", "userId", a.user.ID)
	return apigen.CreateFamilyInvite201JSONResponse{Token: token, ExpiresAt: inv.ExpiresAt}, nil
}

func (s *Server) LeaveFamily(ctx context.Context, _ apigen.LeaveFamilyRequestObject) (apigen.LeaveFamilyResponseObject, error) {
	a, err := s.access(ctx)
	if err != nil {
		return nil, err
	}
	if a.member == nil {
		return apigen.LeaveFamily404JSONResponse{NotFoundJSONResponse: notFound()}, nil
	}
	if a.isOwner() {
		return apigen.LeaveFamily409JSONResponse(errBody("owner_cannot_leave", "管理者は抜けられません。家族を削除してください")), nil
	}
	if err := s.Store.RemoveMember(ctx, *a.member); err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	return apigen.LeaveFamily204Response{}, nil
}

func (s *Server) RemoveFamilyMember(ctx context.Context, req apigen.RemoveFamilyMemberRequestObject) (apigen.RemoveFamilyMemberResponseObject, error) {
	a, err := s.access(ctx)
	if err != nil {
		return nil, err
	}
	if a.member == nil {
		return apigen.RemoveFamilyMember404JSONResponse{NotFoundJSONResponse: notFound()}, nil
	}
	if !a.isOwner() {
		return apigen.RemoveFamilyMember403JSONResponse{ForbiddenJSONResponse: forbidden()}, nil
	}
	if req.MemberId == a.member.MemberID {
		return apigen.RemoveFamilyMember409JSONResponse(errBody("cannot_remove_self", "自分は外せません")), nil
	}
	members, err := s.Store.ListMembers(ctx, a.member.OrgID)
	if err != nil {
		return nil, err
	}
	for _, m := range members {
		if m.MemberID == req.MemberId {
			if err := s.Store.RemoveMember(ctx, m); errors.Is(err, store.ErrNotFound) {
				break
			} else if err != nil {
				return nil, err
			}
			return apigen.RemoveFamilyMember204Response{}, nil
		}
	}
	return apigen.RemoveFamilyMember404JSONResponse{NotFoundJSONResponse: notFound()}, nil
}

func (s *Server) AcceptInvite(ctx context.Context, req apigen.AcceptInviteRequestObject) (apigen.AcceptInviteResponseObject, error) {
	a, err := s.access(ctx)
	if err != nil {
		return nil, err
	}
	if a.member != nil {
		return apigen.AcceptInvite409JSONResponse(errBody("in_family", "すでに家族に入っています")), nil
	}
	f, err := s.Store.AcceptInvite(ctx, a.user, hashToken(req.Body.Token))
	switch {
	case errors.Is(err, store.ErrInviteInvalid):
		return apigen.AcceptInvite410JSONResponse(errBody("invite_invalid", "この招待は使えません。招待した人に新しいリンクを作ってもらってください")), nil
	case errors.Is(err, store.ErrInFamily):
		return apigen.AcceptInvite409JSONResponse(errBody("in_family", "すでに家族に入っています")), nil
	case errors.Is(err, store.ErrFamilyFull):
		return apigen.AcceptInvite409JSONResponse(errBody("limit_exceeded", "家族の人数が上限に達しています")), nil
	case err != nil:
		return nil, err
	}
	m, err := s.Store.GetMembership(ctx, f.ID, a.user.ID)
	if err != nil {
		return nil, err
	}
	a.member = &m
	out, err := s.familyResponse(ctx, a)
	if err != nil {
		return nil, err
	}
	s.Log.Info("family joined", "userId", a.user.ID)
	return apigen.AcceptInvite200JSONResponse(out), nil
}

func (s *Server) MoveLocationToFamily(ctx context.Context, req apigen.MoveLocationToFamilyRequestObject) (apigen.MoveLocationToFamilyResponseObject, error) {
	a, err := s.access(ctx)
	if err != nil {
		return nil, err
	}
	// 移せるのは自分の個人の地点だけ（家族の地点や他人の地点は 404）
	l, err := s.Store.GetLocation(ctx, a.user.OwnerKey(), req.LocationId)
	if errors.Is(err, store.ErrNotFound) {
		return apigen.MoveLocationToFamily404JSONResponse{NotFoundJSONResponse: notFound()}, nil
	}
	if err != nil {
		return nil, err
	}
	if a.member == nil {
		return apigen.MoveLocationToFamily409JSONResponse(errBody("not_in_family", "家族に入っていません")), nil
	}
	n, err := s.Store.CountLocations(ctx, store.FamilyOwnerKey(a.member.OrgID))
	if err != nil {
		return nil, err
	}
	if n >= store.FamilyLocationLimit {
		return apigen.MoveLocationToFamily409JSONResponse(errBody("limit_exceeded", familyLimitMessage())), nil
	}
	moved, err := s.Store.MoveLocationToFamily(ctx, l, a.member.OrgID, a.user.ID)
	if errors.Is(err, store.ErrConflict) {
		return apigen.MoveLocationToFamily409JSONResponse(errBody("conflict", "ほかの画面で更新されています。読み込み直してください")), nil
	}
	if err != nil {
		return nil, err
	}
	al, err := s.toAPI(ctx, moved, a)
	if err != nil {
		return nil, err
	}
	return apigen.MoveLocationToFamily200JSONResponse(al), nil
}

// familyResponse は家族の情報。メンバーは家族に見せる名前だけを返し、メールアドレスや userId は返さない。
func (s *Server) familyResponse(ctx context.Context, a access) (apigen.Family, error) {
	f, err := s.Store.GetFamily(ctx, a.member.OrgID)
	if err != nil {
		return apigen.Family{}, err
	}
	members, err := s.Store.ListMembers(ctx, f.ID)
	if err != nil {
		return apigen.Family{}, err
	}
	n, err := s.Store.CountLocations(ctx, store.FamilyOwnerKey(f.ID))
	if err != nil {
		return apigen.Family{}, err
	}
	out := apigen.Family{
		Name: f.Name, Role: apigen.FamilyRole(a.member.Role), Members: make([]apigen.FamilyMember, 0, len(members)),
		MemberLimit: store.FamilyMemberLimit, LocationCount: n, LocationLimit: store.FamilyLocationLimit,
	}
	for _, m := range members {
		fm := apigen.FamilyMember{MemberId: m.MemberID, Role: apigen.FamilyRole(m.Role), IsMe: m.UserID == a.user.ID, JoinedAt: m.JoinedAt}
		u, err := s.Store.GetUser(ctx, m.UserID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return apigen.Family{}, err
		}
		if u.DisplayName != "" {
			name := u.DisplayName
			fm.DisplayName = &name
		}
		out.Members = append(out.Members, fm)
	}
	return out, nil
}

func familyLimitMessage() string {
	return fmt.Sprintf("家族の地点は %d 件までです", store.FamilyLocationLimit)
}
