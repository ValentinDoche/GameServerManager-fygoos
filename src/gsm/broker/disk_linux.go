package broker

import (
	"io/fs"
	"syscall"
)

// openDir: a folder replaced meanwhile by a pipe must not block the walk.
const openDir = syscall.O_DIRECTORY | syscall.O_NONBLOCK | syscall.O_NOFOLLOW

// diskFree returns the space that is left where dir is, in MB.
func diskFree(dir string) (mb int64, ok bool) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, false
	}
	return int64(st.Bavail) * int64(st.Bsize) >> 20, true
}

// ownerOf returns the user a file belongs to.
func ownerOf(fi fs.FileInfo) (uid int, ok bool) {
	if st, is := fi.Sys().(*syscall.Stat_t); is {
		return int(st.Uid), true
	}
	return 0, false
}

// allocated is what a file takes on the disk: a sparse file takes little, many
// tiny ones take a block each.
func allocated(fi fs.FileInfo) int64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return st.Blocks * 512
	}
	return fi.Size()
}
