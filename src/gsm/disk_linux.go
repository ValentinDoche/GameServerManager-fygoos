package gsm

import "syscall"

// diskFree returns the space the app may still use where dir is, in MB.
func diskFree(dir string) (mb int64, ok bool) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, false
	}
	return int64(st.Bavail) * int64(st.Bsize) >> 20, true
}
