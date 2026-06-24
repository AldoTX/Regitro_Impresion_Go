package spooler

import (
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	winspool = windows.NewLazySystemDLL("winspool.drv")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procEnumPrintersW                     = winspool.NewProc("EnumPrintersW")
	procOpenPrinterW                      = winspool.NewProc("OpenPrinterW")
	procClosePrinter                      = winspool.NewProc("ClosePrinter")
	procEnumJobsW                         = winspool.NewProc("EnumJobsW")
	procGetJobW                           = winspool.NewProc("GetJobW")
	procSetJobW                           = winspool.NewProc("SetJobW")
	procSetPrinterW                       = winspool.NewProc("SetPrinterW")
	procGetDefaultPrinterW                = winspool.NewProc("GetDefaultPrinterW")
	procFindFirstPrinterChangeNotification = winspool.NewProc("FindFirstPrinterChangeNotification")
	procFindNextPrinterChangeNotification  = winspool.NewProc("FindNextPrinterChangeNotification")
	procFindClosePrinterChangeNotification = winspool.NewProc("FindClosePrinterChangeNotification")
	procFreePrinterNotifyInfo              = winspool.NewProc("FreePrinterNotifyInfo")

	procWaitForSingleObject = kernel32.NewProc("WaitForSingleObject")
)

const (
	INFINITE = 0xFFFFFFFF
)

func EnumPrinters(flags uint32, name *uint16, level uint32) ([]byte, uint32, error) {
	var needed, returned uint32
	bufSize := uint32(16384)
	buf := make([]byte, bufSize)

	r1, _, e1 := procEnumPrintersW.Call(
		uintptr(flags),
		uintptr(unsafe.Pointer(name)),
		uintptr(level),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(bufSize),
		uintptr(unsafe.Pointer(&needed)),
		uintptr(unsafe.Pointer(&returned)),
	)
	if r1 == 0 {
		if e1 == windows.ERROR_INSUFFICIENT_BUFFER {
			bufSize = needed
			buf = make([]byte, bufSize)
			r1, _, e1 = procEnumPrintersW.Call(
				uintptr(flags),
				uintptr(unsafe.Pointer(name)),
				uintptr(level),
				uintptr(unsafe.Pointer(&buf[0])),
				uintptr(bufSize),
				uintptr(unsafe.Pointer(&needed)),
				uintptr(unsafe.Pointer(&returned)),
			)
			if r1 == 0 {
				return nil, 0, e1
			}
		} else {
			return nil, 0, e1
		}
	}
	return buf[:needed], returned, nil
}

func OpenPrinter(name *uint16) (syscall.Handle, error) {
	var h syscall.Handle
	r1, _, e1 := procOpenPrinterW.Call(
		uintptr(unsafe.Pointer(name)),
		uintptr(unsafe.Pointer(&h)),
		0,
	)
	if r1 == 0 {
		return 0, e1
	}
	return h, nil
}

type printerDefaults struct {
	pDevMode          uintptr
	pSecurityDescriptor uintptr
	DesiredAccess     uint32
}

func OpenPrinterAdmin(name *uint16, access uint32) (syscall.Handle, error) {
	defs := printerDefaults{
		pDevMode:          0,
		pSecurityDescriptor: 0,
		DesiredAccess:     access,
	}
	var h syscall.Handle
	r1, _, e1 := procOpenPrinterW.Call(
		uintptr(unsafe.Pointer(name)),
		uintptr(unsafe.Pointer(&h)),
		uintptr(unsafe.Pointer(&defs)),
	)
	if r1 == 0 {
		return 0, e1
	}
	return h, nil
}

func ClosePrinter(h syscall.Handle) error {
	r1, _, e1 := procClosePrinter.Call(uintptr(h))
	if r1 == 0 {
		return e1
	}
	return nil
}

func EnumJobs(hPrinter syscall.Handle, firstJob, noJobs, level uint32) ([]byte, uint32, error) {
	var needed, returned uint32
	bufSize := uint32(16384)
	buf := make([]byte, bufSize)

	r1, _, e1 := procEnumJobsW.Call(
		uintptr(hPrinter),
		uintptr(firstJob),
		uintptr(noJobs),
		uintptr(level),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(bufSize),
		uintptr(unsafe.Pointer(&needed)),
		uintptr(unsafe.Pointer(&returned)),
	)
	if r1 == 0 {
		if e1 == windows.ERROR_INSUFFICIENT_BUFFER {
			bufSize = needed
			buf = make([]byte, bufSize)
			r1, _, e1 = procEnumJobsW.Call(
				uintptr(hPrinter),
				uintptr(firstJob),
				uintptr(noJobs),
				uintptr(level),
				uintptr(unsafe.Pointer(&buf[0])),
				uintptr(bufSize),
				uintptr(unsafe.Pointer(&needed)),
				uintptr(unsafe.Pointer(&returned)),
			)
			if r1 == 0 {
				return nil, 0, e1
			}
		} else {
			return nil, 0, e1
		}
	}
	return buf[:needed], returned, nil
}

