//go:build !windows

package sysops

import (
	"io/fs"
	"os"
)

func isReparseFileInfo(_ string, fi fs.FileInfo) bool {
	if fi == nil {
		return false
	}
	return fi.Mode()&os.ModeSymlink != 0
}
