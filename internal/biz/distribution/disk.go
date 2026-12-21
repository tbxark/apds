package distribution

import "github.com/go-sphere/sphere/log"

// DiskSpace is the state of the file system that holds the storage directory.
type DiskSpace struct {
	FreeBytes  int64
	TotalBytes int64
	// Low is true when free space is under 5% of the disk or under two
	// maximum-size uploads; the database lives on the same disk in the default
	// layout, and SQLite cannot commit when the disk is full.
	Low bool
}

// StorageDisk reports the storage disk's free and total space. ok is false
// when the platform or file system cannot tell.
func (u *Usecase) StorageDisk() (DiskSpace, bool) {
	free, total, ok := diskSpace(u.conf.Storage.RootDir)
	if !ok || total <= 0 {
		return DiskSpace{}, false
	}
	return DiskSpace{FreeBytes: free, TotalBytes: total, Low: diskIsLow(free, total, u.conf.Upload.MaxBytes)}, true
}

func diskIsLow(free, total, maxUpload int64) bool {
	return free < total/20 || free < 2*maxUpload
}

// warnIfDiskLow logs a warning when the storage disk is running out, so the
// periodic sweep surfaces it in the log as well as in the console.
func (u *Usecase) warnIfDiskLow() {
	if disk, ok := u.StorageDisk(); ok && disk.Low {
		log.Warn("storage disk is low on space",
			log.Int64("free_bytes", disk.FreeBytes), log.Int64("total_bytes", disk.TotalBytes),
			log.String("dir", u.conf.Storage.RootDir))
	}
}
