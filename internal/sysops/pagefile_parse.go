package sysops

import "encoding/binary"

// parsePageFileInfo walks a little-endian SYSTEM_PAGEFILE_INFORMATION chain
// (NextEntryOffset, TotalSize, TotalInUse, PeakUsage, ...) and returns summed
// total and in-use page counts. Kept platform-neutral for unit testing.
func parsePageFileInfo(buf []byte) (totalPages, usedPages uint64, ok bool) {
	off := 0
	for i := 0; i < 64; i++ {
		if off < 0 || off+16 > len(buf) {
			return 0, 0, false
		}
		next := binary.LittleEndian.Uint32(buf[off:])
		totalPages += uint64(binary.LittleEndian.Uint32(buf[off+4:]))
		usedPages += uint64(binary.LittleEndian.Uint32(buf[off+8:]))
		if next == 0 {
			return totalPages, usedPages, true
		}
		off += int(next)
	}
	return 0, 0, false
}
