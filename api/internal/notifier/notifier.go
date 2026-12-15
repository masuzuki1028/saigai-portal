// Package notifier は通知を送る（docs/05_system_architecture.md 3.2）。いまはメールのみ。
package notifier

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/masuzuki1028/saigai-portal/api/internal/auth"
	"github.com/masuzuki1028/saigai-portal/api/internal/domain"
	"github.com/masuzuki1028/saigai-portal/api/internal/logx"
	"github.com/masuzuki1028/saigai-portal/api/internal/matcher"
	"github.com/masuzuki1028/saigai-portal/api/internal/store"
)

// Mailer はメールを送る。本番は SES、ローカルは Mailpit（SMTP）。
type Mailer interface {
	Send(ctx context.Context, to, subject, body string) error
}

// Users は notifier が使う store の操作。
type Users interface {
	GetUser(ctx context.Context, id string) (store.User, error)
	// GetFamily・ListMembers は家族の地点の宛先を引く（docs/12 6章）
	GetFamily(ctx context.Context, orgID string) (store.Family, error)
	ListMembers(ctx context.Context, orgID string) ([]store.Member, error)
}

// SentLog は送った通知の記録。matcher のやり直しや SQS の再試行で同じ通知の依頼が届いても、二度送らない。
type SentLog interface {
	WasSent(ctx context.Context, locID, key string) (bool, error)
	MarkSent(ctx context.Context, locID, key string) error
}

type Notifier struct {
	Users     Users
	Directory auth.Directory
	Mailer    Mailer
	// Sent は送った通知の記録。nil なら記録せず、届いた依頼をすべて送る
	Sent SentLog
	// AppBaseURL は通知から開く画面の URL（例: http://localhost:3000）
	AppBaseURL string
	Log        *slog.Logger
}

