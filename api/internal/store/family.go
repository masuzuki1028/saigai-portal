package store

import (
	"context"
	"errors"
	"sort"
	"strconv"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/oklog/ulid/v2"
)

// 家族の上限（docs/12_family_sharing.md D5）。
const (
	FamilyMemberLimit   = 10
	FamilyLocationLimit = 5
	FamilyInviteLimit   = 5
	// InviteTTL は招待の有効期限（D4）。
	InviteTTL = 72 * time.Hour
)

// 家族のメンバーの役割（docs/12 1.1）。
const (
	RoleOwner  = "owner"
	RoleMember = "member"
)

var (
	// ErrInFamily は、すでに家族に入っている（1人1家族。D1）。
	ErrInFamily = errors.New("already in a family")
	// ErrFamilyFull は、メンバーか招待の上限に達している。
	ErrFamilyFull = errors.New("family is full")
	// ErrInviteInvalid は、使用済み・期限切れ・存在しない招待（区別しない）。
	ErrInviteInvalid = errors.New("invite is invalid")
)

// Family は家族グループ（docs/04 の Organization の type=family）。
type Family struct {
	ID          string    `dynamodbav:"orgId"`
	Name        string    `dynamodbav:"name"`
	Type        string    `dynamodbav:"type"`
	MemberCount int       `dynamodbav:"memberCount"`
	CreatedBy   string    `dynamodbav:"createdBy"`
	CreatedAt   time.Time `dynamodbav:"createdAt"`
	WrittenBy   string    `dynamodbav:"writtenBy"`
}

// Member は家族のメンバー（Membership）。所属の正はこの項目で、User の familyId は目印にすぎない。
type Member struct {
	OrgID string `dynamodbav:"orgId"`
	// UserID は外に出さない。画面とのやり取りには MemberID を使う
	UserID    string    `dynamodbav:"userId"`
	MemberID  string    `dynamodbav:"memberId"`
	Role      string    `dynamodbav:"role"`
	InvitedBy string    `dynamodbav:"invitedBy,omitempty"`
	JoinedAt  time.Time `dynamodbav:"joinedAt"`
	WrittenBy string    `dynamodbav:"writtenBy"`
}

func orgPK(id string) string        { return "ORG#" + id }
func memberSK(userID string) string { return "MEMBER#" + userID }
func invitePK(hash string) string   { return "INVITE#" + hash }

// FamilyOwnerKey は家族の地点の所有者のキー（OWNER#O#<orgId>）。
func FamilyOwnerKey(orgID string) string { return "OWNER#O#" + orgID }

func (s *Store) memberItem(m Member) (map[string]types.AttributeValue, error) {
	item, err := attributevalue.MarshalMap(m)
	if err != nil {
		return nil, err
	}
	item["PK"] = &types.AttributeValueMemberS{Value: orgPK(m.OrgID)}
	item["SK"] = &types.AttributeValueMemberS{Value: memberSK(m.UserID)}
	// 利用者が所属する組織の一覧（docs/04 アクセスパターン #3）
	item["GSI1PK"] = &types.AttributeValueMemberS{Value: userPK(m.UserID)}
	item["GSI1SK"] = &types.AttributeValueMemberS{Value: orgPK(m.OrgID)}
	return item, nil
}

// setFamilyID は User の目印（familyId）を付ける。すでに付いていれば失敗させる（1人1家族）。
func (s *Store) setFamilyID(userID, orgID string) types.TransactWriteItem {
	return types.TransactWriteItem{Update: &types.Update{
		TableName:           &s.Tables.App,
		Key:                 key(userPK(userID), "PROFILE"),
		UpdateExpression:    aws.String("SET familyId = :o, writtenBy = :w"),
		ConditionExpression: aws.String("attribute_exists(PK) AND attribute_not_exists(familyId)"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":o": &types.AttributeValueMemberS{Value: orgID},
			":w": &types.AttributeValueMemberS{Value: s.WrittenBy},
		},
	}}
}

// clearFamilyID は User の目印を外す。プロフィールがなければ失敗させる（UpdateItem で空のプロフィールを作らない）。
func (s *Store) clearFamilyID(userID string) types.TransactWriteItem {
	return types.TransactWriteItem{Update: &types.Update{
		TableName:                 &s.Tables.App,
		Key:                       key(userPK(userID), "PROFILE"),
		UpdateExpression:          aws.String("REMOVE familyId SET writtenBy = :w"),
		ConditionExpression:       aws.String("attribute_exists(PK)"),
		ExpressionAttributeValues: map[string]types.AttributeValue{":w": &types.AttributeValueMemberS{Value: s.WrittenBy}},
	}}
}