func GetJob(hPrinter syscall.Handle, jobID, level uint32) ([]byte, error) {
	var needed uint32
	bufSize := uint32(8192)
	buf := make([]byte, bufSize)

	r1, _, e1 := procGetJobW.Call(
		uintptr(hPrinter),
		uintptr(jobID),
		uintptr(level),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(bufSize),
		uintptr(unsafe.Pointer(&needed)),
	)
	if r1 == 0 {
		if e1 == windows.ERROR_INSUFFICIENT_BUFFER {
			bufSize = needed
			buf = make([]byte, bufSize)
			r1, _, e1 = procGetJobW.Call(
				uintptr(hPrinter),
				uintptr(jobID),
				uintptr(level),
				uintptr(unsafe.Pointer(&buf[0])),
				uintptr(bufSize),
				uintptr(unsafe.Pointer(&needed)),
			)
			if r1 == 0 {
				return nil, e1
			}
		} else {
			return nil, e1
		}
	}
	return buf[:needed], nil
}

func FindFirstPrinterChangeNotification(hPrinter syscall.Handle, fdwFilter uint32, fdwFlags uint32) (syscall.Handle, error) {
	r1, _, e1 := procFindFirstPrinterChangeNotification.Call(
		uintptr(hPrinter),
		uintptr(fdwFilter),
		uintptr(fdwFlags),
		0,
	)
	if r1 == 0 || r1 == uintptr(windows.InvalidHandle) {
		return 0, e1
	}
	return syscall.Handle(r1), nil
}

func FindNextPrinterChangeNotification(hChange syscall.Handle, pdwChange *uint32, pOptions unsafe.Pointer, ppInfo *unsafe.Pointer) error {
	r1, _, e1 := procFindNextPrinterChangeNotification.Call(
		uintptr(hChange),
		uintptr(unsafe.Pointer(pdwChange)),
		uintptr(pOptions),
		uintptr(unsafe.Pointer(ppInfo)),
	)
	if r1 == 0 {
		return e1
	}
	return nil
}

func FindClosePrinterChangeNotification(hChange syscall.Handle) error {
	r1, _, e1 := procFindClosePrinterChangeNotification.Call(uintptr(hChange))
	if r1 == 0 {
		return e1
	}
	return nil
}

func FreePrinterNotifyInfo(pInfo unsafe.Pointer) error {
	r1, _, e1 := procFreePrinterNotifyInfo.Call(uintptr(pInfo))
	if r1 == 0 {
		return e1
	}
	return nil
}

func SetPrinter(hPrinter syscall.Handle, command uint32) error {
	r1, _, e1 := procSetPrinterW.Call(
		uintptr(hPrinter),
		0,
		0,
		uintptr(command),
	)
	if r1 == 0 {
		return e1
	}
	return nil
}

func SetJob(hPrinter syscall.Handle, jobID uint32, command uint32) error {
	r1, _, e1 := procSetJobW.Call(
		uintptr(hPrinter),
		uintptr(jobID),
		0,
		0,
		uintptr(command),
	)
	if r1 == 0 {
		return e1
	}
	return nil
}

func GetDefaultPrinter() (string, error) {
	var bufSize uint32
	r1, _, e1 := procGetDefaultPrinterW.Call(0, uintptr(unsafe.Pointer(&bufSize)))
	if r1 == 0 && bufSize > 0 {
		buf := make([]uint16, bufSize)
		r1, _, e1 = procGetDefaultPrinterW.Call(
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(unsafe.Pointer(&bufSize)),
		)
		if r1 == 0 {
			return "", e1
		}
		return windows.UTF16ToString(buf), nil
	}
	return "", e1
}

func WaitForSingleObject(h syscall.Handle, millis uint32) uint32 {
	r1, _, _ := procWaitForSingleObject.Call(uintptr(h), uintptr(millis))
	return uint32(r1)
}