// Handle は1つの地点への通知の依頼をまとめて、受け取る人ごとに1通のメールにする。
// 個人の地点は持ち主に、家族の地点はメールの通知をオンにしているメンバー全員に送る（docs/12 D3）。
// メール通知をオフにしている利用者には送らない。
func (n *Notifier) Handle(ctx context.Context, jobs []matcher.Job) error {
	if len(jobs) == 0 {
		return nil
	}
	owner := jobs[0].OwnerKey
	if userID := store.UserIDFromOwnerKey(owner); userID != "" {
		return n.send(ctx, jobs, recipient{userID: userID})
	}
	orgID := store.OrgIDFromOwnerKey(owner)
	if orgID == "" {
		return nil
	}
	f, err := n.Users.GetFamily(ctx, orgID)
	if errors.Is(err, store.ErrNotFound) {
		return nil // 家族が削除された
	}
	if err != nil {
		return err
	}
	if f.Type != "family" {
		return nil // 組織の通知チャネルは Phase 3
	}
	members, err := n.Users.ListMembers(ctx, orgID)
	if err != nil {
		return err
	}
	// 1人に送れなくても、ほかのメンバーには送る。失敗があればまとめて返し、SQS の再試行で送れなかった人にだけ送り直す
	// （送った人は受け取る人ごとの記録で外す）
	var errs []error
	for _, m := range members {
		if err := n.send(ctx, jobs, recipient{userID: m.UserID, family: f.Name, perUser: true}); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// recipient は通知を受け取る人。家族の地点では、送った記録を受け取る人ごとに持つ（perUser）。
type recipient struct {
	userID string
	// family は家族の地点のときの家族の名前（件名・本文に入れる）
	family  string
	perUser bool
}

func (n *Notifier) send(ctx context.Context, jobs []matcher.Job, r recipient) error {
	jobs, err := n.unsent(ctx, jobs, r)
	if err != nil || len(jobs) == 0 {
		return err
	}
	j := jobs[0]
	u, err := n.Users.GetUser(ctx, r.userID)
	if errors.Is(err, store.ErrNotFound) {
		return nil // 退会済み
	}
	if err != nil {
		return err
	}
	if !u.EmailEnabled {
		return nil
	}
	to, err := n.Directory.Email(ctx, u.Principal())
	if errors.Is(err, auth.ErrNoEmail) {
		n.Log.Warn("確認済みのメールアドレスがないため通知しません", "locationId", j.LocationID)
		return nil
	}
	if err != nil {
		return fmt.Errorf("lookup email: %w", err)
	}
	titles := make([]string, 0, len(jobs))
	var lines strings.Builder
	for _, x := range jobs {
		titles = append(titles, statusLabel(x.Status, x.Title))
		fmt.Fprintf(&lines, "■ %s\n%s\n\n", statusLabel(x.Status, x.Title), x.Summary)
	}
	place, where := oneLine(j.LocationName), oneLine(j.LocationName)
	if r.family != "" {
		place = fmt.Sprintf("%s（%s）", oneLine(j.LocationName), oneLine(r.family))
		where = fmt.Sprintf("家族「%s」の地点 %s", oneLine(r.family), oneLine(j.LocationName))
	}
	subject := fmt.Sprintf("【saigai-timeline】%s: %s", place, strings.Join(titles, "、"))
	body := fmt.Sprintf(`%s の周辺で、次の情報が出ています。

%s発表: %s
タイムラインを見る: %s/app/location?id=%s

出典: 気象庁
このメールは補助的な情報です。避難の判断は、自治体・気象庁の公式情報に従ってください。
通知の設定: %s/app/settings/notifications
`, where, lines.String(), j.IssuedAt.In(jst).Format("2006年1月2日 15:04"), n.AppBaseURL, j.LocationID, n.AppBaseURL)
	if err := n.Mailer.Send(ctx, to, subject, body); err != nil {
		return err
	}
	n.markSent(ctx, jobs, r)
	n.Log.Info("notified", "locationId", j.LocationID, "jobs", len(jobs), "to", logx.MaskEmail(to))
	return nil
}

// SendTest はテスト通知を送る。
func (n *Notifier) SendTest(ctx context.Context, u store.User) error {
	to, err := n.Directory.Email(ctx, u.Principal())
	if err != nil {
		return fmt.Errorf("lookup email: %w", err)
	}
	return n.Mailer.Send(ctx, to, "【saigai-timeline】テスト通知", fmt.Sprintf(`これはテスト通知です。災害の情報が出たときは、このアドレスに届きます。

通知の設定: %s/app/settings/notifications
`, n.AppBaseURL))
}

func statusLabel(s domain.ItemStatus, title string) string {
	switch s {
	case domain.StatusCancelled:
		return "【取消】" + title
	case domain.StatusCorrected:
		return title + "（訂正）"
	case domain.StatusContinued:
		return title + "（レベルが変わりました）"
	default:
		return title
	}
}

// oneLine は件名に改行が入らないようにする（メールヘッダーインジェクション対策）。
func oneLine(s string) string {
	return strings.NewReplacer("\r", " ", "\n", " ").Replace(s)
}

// sentKey は通知を見分けるキー。同じ項目でも、取消・訂正などの通知は別の通知として扱う。
// 家族の地点は受け取る人ごとに記録する（<status>:<itemId>:<userId>。docs/12 6章）。個人の地点は受け取る人が1人なので
// 今までどおり <status>:<itemId> にする（古い版の記録と互換）。
// 項目の ID のない依頼（古い版の matcher が送ったもの）は記録しない
func sentKey(j matcher.Job, r recipient) string {
	if j.ItemID == "" {
		return ""
	}
	k := string(j.Status) + ":" + j.ItemID
	if r.perUser {
		k += ":" + r.userID
	}
	return k
}

// unsent は、まだ送っていない依頼だけを返す。
func (n *Notifier) unsent(ctx context.Context, jobs []matcher.Job, r recipient) ([]matcher.Job, error) {
	if n.Sent == nil {
		return jobs, nil
	}
	out := jobs[:0:0]
	for _, j := range jobs {
		if k := sentKey(j, r); k != "" {
			sent, err := n.Sent.WasSent(ctx, j.LocationID, k)
			if err != nil {
				return nil, fmt.Errorf("sent log: %w", err)
			}
			if sent {
				n.Log.Info("送信済みの通知のため送りません", "locationId", j.LocationID, "itemId", j.ItemID, "status", j.Status)
				continue
			}
		}
		out = append(out, j)
	}
	return out, nil
}

// markSent は送った通知を記録する。記録に失敗しても、メールは送れているため再試行しない
// （再試行すると同じメールをもう一度送ってしまう）。
func (n *Notifier) markSent(ctx context.Context, jobs []matcher.Job, r recipient) {
	if n.Sent == nil {
		return
	}
	for _, j := range jobs {
		if k := sentKey(j, r); k != "" {
			if err := n.Sent.MarkSent(ctx, j.LocationID, k); err != nil {
				n.Log.Warn("送った通知を記録できませんでした", "locationId", j.LocationID, "itemId", j.ItemID, "err", err)
			}
		}
	}
}
