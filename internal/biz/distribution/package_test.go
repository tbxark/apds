package distribution

import (
	"context"
	"errors"
	"io"
	"testing"
	"testing/synctest"

	databasev1 "github.com/tbxark/apds/api/database/v1"
)

type packageReaderFunc func([]byte, int64) (int, error)

func (f packageReaderFunc) ReadAt(buf []byte, offset int64) (int, error) {
	return f(buf, offset)
}

func TestPackageParsingLimitsConcurrencyAndAllowsCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		uc := &Usecase{parseSlots: make(chan struct{}, maxPackageParsers)}
		entered := make(chan struct{}, maxPackageParsers+1)
		release := make(chan struct{})
		defer close(release)
		reader := packageReaderFunc(func([]byte, int64) (int, error) {
			select {
			case entered <- struct{}{}:
			default:
			}
			<-release
			return 0, io.EOF
		})

		for range maxPackageParsers {
			go func() { _, _ = uc.parsePackage(t.Context(), reader, 64, databasev1.Platform_PLATFORM_IOS) }()
		}
		synctest.Wait()
		if got := len(entered); got != maxPackageParsers {
			t.Fatalf("started %d parsers, want %d", got, maxPackageParsers)
		}

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		waiting := make(chan error, 1)
		go func() {
			_, err := uc.parsePackage(ctx, reader, 64, databasev1.Platform_PLATFORM_IOS)
			waiting <- err
		}()
		synctest.Wait()
		if got := len(entered); got != maxPackageParsers {
			t.Fatalf("started %d parsers while saturated, want %d", got, maxPackageParsers)
		}
		cancel()
		if err := <-waiting; !errors.Is(err, context.Canceled) {
			t.Fatalf("canceling queued parse = %v, want context.Canceled", err)
		}
	})
}
