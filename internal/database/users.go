package database

import (
	"errors"
	"strconv"
	"strings"
	"sync"

	"github.com/LightningTipBot/LightningTipBot/internal/lnbits"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ErrNostrPubKeyTaken is returned by SetNostrPubKey when another user already
// registered the same Nostr public key.
var ErrNostrPubKeyTaken = errors.New("nostr pubkey already registered by another user")

var nostrPubKeyMu sync.Mutex

// NostrPubKeyTaken reports whether any user other than excludeUserID has
// registered pubkey (matched case-insensitively).
func NostrPubKeyTaken(db *gorm.DB, pubkey, excludeUserID string) (bool, error) {
	var n int64
	tx := db.Model(&lnbits.Settings{}).
		Where("nostr_pub_key = ? COLLATE NOCASE AND id <> ?", pubkey, excludeUserID).
		Count(&n)
	return n > 0, tx.Error
}

// SetNostrPubKey atomically checks that pubkey is not registered by another
// user and upserts only the nostr_pub_key column in settings for userID.
func SetNostrPubKey(db *gorm.DB, userID, pubkey string) error {
	nostrPubKeyMu.Lock()
	defer nostrPubKeyMu.Unlock()

	return db.Transaction(func(tx *gorm.DB) error {
		taken, err := NostrPubKeyTaken(tx, pubkey, userID)
		if err != nil {
			return err
		}
		if taken {
			return ErrNostrPubKeyTaken
		}
		settings := &lnbits.Settings{
			ID:    userID,
			Nostr: lnbits.NostrSettings{PubKey: pubkey},
		}
		return tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "id"}},
			DoUpdates: clause.AssignmentColumns([]string{"nostr_pub_key"}),
		}).Create(settings).Error
	})
}

func FindUser(database *gorm.DB, username string) (*lnbits.User, *gorm.DB) {
	// now check for the user
	user := &lnbits.User{}
	// check if "username" is actually the user ID
	tx := database
	if _, err := strconv.ParseInt(username, 10, 64); err == nil {
		// asume it's anon_id
		tx = database.Where("anon_id = ?", username).First(user)
	} else if strings.HasPrefix(username, "0x") {
		// asume it's anon_id_sha256
		tx = database.Where("anon_id_sha256 = ?", username).First(user)
	} else if strings.HasPrefix(username, "1x") {
		// asume it's uuid
		tx = database.Where("uuid = ?", username).First(user)
	} else {
		// assume it's a string @username
		// see GetUserByTelegramUsername for the order
		tx = database.Where("telegram_username = ? COLLATE NOCASE", username).Order("updated_at desc").First(user)
	}
	return user, tx
}

func FindUserSettings(user *lnbits.User, settingsTx *gorm.DB) (*lnbits.User, error) {
	// tx := bot.DB.Users.Preload("Settings").First(user)
	tx := settingsTx.First(user)
	if tx.Error != nil {
		return user, tx.Error
	}
	if user.Settings == nil {
		user.Settings = &lnbits.Settings{ID: user.ID}
	}
	return user, nil
}
