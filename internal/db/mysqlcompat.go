package db

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var mysqlVersionRe = regexp.MustCompile(`(?i)(\d+)\.(\d+)\.(\d+)`)

// CheckMySQLCompat 校验服务器版本：兼容 MySQL 5.5.3–8.0+ 与 MariaDB 10.6+。
// 过低返回 error；可继续但建议升级时返回 warning。
func CheckMySQLCompat(version string) (warning string, err error) {
	v := strings.TrimSpace(version)
	if v == "" {
		return "", fmt.Errorf("无法识别数据库版本")
	}
	m := mysqlVersionRe.FindStringSubmatch(v)
	if m == nil {
		return "未能解析版本号，请自行确认符合 MySQL 5.5.3+ 或 MariaDB 10.6+", nil
	}
	major, _ := strconv.Atoi(m[1])
	minor, _ := strconv.Atoi(m[2])
	patch, _ := strconv.Atoi(m[3])
	isMaria := strings.Contains(strings.ToLower(v), "mariadb")

	cmp := func(maj, min, pat int) int {
		if major != maj {
			if major < maj {
				return -1
			}
			return 1
		}
		if minor != min {
			if minor < min {
				return -1
			}
			return 1
		}
		if patch < pat {
			return -1
		}
		if patch > pat {
			return 1
		}
		return 0
	}

	if isMaria {
		if cmp(10, 6, 0) < 0 {
			return "", fmt.Errorf("当前 MariaDB %s 过低，请升级到 MariaDB 10.6+", v)
		}
		return "", nil
	}
	if cmp(5, 5, 3) < 0 {
		return "", fmt.Errorf("当前 MySQL %s 过低，请升级到 MySQL 5.5.3+（建议 5.7 / 8.0+）", v)
	}
	if cmp(5, 7, 0) < 0 {
		return "已兼容，但建议升级到 MySQL 5.7 / 8.0+ 以获得更好的默认严格模式与运维体验", nil
	}
	return "", nil
}

// isIgnorableMySQLDDLErr：补丁/注释同步遇到的可忽略错误（缺表缺列、重复定义等）。
func isIgnorableMySQLDDLErr(err error) bool {
	if err == nil {
		return true
	}
	msg := strings.ToLower(err.Error())
	keys := []string{
		"doesn't exist",
		"unknown table",
		"unknown column",
		"error 1054", // Unknown column
		"error 1146", // Table doesn't exist
		"error 1060", // Duplicate column name
		"error 1061", // Duplicate key name
		"duplicate column",
		"duplicate key",
		"check that column/key exists",
	}
	for _, k := range keys {
		if strings.Contains(msg, k) {
			return true
		}
	}
	return false
}
