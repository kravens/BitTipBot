package nostr

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/LightningTipBot/LightningTipBot/internal/lnbits"
	"github.com/LightningTipBot/LightningTipBot/internal/telegram"
	tb "gopkg.in/lightningtipbot/telebot.v3"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestNip05HandleEscapesJSONAndSetsContentType(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file::memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&lnbits.User{}, &lnbits.Settings{}); err != nil {
		t.Fatal(err)
	}
	maliciousKey := `deadbeef","injected":"evil`
	user := &lnbits.User{
		ID:       "u1",
		Name:     "1",
		Telegram: &tb.User{ID: 1, Username: "alice"},
		Settings: &lnbits.Settings{
			ID:    "u1",
			Nostr: lnbits.NostrSettings{PubKey: maliciousKey},
		},
	}
	if err := db.Create(user).Error; err != nil {
		t.Fatal(err)
	}

	bot := &telegram.TipBot{DB: &telegram.Databases{Users: db}}
	handler := New(bot)

	req := httptest.NewRequest(http.MethodGet, "/.well-known/nostr.json?name=alice", nil)
	rec := httptest.NewRecorder()
	handler.Handle(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json", ct)
	}
	var resp nip05Response
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid JSON response %q: %v", rec.Body.String(), err)
	}
	if len(resp.Names) != 1 || resp.Names["alice"] != maliciousKey {
		t.Fatalf("unexpected names map: %+v", resp.Names)
	}
}
