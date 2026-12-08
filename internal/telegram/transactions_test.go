package telegram

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LightningTipBot/LightningTipBot/internal/lnbits"
	"github.com/eko/gocache/store"
	gocache "github.com/patrickmn/go-cache"
	tb "gopkg.in/lightningtipbot/telebot.v3"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestFormatPaymentTime(t *testing.T) {
	for in, want := range map[string]string{
		"2026-11-16T10:20:30.123456Z":      "16 Nov 26 10:20",
		"2026-11-16T10:20:30Z":             "16 Nov 26 10:20",
		"2026-11-16T12:20:30.123456+02:00": "16 Nov 26 10:20",
		"2026-11-16T10:20:30.123456":       "16 Nov 26 10:20",
		"2026-11-16 10:20:30.123456":       "16 Nov 26 10:20",
		"2026-11-16 12:20:30+02:00":        "16 Nov 26 10:20",
		"garbage":                          "garbage",
		"gar`bage":                         "garbage",
	} {
		if got := formatPaymentTime(in); got != want {
			t.Errorf("formatPaymentTime(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPaging(t *testing.T) {
	for _, c := range []struct{ n, pages int }{{0, 1}, {1, 1}, {9, 1}, {10, 1}, {11, 2}, {60, 6}} {
		if got := pageCount(c.n, 10); got != c.pages {
			t.Errorf("pageCount(%d, 10) = %d, want %d", c.n, got, c.pages)
		}
		// every transaction shows exactly once across the pages
		next := 0
		for page := 0; page < pageCount(c.n, 10); page++ {
			start, end := pageBounds(c.n, page, 10)
			if start != next || end < start || end-start > 10 {
				t.Errorf("pageBounds(%d, %d, 10) = [%d, %d), want start %d", c.n, page, start, end, next)
			}
			next = end
		}
		if next != c.n {
			t.Errorf("n=%d: pages cover %d transactions", c.n, next)
		}
	}
	if start, end := pageBounds(25, 7, 10); start != 0 || end != 10 {
		t.Errorf("out-of-range page = [%d, %d), want [0, 10)", start, end)
	}
}

func TestSendTransactionSucceedsWhenPostPaymentBalanceRefreshFails(t *testing.T) {
	var walletCalls int32
	lnbitsServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/wallet":
			if atomic.AddInt32(&walletCalls, 1) == 1 {
				w.Write([]byte(`{"id":"w_from","name":"from","balance":100000}`))
				return
			}
			// Fail all post-payment balance refreshes.
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte(`{"detail":"lnbits temporary failure"}`))
		case "/api/v1/payments":
			w.Write([]byte(`{"payment_hash":"abc123","payment_request":"lnbc100n1test"}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer lnbitsServer.Close()

	db, err := gorm.Open(sqlite.Open("file::memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&lnbits.User{}); err != nil {
		t.Fatal(err)
	}

	bot := &TipBot{
		DB:     &Databases{Users: db},
		Client: lnbits.NewClient("", lnbitsServer.URL),
		Cache:  Cache{GoCacheStore: store.NewGoCache(gocache.New(time.Minute, time.Minute), nil)},
	}
	from := &lnbits.User{
		ID: "u1", Name: "1",
		Telegram: &tb.User{ID: 1, Username: "alice"},
		Wallet:   lnbits.Wallet{ID: "w_from", Inkey: "in1", Adminkey: "adm1"},
	}
	to := &lnbits.User{
		ID: "u2", Name: "2",
		Telegram: &tb.User{ID: 2, Username: "bob"},
		Wallet:   lnbits.Wallet{ID: "w_to", Inkey: "in2", Adminkey: "adm2"},
	}

	tx := NewTransaction(bot, from, to, 21)
	ok, err := tx.SendTransaction(bot, from, to, 21, "test")
	if !ok || err != nil {
		t.Fatalf("SendTransaction = (%v, %v), want (true, nil)", ok, err)
	}
	if atomic.LoadInt32(&walletCalls) != 3 {
		t.Fatalf("walletCalls = %d, want 3 (1 pre-check + 2 post-refreshes)", walletCalls)
	}
}

func TestTransactionSendDoesNotPanicWhenLogSaveFails(t *testing.T) {
	lnbitsServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/wallet":
			w.Write([]byte(`{"id":"w_from","name":"from","balance":100000}`))
		case "/api/v1/payments":
			w.Write([]byte(`{"payment_hash":"abc123","payment_request":"lnbc100n1test"}`))
		}
	}))
	defer lnbitsServer.Close()

	usersDB, err := gorm.Open(sqlite.Open("file::memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := usersDB.AutoMigrate(&lnbits.User{}); err != nil {
		t.Fatal(err)
	}

	txDB, err := gorm.Open(sqlite.Open("file::memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlTxDB, err := txDB.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlTxDB.Close() // force DB.Transactions.Save(t) to return an error

	bot := &TipBot{
		DB:     &Databases{Users: usersDB, Transactions: txDB},
		Client: lnbits.NewClient("", lnbitsServer.URL),
		Cache:  Cache{GoCacheStore: store.NewGoCache(gocache.New(time.Minute, time.Minute), nil)},
	}
	from := &lnbits.User{
		ID: "u1", Name: "1",
		Telegram: &tb.User{ID: 1, Username: "alice"},
		Wallet:   lnbits.Wallet{ID: "w_from", Inkey: "in1", Adminkey: "adm1"},
	}
	to := &lnbits.User{
		ID: "u2", Name: "2",
		Telegram: &tb.User{ID: 2, Username: "bob"},
		Wallet:   lnbits.Wallet{ID: "w_to", Inkey: "in2", Adminkey: "adm2"},
	}

	tx := NewTransaction(bot, from, to, 21)
	ok, err := tx.Send()
	if !ok || err != nil {
		t.Fatalf("Send() = (%v, %v), want (true, nil)", ok, err)
	}
}
