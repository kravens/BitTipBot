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
// fields back over the row or bump updated_at (username lookups order by
// updated_at desc).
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
	oldUpdatedAt := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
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
	if err := db.Model(&lnbits.User{}).Where("name = ?", "alice").
		UpdateColumn("updated_at", oldUpdatedAt).Error; err != nil {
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
	if !got.UpdatedAt.Equal(oldUpdatedAt) {
		t.Fatalf("updated_at changed: got %v, want %v", got.UpdatedAt, oldUpdatedAt)
	}
}

func TestGetUserBalanceSucceedsWhenDBWriteFails(t *testing.T) {
	lnbitsServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"id":"w1","name":"w","balance":42000}`))
	}))
	defer lnbitsServer.Close()

	db, err := gorm.Open(sqlite.Open("file::memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.Close() // force DB writes to fail

	bot := &TipBot{
		DB:     &Databases{Users: db},
		Client: lnbits.NewClient("", lnbitsServer.URL),
		Cache:  Cache{GoCacheStore: store.NewGoCache(gocache.New(time.Minute, time.Minute), nil)},
	}
	user := &lnbits.User{
		Name:     "alice",
		Telegram: &tb.User{ID: 1, Username: "alice"},
		Wallet:   lnbits.Wallet{ID: "w1", Inkey: "in"},
	}

	balance, err := bot.GetUserBalance(user)
	if err != nil {
		t.Fatalf("expected live balance lookup to succeed despite DB error, got: %v", err)
	}
	if balance != 42 {
		t.Fatalf("balance = %d, want 42", balance)
	}
	cached, err := bot.GetUserBalanceCached(user)
	if err != nil || cached != 42 {
		t.Fatalf("cached balance = %d (err=%v), want 42", cached, err)
	}
}
