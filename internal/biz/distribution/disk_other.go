//go:build !unix

package distribution

func diskSpace(string) (free, total int64, ok bool) { return 0, 0, false }
