// Package id generates the primary keys of the database.
package id

import (
	"sync/atomic"

	"github.com/go-sphere/sphere/utils/idgenerator"
)

// next holds the generator behind the primary key of every table. It is
// swapped once while the database client is assembled, before the server
// accepts traffic; atomic.Pointer keeps that swap race-free even when a test
// replaces it while another goroutine inserts.
var next atomic.Pointer[func() int64]

func init() {
	SetWorkerID(1)
}

// SetWorkerID installs a generator for the given worker id. Call it once during
// database client initialization, before any insert.
func SetWorkerID(workerID uint16) {
	gen := idgenerator.NewIdGenerator(workerID)
	next.Store(&gen)
}

// Next returns the next identifier. Ids are time-ordered, so rows created
// within the same second can be ordered by id.
func Next() int64 {
	return (*next.Load())()
}
