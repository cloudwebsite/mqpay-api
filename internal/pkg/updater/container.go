package updater

import "errors"

// ErrContainerUpdate 容器路径本期不做（计划刻意不做 Docker 在线更新）。
var ErrContainerUpdate = errors.New("updater: 容器环境不支持本路径在线更新，请用宿主机二进制或重建镜像")

// IsContainer 本期恒为 false（不探测 Docker；避免误挡裸机更新）。
func IsContainer() bool { return false }

// HasUpdate 目标版本是否新于当前（须均为可比 semver）。
func HasUpdate(latest, current string) bool {
	return CompareSemver(latest, current) > 0
}
