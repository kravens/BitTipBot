package telegram

import (
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/LightningTipBot/LightningTipBot/internal/database"
	"github.com/LightningTipBot/LightningTipBot/internal/lnbits"
	"github.com/nbd-wtf/go-nostr/nip19"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestParseNostrPubkey(t *testing.T) {
	hexLower := "3bf0c63fcb93463407af97a5e5ee64fa883d107ef9e558472c4eb9aaaefa459d"
	hexUpper := strings.ToUpper(hexLower)

	npubLower, err := nip19.EncodePublicKey(hexLower)
	if err != nil {
		t.Fatal(err)
	}
	npubUpper := strings.ToUpper(npubLower)

	nsecLower, err := nip19.EncodePrivateKey(hexLower)
	if err != nil {
		t.Fatal(err)
	}
	nsecUpper := strings.ToUpper(nsecLower)

	for _, valid := range []string{
		hexLower,
		hexUpper,
		"  " + hexUpper + "\n",
		npubLower,
		npubUpper,
	} {
		got, err := parseNostrPubkey(valid)
		if err != nil || got != hexLower {
			t.Errorf("parseNostrPubkey(%q) = (%q, %v), want (%q, nil)", valid, got, err, hexLower)
		}
	}

	for _, priv := range []string{nsecLower, nsecUpper, "nsec1anything"} {
		if _, err := parseNostrPubkey(priv); !errors.Is(err, errNostrPrivateKey) {
			t.Errorf("parseNostrPubkey(%q) err = %v, want errNostrPrivateKey", priv, err)
		}
	}

	for _, bad := range []string{
		"",
		"abc",
		hexLower[:63],
		hexLower + "00",
		`3bf0c63fcb93463407af97a5e5ee64fa883d107ef9e558472c4eb9aaaefa45","x":"`,
		"zzf0c63fcb93463407af97a5e5ee64fa883d107ef9e558472c4eb9aaaefa459d",
		"npub1invalid",
	} {
		if got, err := parseNostrPubkey(bad); !errors.Is(err, errInvalidNostrKey) {
			t.Errorf("parseNostrPubkey(%q) = (%q, %v), want errInvalidNostrKey", bad, got, err)
		}
	}
}

func TestSetNostrPubKeyUniquenessAndUpsert(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "users.db")
	db, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&lnbits.Settings{}); err != nil {
		t.Fatal(err)
	}

	// Pre-populate existing non-nostr settings for u1 to verify upsert preserves them.
	if err := db.Create(&lnbits.Settings{
		ID:       "u1",
		Display:  lnbits.DisplaySettings{DisplayCurrency: "EUR"},
		Reaction: lnbits.ReactionSettings{ThumbsUpAmount: 21},
	}).Error; err != nil {
		t.Fatal(err)
	}

	key1 := "3bf0c63fcb93463407af97a5e5ee64fa883d107ef9e558472c4eb9aaaefa459d"
	key2 := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

	if err := database.SetNostrPubKey(db, "u1", key1); err != nil {
		t.Fatalf("u1 register key1: %v", err)
	}

	var s1 lnbits.Settings
	if err := db.First(&s1, "id = ?", "u1").Error; err != nil {
		t.Fatal(err)
	}
	if s1.Nostr.PubKey != key1 {
		t.Fatalf("u1 pubkey = %q, want %q", s1.Nostr.PubKey, key1)
	}
	if s1.Display.DisplayCurrency != "EUR" || s1.Reaction.ThumbsUpAmount != 21 {
		t.Fatalf("upsert overwrote unrelated settings: %+v", s1)
	}

	// Another user cannot register the same key (even with different case).
	if err := database.SetNostrPubKey(db, "u2", strings.ToUpper(key1)); !errors.Is(err, database.ErrNostrPubKeyTaken) {
		t.Fatalf("u2 duplicate key err = %v, want ErrNostrPubKeyTaken", err)
	}
	if taken, err := database.NostrPubKeyTaken(db, key1, "u2"); err != nil || !taken {
		t.Fatalf("NostrPubKeyTaken(u2) = (%v, %v), want (true, nil)", taken, err)
	}
	if taken, err := database.NostrPubKeyTaken(db, key1, "u1"); err != nil || taken {
		t.Fatalf("NostrPubKeyTaken(u1) = (%v, %v), want (false, nil)", taken, err)
	}

	// Same user can replace their key, freeing key1 for u2 (brand-new settings row).
	if err := database.SetNostrPubKey(db, "u1", key2); err != nil {
		t.Fatalf("u1 replace key: %v", err)
	}
	if err := database.SetNostrPubKey(db, "u2", key1); err != nil {
		t.Fatalf("u2 claim freed key1: %v", err)
	}

	// Concurrent race for a fresh key between two users: exactly one succeeds.
	raceKey := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	var wg sync.WaitGroup
	errs := make([]error, 2)
	users := []string{"u3", "u4"}
	for i, uid := range users {
		wg.Add(1)
		go func(idx int, id string) {
			defer wg.Done()
			errs[idx] = database.SetNostrPubKey(db, id, raceKey)
		}(i, uid)
	}
	wg.Wait()

	var okCount, takenCount int
	for _, err := range errs {
		switch {
		case err == nil:
			okCount++
		case errors.Is(err, database.ErrNostrPubKeyTaken):
			takenCount++
		default:
			t.Fatalf("unexpected concurrent error: %v", err)
		}
	}
	if okCount != 1 || takenCount != 1 {
		t.Fatalf("concurrent registration: ok=%d taken=%d, want 1 and 1", okCount, takenCount)
	}
}
