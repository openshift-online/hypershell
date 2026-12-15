package repoverify

import "time"

// resetTokenWarningForTest forgets the time of the last warning.
func resetTokenWarningForTest() {
	tokenWarnMu.Lock()
	tokenWarnedAt = time.Time{}
	tokenWarnMu.Unlock()
}
