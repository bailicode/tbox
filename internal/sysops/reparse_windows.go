//go:build windows

package sysops

import (
	"io/fs"
	"os"
	"syscall"

	"golang.org/x/sys/windows"
)

func isReparseFileInfo(fullPath string, fi fs.FileInfo) bool {
	if fi != nil {
		if fi.Mode()&os.ModeSymlink != 0 {
			return true
		}
		if sysAttr, ok := fi.Sys().(*syscall.Win32FileAttributeData); ok {
			return sysAttr.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0
		}
	}
	if fullPath == "" {
		return false
	}
	ptr, err := windows.UTF16PtrFromString(fullPath)
	if err != nil {
		return false
	}
	attrs, err := windows.GetFileAttributes(ptr)
	if err != nil {
		return false
	}
	return attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0
}