func (s *Store) addMemberCount(orgID string, delta int, limit int) types.TransactWriteItem {
	u := &types.Update{
		TableName:        &s.Tables.App,
		Key:              key(orgPK(orgID), "META"),
		UpdateExpression: aws.String("ADD memberCount :d SET writtenBy = :w"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":d": &types.AttributeValueMemberN{Value: strconv.Itoa(delta)},
			":w": &types.AttributeValueMemberS{Value: s.WrittenBy},
		},
		ConditionExpression: aws.String("attribute_exists(PK)"),
	}
	if limit > 0 {
		u.ConditionExpression = aws.String("attribute_exists(PK) AND memberCount < :max")
		u.ExpressionAttributeValues[":max"] = &types.AttributeValueMemberN{Value: strconv.Itoa(limit)}
	}
	return types.TransactWriteItem{Update: u}
}

// cancelledAt は、トランザクションの index 番目の項目の条件が満たされなかったか。
func cancelledAt(err error, index int) bool {
	var tc *types.TransactionCanceledException
	if !errors.As(err, &tc) || index >= len(tc.CancellationReasons) {
		return false
	}
	return aws.ToString(tc.CancellationReasons[index].Code) == "ConditionalCheckFailed"
}

// CreateFamily は家族を作り、作った人を owner にする。
func (s *Store) CreateFamily(ctx context.Context, u User, name string) (Family, error) {
	now := s.Now().UTC()
	f := Family{ID: ulid.Make().String(), Name: name, Type: "family", MemberCount: 1, CreatedBy: u.ID, CreatedAt: now, WrittenBy: s.WrittenBy}
	meta, err := attributevalue.MarshalMap(f)
	if err != nil {
		return Family{}, err
	}
	meta["PK"] = &types.AttributeValueMemberS{Value: orgPK(f.ID)}
	meta["SK"] = &types.AttributeValueMemberS{Value: "META"}
	member, err := s.memberItem(Member{OrgID: f.ID, UserID: u.ID, MemberID: ulid.Make().String(), Role: RoleOwner, JoinedAt: now, WrittenBy: s.WrittenBy})
	if err != nil {
		return Family{}, err
	}
	_, err = s.DB.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{TransactItems: []types.TransactWriteItem{
		{Put: &types.Put{TableName: &s.Tables.App, Item: meta, ConditionExpression: aws.String("attribute_not_exists(PK)")}},
		{Put: &types.Put{TableName: &s.Tables.App, Item: member}},
		s.setFamilyID(u.ID, f.ID),
	}})
	if cancelledAt(err, 2) {
		return Family{}, ErrInFamily
	}
	return f, err
}

// GetFamily は家族を取得する。
func (s *Store) GetFamily(ctx context.Context, orgID string) (Family, error) {
	out, err := s.DB.GetItem(ctx, &dynamodb.GetItemInput{TableName: &s.Tables.App, Key: key(orgPK(orgID), "META"), ConsistentRead: aws.Bool(true)})
	if err != nil {
		return Family{}, err
	}
	if out.Item == nil {
		return Family{}, ErrNotFound
	}
	var f Family
	err = attributevalue.UnmarshalMap(out.Item, &f)
	return f, err
}

// RenameFamily は家族の名前を変える。
func (s *Store) RenameFamily(ctx context.Context, orgID, name string) error {
	_, err := s.DB.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:                &s.Tables.App,
		Key:                      key(orgPK(orgID), "META"),
		UpdateExpression:         aws.String("SET #n = :n, writtenBy = :w"),
		ConditionExpression:      aws.String("attribute_exists(PK)"),
		ExpressionAttributeNames: map[string]string{"#n": "name"},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":n": &types.AttributeValueMemberS{Value: name},
			":w": &types.AttributeValueMemberS{Value: s.WrittenBy},
		},
	})
	if isConditionFailed(err) {
		return ErrNotFound
	}
	return err
}

// GetMembership は利用者の所属を取得する。所属していなければ ErrNotFound。
func (s *Store) GetMembership(ctx context.Context, orgID, userID string) (Member, error) {
	out, err := s.DB.GetItem(ctx, &dynamodb.GetItemInput{TableName: &s.Tables.App, Key: key(orgPK(orgID), memberSK(userID)), ConsistentRead: aws.Bool(true)})
	if err != nil {
		return Member{}, err
	}
	if out.Item == nil {
		return Member{}, ErrNotFound
	}
	var m Member
	err = attributevalue.UnmarshalMap(out.Item, &m)
	return m, err
}

