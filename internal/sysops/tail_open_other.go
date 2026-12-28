//go:build !windows

package sysops

import "os"

func openSharedReadFile(path string) (*os.File, error) {
	return os.Open(path)
}
