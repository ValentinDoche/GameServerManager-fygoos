//go:build !linux

package gsm

func diskFree(string) (mb int64, ok bool) { return 0, false }
