package agent

import "syscall"

// diskUse returns the same numbers as "df" for the disk that holds path.
func diskUse(path string) (used, total uint64, err error) {
	var s syscall.Statfs_t
	if err := syscall.Statfs(path, &s); err != nil {
		return 0, 0, err
	}
	block := uint64(s.Frsize)
	return (s.Blocks - s.Bfree) * block, s.Blocks * block, nil
}
