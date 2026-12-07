//go:build unix

package updater

import (
	"fmt"
	"syscall"
)

// CheckDiskSpace 磁盘预检：dir 所在文件系统可用空间不足 need 即报错
// （124MB 下载 + GB 级 DB 备份，写一半 ENOSPC 远劣于提前拒绝）。
func CheckDiskSpace(dir string, need int64) error {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return fmt.Errorf("updater: 磁盘预检失败: %w", err)
	}
	avail := int64(st.Bavail) * int64(st.Bsize)
	if avail < need {
		return fmt.Errorf("updater: 磁盘空间不足（需 %dMB，%s 可用 %dMB）", need>>20, dir, avail>>20)
	}
	return nil
}
