//go:build !windows

package app

import "time"

// Other platforms use the filesystem's full precision and the view's usual
// title order for equal dates.
func compareModifiedFiles(_ string, aTime time.Time, _ string, bTime time.Time, oldestFirst bool) int {
	if oldestFirst {
		return aTime.Compare(bTime)
	}
	return bTime.Compare(aTime)
}
