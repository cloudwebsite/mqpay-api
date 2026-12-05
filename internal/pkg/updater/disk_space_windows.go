//go:build windows

package updater

// CheckDiskSpace Windows 本机开发/测试用：产品发版与在线更新目标为 Linux，
// 此处不做 Statfs；返回 nil 以免挡住 Windows 下的单元测试编译。
func CheckDiskSpace(dir string, need int64) error {
	_ = dir
	_ = need
	return nil
}
