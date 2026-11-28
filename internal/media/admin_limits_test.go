package media

import "testing"

// sqlstore refuses list windows above 500; the admin list must stay within it.
func TestAdminListScanLimitStaysWithinTheStoreCap(t *testing.T) {
	if adminListScanLimit > 500 {
		t.Fatalf("adminListScanLimit = %d exceeds the store's cap of 500", adminListScanLimit)
	}
}