// ListMembers は家族のメンバーを、参加した順に返す。
func (s *Store) ListMembers(ctx context.Context, orgID string) ([]Member, error) {
	var out []Member
	if err := s.queryPrefix(ctx, orgPK(orgID), "MEMBER#", &out); err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].JoinedAt.Before(out[j].JoinedAt) })
	return out, nil
}

func (s *Store) queryPrefix(ctx context.Context, pk, skPrefix string, out any) error {
	p := dynamodb.NewQueryPaginator(s.DB, &dynamodb.QueryInput{
		TableName:              &s.Tables.App,
		KeyConditionExpression: aws.String("PK = :pk AND begins_with(SK, :sk)"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":pk": &types.AttributeValueMemberS{Value: pk},
			":sk": &types.AttributeValueMemberS{Value: skPrefix},
		},
		ConsistentRead: aws.Bool(true),
	})
	var items []map[string]types.AttributeValue
	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return err
		}
		items = append(items, page.Items...)
	}
	return attributevalue.UnmarshalListOfMaps(items, out)
}

// Invite は家族への招待。トークンそのものは保存せず、ハッシュをキーにする。
type Invite struct {
	OrgID     string    `dynamodbav:"orgId"`
	CreatedBy string    `dynamodbav:"createdBy"`
	ExpiresAt time.Time `dynamodbav:"expiresAt"`
	WrittenBy string    `dynamodbav:"writtenBy"`
}

// CreateInvite は招待を作る。トークンで引く項目（INVITE#<hash>）と、家族ごとに数えるための項目
// （ORG#<orgId> / INVITE#<hash>）の2つを書く。どちらも期限が来たら TTL で消える。
func (s *Store) CreateInvite(ctx context.Context, orgID, createdBy, tokenHash string) (Invite, error) {
	now := s.Now().UTC()
	f, err := s.GetFamily(ctx, orgID)
	if err != nil {
		return Invite{}, err
	}
	var pending []Invite
	if err := s.queryPrefix(ctx, orgPK(orgID), "INVITE#", &pending); err != nil {
		return Invite{}, err
	}
	active := 0
	for _, in := range pending {
		if in.ExpiresAt.After(now) {
			active++
		}
	}
	if active >= FamilyInviteLimit || f.MemberCount+active >= FamilyMemberLimit {
		return Invite{}, ErrFamilyFull
	}
	inv := Invite{OrgID: orgID, CreatedBy: createdBy, ExpiresAt: now.Add(InviteTTL), WrittenBy: s.WrittenBy}
	item, err := attributevalue.MarshalMap(inv)
	if err != nil {
		return Invite{}, err
	}
	item["ttl"] = &types.AttributeValueMemberN{Value: strconv.FormatInt(inv.ExpiresAt.Unix(), 10)}
	byToken := clone(item)
	byToken["PK"] = &types.AttributeValueMemberS{Value: invitePK(tokenHash)}
	byToken["SK"] = &types.AttributeValueMemberS{Value: "META"}
	byOrg := clone(item)
	byOrg["PK"] = &types.AttributeValueMemberS{Value: orgPK(orgID)}
	byOrg["SK"] = &types.AttributeValueMemberS{Value: invitePK(tokenHash)}
	_, err = s.DB.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{TransactItems: []types.TransactWriteItem{
		{Put: &types.Put{TableName: &s.Tables.App, Item: byToken, ConditionExpression: aws.String("attribute_not_exists(PK)")}},
		{Put: &types.Put{TableName: &s.Tables.App, Item: byOrg}},
	}})
	return inv, err
}

func clone(m map[string]types.AttributeValue) map[string]types.AttributeValue {
	out := make(map[string]types.AttributeValue, len(m)+2)
	for k, v := range m {
		out[k] = v
	}
	return out
}

