package telegram

import (
	"math"
	"math/rand"
	"strings"
)

// The global math/rand generator seeds itself from the operating system (the
// go line in go.mod is past 1.24, where rand.Seed became a no-op), so the IDs
// made here are not predictable from the start time.
var letterRunes = []rune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ")

func RandStringRunes(n int) string {
	b := make([]rune, n)
	for i := range b {
		b[i] = letterRunes[rand.Intn(len(letterRunes))]
	}
	return string(b)
}

func GetMemoFromCommand(command string, fromWord int) string {
	// check for memo in command
	memo := ""
	if len(strings.Split(command, " ")) > fromWord {
		memo = strings.SplitN(command, " ", fromWord+1)[fromWord]
		memoMaxLen := 159
		if len(memo) > memoMaxLen {
			memo = memo[:memoMaxLen]
		}
	}
	return memo
}

func MakeProgressbar(current int64, total int64) string {
	MAX_BARS := 16
	progress := math.Round((float64(current) / float64(total)) * float64(MAX_BARS))
	progressbar := strings.Repeat("🟩", int(progress))
	progressbar += strings.Repeat("⬜️", MAX_BARS-int(progress))
	return progressbar
}

func MakeTipjarbar(current int64, total int64) string {
	MAX_BARS := 16
	progress := math.Round((float64(current) / float64(total)) * float64(MAX_BARS))
	progressbar := strings.Repeat("🍯", int(progress))
	progressbar += strings.Repeat("⬜️", MAX_BARS-int(progress))
	return progressbar
}
