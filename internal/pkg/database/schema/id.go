package schema

import (
	"sync/atomic"

	"github.com/go-sphere/sphere/utils/idgenerator"
)

// nextID holds the generator behind every primary key DefaultFunc. It is
// swapped once while the database client is assembled, before the server
// accepts traffic; atomic.Pointer keeps that swap race-free even when a test
// replaces it while another goroutine inserts.
var nextID atomic.Pointer[func() int64]

func init() {
	SetWorkerID(1)
}

// SetWorkerID installs a generator for the given worker id. Call it once during
// database client initialization, before any insert.
func SetWorkerID(workerID uint16) {
	gen := idgenerator.NewIdGenerator(workerID)
	nextID.Store(&gen)
}

// nextIDFunc returns the next identifier. Ids are time-ordered, so rows created
// within the same second can be ordered by id.
func nextIDFunc() int64 {
	return (*nextID.Load())()
}