// AcceptInvite は招待を使って家族に入る。招待は条件付きで消すため、同じ招待で2人は入れない。
func (s *Store) AcceptInvite(ctx context.Context, u User, tokenHash string) (Family, error) {
	now := s.Now().UTC()
	out, err := s.DB.GetItem(ctx, &dynamodb.GetItemInput{TableName: &s.Tables.App, Key: key(invitePK(tokenHash), "META"), ConsistentRead: aws.Bool(true)})
	if err != nil {
		return Family{}, err
	}
	if out.Item == nil {
		return Family{}, ErrInviteInvalid
	}
	var inv Invite
	if err := attributevalue.UnmarshalMap(out.Item, &inv); err != nil {
		return Family{}, err
	}
	if !inv.ExpiresAt.After(now) {
		return Family{}, ErrInviteInvalid // TTL で消える前の、期限切れの招待
	}
	if u.FamilyID != "" {
		return Family{}, ErrInFamily
	}
	member, err := s.memberItem(Member{OrgID: inv.OrgID, UserID: u.ID, MemberID: ulid.Make().String(), Role: RoleMember, InvitedBy: inv.CreatedBy, JoinedAt: now, WrittenBy: s.WrittenBy})
	if err != nil {
		return Family{}, err
	}
	_, err = s.DB.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{TransactItems: []types.TransactWriteItem{
		{Delete: &types.Delete{TableName: &s.Tables.App, Key: key(invitePK(tokenHash), "META"), ConditionExpression: aws.String("attribute_exists(PK)")}},
		{Delete: &types.Delete{TableName: &s.Tables.App, Key: key(orgPK(inv.OrgID), invitePK(tokenHash))}},
		{Put: &types.Put{TableName: &s.Tables.App, Item: member, ConditionExpression: aws.String("attribute_not_exists(PK)")}},
		s.setFamilyID(u.ID, inv.OrgID),
		s.addMemberCount(inv.OrgID, 1, FamilyMemberLimit),
	}})
	switch {
	case cancelledAt(err, 0):
		return Family{}, ErrInviteInvalid // 同時に別の人が使った
	case cancelledAt(err, 2), cancelledAt(err, 3):
		return Family{}, ErrInFamily
	case cancelledAt(err, 4):
		return Family{}, ErrFamilyFull // 上限に達した、または家族が削除された
	case err != nil:
		return Family{}, err
	}
	return s.GetFamily(ctx, inv.OrgID)
}

// RemoveMember はメンバーを家族から外す（抜ける・外される・退会のとき）。owner は外さない（引き継ぐか家族を削除する）。
func (s *Store) RemoveMember(ctx context.Context, m Member) error {
	_, err := s.DB.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{TransactItems: []types.TransactWriteItem{
		{Delete: &types.Delete{
			TableName: &s.Tables.App, Key: key(orgPK(m.OrgID), memberSK(m.UserID)),
			ConditionExpression:       aws.String("#r = :member"),
			ExpressionAttributeNames:  map[string]string{"#r": "role"},
			ExpressionAttributeValues: map[string]types.AttributeValue{":member": &types.AttributeValueMemberS{Value: RoleMember}},
		}},
		s.clearFamilyID(m.UserID),
		s.addMemberCount(m.OrgID, -1, 0),
	}})
	if isConditionFailed(err) {
		return ErrNotFound
	}
	return err
}

// LeaveAsOwner は owner が退会するとき、一番前から参加しているメンバーに owner を引き継いでから抜ける（docs/12 D6）。
// ほかにメンバーがいなければ家族を削除する。
func (s *Store) LeaveAsOwner(ctx context.Context, owner Member) error {
	members, err := s.ListMembers(ctx, owner.OrgID)
	if err != nil {
		return err
	}
	var next *Member
	for i := range members {
		if members[i].UserID != owner.UserID {
			next = &members[i]
			break
		}
	}
	if next == nil {
		return s.DeleteFamily(ctx, owner.OrgID)
	}
	_, err = s.DB.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{TransactItems: []types.TransactWriteItem{
		{Update: &types.Update{
			TableName: &s.Tables.App, Key: key(orgPK(owner.OrgID), memberSK(next.UserID)),
			UpdateExpression:          aws.String("SET #r = :owner, writtenBy = :w"),
			ConditionExpression:       aws.String("attribute_exists(PK)"),
			ExpressionAttributeNames:  map[string]string{"#r": "role"},
			ExpressionAttributeValues: map[string]types.AttributeValue{":owner": &types.AttributeValueMemberS{Value: RoleOwner}, ":w": &types.AttributeValueMemberS{Value: s.WrittenBy}},
		}},
		{Delete: &types.Delete{TableName: &s.Tables.App, Key: key(orgPK(owner.OrgID), memberSK(owner.UserID))}},
		s.clearFamilyID(owner.UserID),
		s.addMemberCount(owner.OrgID, -1, 0),
	}})
	return err
}

