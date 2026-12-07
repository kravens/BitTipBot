package telegram

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/LightningTipBot/LightningTipBot/internal/lnbits"
	"github.com/eko/gocache/store"
	gocache "github.com/patrickmn/go-cache"
	tb "gopkg.in/lightningtipbot/telebot.v3"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// GetUserBalance gets old copies of a user (stored in invoice events,
// faucets, tickets). Refreshing the balance must not write their other
// fields back over the row.
func TestGetUserBalanceWritesOnlyBalance(t *testing.T) {
	lnbitsServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"id":"w1","name":"w","balance":21000}`))
	}))
	defer lnbitsServer.Close()

	db, err := gorm.Open(sqlite.Open("file::memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&lnbits.User{}); err != nil {
		t.Fatal(err)
	}
	current := &lnbits.User{
		ID:       "u1",
		Name:     "alice",
		Telegram: &tb.User{ID: 1, Username: "new_name"},
		Wallet:   lnbits.Wallet{ID: "w1", Inkey: "in", Adminkey: "admin"},
		StateKey: 0,
		UUID:     "uuid", AnonID: "anon", AnonIDSha256: "sha",
	}
	if err := db.Create(current).Error; err != nil {
		t.Fatal(err)
	}

	bot := &TipBot{
		DB:     &Databases{Users: db},
		Client: lnbits.NewClient("", lnbitsServer.URL),
		Cache:  Cache{GoCacheStore: store.NewGoCache(gocache.New(time.Minute, time.Minute), nil)},
	}
	stale := *current
	stale.Telegram = &tb.User{ID: 1, Username: "old_name"}
	stale.StateKey = lnbits.UserStateConfirmPayment

	balance, err := bot.GetUserBalance(&stale)
	if err != nil {
		t.Fatal(err)
	}
	if balance != 21 {
		t.Fatalf("balance = %d, want 21", balance)
	}
	got := &lnbits.User{Name: "alice"}
	if err := db.First(got).Error; err != nil {
		t.Fatal(err)
	}
	if got.Telegram.Username != "new_name" || got.StateKey != 0 {
		t.Fatalf("stale copy written back: username=%q state=%d", got.Telegram.Username, got.StateKey)
	}
	if got.Wallet.Balance != 21000 {
		t.Fatalf("stored balance = %d, want 21000", got.Wallet.Balance)
	}
}

func TestNormalizeNostrPubkey(t *testing.T) {
	valid := "3BF0C63FCB93463407AF97A5E5EE64FA883D107EF9E558472C4EB9AAAEFA459D"
	if got, ok := normalizeNostrPubkey(valid); !ok || got != "3bf0c63fcb93463407af97a5e5ee64fa883d107ef9e558472c4eb9aaaefa459d" {
		t.Fatalf("valid key rejected or not lowercased: %q %v", got, ok)
	}
	for _, bad := range []string{
		"",
		"abc",
		valid[:63],
		valid + "00",
		`3bf0c63fcb93463407af97a5e5ee64fa883d107ef9e558472c4eb9aaaefa45","x":"`,
		"zzf0c63fcb93463407af97a5e5ee64fa883d107ef9e558472c4eb9aaaefa459d",
	} {
		if _, ok := normalizeNostrPubkey(bad); ok {
			t.Errorf("accepted %q", bad)
		}
	}
}
