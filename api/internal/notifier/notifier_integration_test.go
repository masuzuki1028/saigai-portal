//go:build integration

package notifier

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"testing"

	"github.com/masuzuki1028/saigai-portal/api/internal/auth"
	"github.com/masuzuki1028/saigai-portal/api/internal/matcher"
	"github.com/masuzuki1028/saigai-portal/api/internal/store"
	"github.com/masuzuki1028/saigai-portal/api/internal/store/storetest"
)

// 本物の store で、家族の地点の通知がメールの通知をオンにしているメンバー全員に届き、やり直しでは二度送らないこと（docs/12 6章）。
func TestFamilyNotificationWithStore(t *testing.T) {
	s := storetest.New(t)
	ctx := context.Background()
	users := map[string]store.User{}
	for _, name := range []string{"alice", "bob", "carol"} {
		u, err := s.ResolveUser(ctx, auth.Principal{Issuer: "local", Subject: name})
		if err != nil {
			t.Fatal(err)
		}
		users[name] = u
	}
	f, err := s.CreateFamily(ctx, users["alice"], "山田家")
	if err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"bob", "carol"} {
		hash := string(rune('a'+i)) + "-invite-hash"
		if _, err := s.CreateInvite(ctx, f.ID, users["alice"].ID, hash); err != nil {
			t.Fatal(err)
		}
		if _, err := s.AcceptInvite(ctx, users[name], hash); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetEmailEnabled(ctx, users["carol"].ID, false); err != nil {
		t.Fatal(err)
	}

	m := &fakeMailer{}
	n := &Notifier{Users: s, Directory: fakeDir{}, Mailer: m, Sent: s, AppBaseURL: "https://example.com", Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	job := familyJob()
	job.OwnerKey = store.FamilyOwnerKey(f.ID)
	for range 2 { // 2回目は SQS の再試行・matcher のやり直しの代わり
		if err := n.Handle(ctx, []matcher.Job{job}); err != nil {
			t.Fatal(err)
		}
	}
	got := m.to()
	slices.Sort(got)
	if want := []string{"alice@example.com", "bob@example.com"}; !slices.Equal(got, want) {
		t.Fatalf("宛先 = %v, want %v", got, want)
	}

	// 家族を削除したあとに届いた依頼は送らない
	if err := s.DeleteFamily(ctx, f.ID); err != nil {
		t.Fatal(err)
	}
	job.ItemID = "I2"
	if err := n.Handle(ctx, []matcher.Job{job}); err != nil {
		t.Fatal(err)
	}
	if len(m.sent) != 2 {
		t.Errorf("家族の削除のあとに送った: %v", m.to())
	}
}