// DeleteFamily は家族と、家族の地点・タイムライン・招待・メンバーの所属をすべて消す。
// 途中で失敗しても、もう一度呼べば最後まで消える（家族の情報は最後に消す）。
func (s *Store) DeleteFamily(ctx context.Context, orgID string) error {
	locs, err := s.ListLocations(ctx, FamilyOwnerKey(orgID))
	if err != nil {
		return err
	}
	for _, l := range locs {
		if err := s.DeleteLocation(ctx, l); err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		if err := s.DeleteTimeline(ctx, l.ID); err != nil {
			return err
		}
	}
	var invites []struct {
		SK string `dynamodbav:"SK"`
	}
	if err := s.queryPrefix(ctx, orgPK(orgID), "INVITE#", &invites); err != nil {
		return err
	}
	for _, in := range invites {
		_, err := s.DB.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{TransactItems: []types.TransactWriteItem{
			{Delete: &types.Delete{TableName: &s.Tables.App, Key: key(in.SK, "META")}},
			{Delete: &types.Delete{TableName: &s.Tables.App, Key: key(orgPK(orgID), in.SK)}},
		}})
		if err != nil {
			return err
		}
	}
	members, err := s.ListMembers(ctx, orgID)
	if err != nil {
		return err
	}
	for _, m := range members {
		// 目印を先に外す（所属を先に消すと、途中で失敗したときに目印だけが残る）
		if err := s.ClearFamilyIDIfMatches(ctx, m.UserID, orgID); err != nil {
			return err
		}
		if _, err := s.DB.DeleteItem(ctx, &dynamodb.DeleteItemInput{TableName: &s.Tables.App, Key: key(orgPK(orgID), memberSK(m.UserID))}); err != nil {
			return err
		}
	}
	_, err = s.DB.DeleteItem(ctx, &dynamodb.DeleteItemInput{TableName: &s.Tables.App, Key: key(orgPK(orgID), "META")})
	return err
}

// ClearFamilyIDIfMatches は、目印がこの家族を指しているときだけ外す。プロフィールがない（退会済み）か、
// 別の家族を指していれば何もしない（UpdateItem は項目がないと作ってしまうため、条件で防ぐ）。
func (s *Store) ClearFamilyIDIfMatches(ctx context.Context, userID, orgID string) error {
	_, err := s.DB.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:           &s.Tables.App,
		Key:                 key(userPK(userID), "PROFILE"),
		UpdateExpression:    aws.String("REMOVE familyId SET writtenBy = :w"),
		ConditionExpression: aws.String("familyId = :o"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":o": &types.AttributeValueMemberS{Value: orgID},
			":w": &types.AttributeValueMemberS{Value: s.WrittenBy},
		},
	})
	if isConditionFailed(err) {
		return nil
	}
	return err
}

// MoveLocationToFamily は個人の地点を家族の地点に移す（docs/12 D2）。地点の ID は変えないため、
// タイムラインと、暗号化した座標・住所（AAD は地点の ID）はそのまま使える。
func (s *Store) MoveLocationToFamily(ctx context.Context, l Location, orgID, by string) (Location, error) {
	moved := l
	moved.OwnerKey = FamilyOwnerKey(orgID)
	moved.CreatedBy = by
	moved.Version = l.Version + 1
	moved.UpdatedAt = s.Now().UTC()
	moved.WrittenBy = s.WrittenBy
	item, err := s.marshalLocation(moved)
	if err != nil {
		return Location{}, err
	}
	areas, err := s.areaPut(moved) // 逆引きは同じキーで、所有者だけを書き換える
	if err != nil {
		return Location{}, err
	}
	tx := append([]types.TransactWriteItem{
		{Delete: &types.Delete{
			TableName: &s.Tables.App, Key: key(l.OwnerKey, locSK(l.ID)),
			ConditionExpression:       aws.String("version = :v"),
			ExpressionAttributeValues: map[string]types.AttributeValue{":v": &types.AttributeValueMemberN{Value: itoa(l.Version)}},
		}},
		{Put: &types.Put{TableName: &s.Tables.App, Item: item, ConditionExpression: aws.String("attribute_not_exists(PK)")}},
	}, areas...)
	_, err = s.DB.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{TransactItems: tx})
	if isConditionFailed(err) {
		return Location{}, ErrConflict
	}
	return moved, err
}
