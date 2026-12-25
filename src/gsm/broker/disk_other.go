//go:build !linux

package broker

import "io/fs"

const openDir = 0

func diskFree(string) (mb int64, ok bool) { return 0, false }

func ownerOf(fs.FileInfo) (uid int, ok bool) { return 0, false }

func allocated(fi fs.FileInfo) int64 { return (fi.Size() + 4095) / 4096 * 4096 }
