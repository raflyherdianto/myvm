//go:build !linux

package agent

import "errors"

func diskUse(string) (used, total uint64, err error) {
	return 0, 0, errors.New("disk use is only measured on Linux")
}
