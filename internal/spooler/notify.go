package spooler

import (
	"unsafe"
)

type notifyEntry struct {
	JobID       uint32
	PrinterName string
}

type rawNotifyInfo struct {
	Version uint32
	Flags   uint32
	Count   uint32
	_       [4]byte
}

type rawNotifyInfoData struct {
	Type  uint16
	Field uint16
	_     uint32
	ID    uint32
}

const notifyInfoDataStride = 32

func parseNotifyInfo(pInfo unsafe.Pointer) []notifyEntry {
	if pInfo == nil {
		return nil
	}

	raw := (*rawNotifyInfo)(pInfo)
	count := raw.Count
	if count > 100 {
		count = 100
	}

	var entries []notifyEntry
	base := uintptr(pInfo)

	for i := uint32(0); i < count; i++ {
		offset := 16 + i*notifyInfoDataStride
		data := (*rawNotifyInfoData)(unsafe.Pointer(base + uintptr(offset)))

		if data.Type == 1 && data.ID != 0 {
			entries = append(entries, notifyEntry{JobID: data.ID})
		}
	}
	return entries
}
