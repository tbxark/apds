package distribution

import "testing"

func TestDiskIsLowAtFivePercentOrTwoUploads(t *testing.T) {
	const gib = int64(1) << 30
	for _, tc := range []struct {
		free, total, maxUpload int64
		want                   bool
	}{
		{free: 50 * gib, total: 100 * gib, maxUpload: gib, want: false},
		{free: 4 * gib, total: 100 * gib, maxUpload: gib, want: true},    // under 5%
		{free: 3 * gib, total: 10 * gib, maxUpload: 2 * gib, want: true}, // under two uploads
		{free: 5 * gib, total: 10 * gib, maxUpload: 2 * gib, want: false},
	} {
		if got := diskIsLow(tc.free, tc.total, tc.maxUpload); got != tc.want {
			t.Errorf("diskIsLow(%d, %d, %d) = %v, want %v", tc.free, tc.total, tc.maxUpload, got, tc.want)
		}
	}
}

func TestStorageDiskReportsTheStorageFileSystem(t *testing.T) {
	s := newAuditSite(t)
	disk, ok := s.uc.StorageDisk()
	if !ok {
		t.Skip("the platform does not report disk space")
	}
	if disk.TotalBytes <= 0 || disk.FreeBytes < 0 || disk.FreeBytes > disk.TotalBytes {
		t.Fatalf("disk = %+v", disk)
	}
}
