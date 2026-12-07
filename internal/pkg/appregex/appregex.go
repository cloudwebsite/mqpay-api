package appregex

import (
	"fmt"

	"github.com/dlclark/regexp2"
)

// Compile 按 App（Java/.NET 风格）编译正则，支持环视；纯 Go，无 CGO。
func Compile(pattern string) (*regexp2.Regexp, error) {
	re, err := regexp2.Compile(pattern, regexp2.None)
	if err != nil {
		return nil, fmt.Errorf("invalid regex: %w", err)
	}
	return re, nil
}

// Validate 仅校验能否编译。
func Validate(pattern string) error {
	_, err := Compile(pattern)
	return err
}
