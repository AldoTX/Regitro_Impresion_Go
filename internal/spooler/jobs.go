package spooler

import (
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type jobInfo2Raw struct {
	JobID           uint32
	_               uint32
	PrinterName     uintptr
	MachineName     uintptr
	UserName        uintptr
	Document        uintptr
	NotifyName      uintptr
	DataType        uintptr
	PrintProcessor  uintptr
	Parameters      uintptr
	DriverName      uintptr
	DevMode         uintptr
	StatusText      uintptr
	SecurityDesc    uintptr
	Status          uint32
	Priority        uint32
	Position        uint32
	StartTime       uint32
	UntilTime       uint32
	TotalPages      uint32
	Size            uint32
	SubmittedYear   uint16
	SubmittedMonth  uint16
	SubmittedDayW   uint16
	SubmittedDay    uint16
	SubmittedHour   uint16
	SubmittedMinute uint16
	SubmittedSec    uint16
	SubmittedMS     uint16
	Time            uint32
	PagesPrinted    uint32
}

func EnumJobsForPrinter(printerName string) ([]PrintJob, error) {
	namePtr, err := windows.UTF16PtrFromString(printerName)
	if err != nil {
		return nil, err
	}

	h, err := OpenPrinter(namePtr)
	if err != nil {
		return nil, err
	}
	defer ClosePrinter(h)

	return parseEnumJobs(h)
}

func GetJobByID(printerName string, jobID uint32) (*PrintJob, error) {
	namePtr, err := windows.UTF16PtrFromString(printerName)
	if err != nil {
		return nil, err
	}

	h, err := OpenPrinter(namePtr)
	if err != nil {
		return nil, err
	}
	defer ClosePrinter(h)

	return parseJob(h, jobID)
}

func ControlJob(printerName string, jobID uint32, command uint32) error {
	namePtr, err := windows.UTF16PtrFromString(printerName)
	if err != nil {
		return err
	}

	h, err := OpenPrinterAdmin(namePtr, PRINTER_ACCESS_ADMINISTER|JOB_ACCESS_ADMINISTER)
	if err != nil {
		return err
	}
	defer ClosePrinter(h)

	return SetJob(h, jobID, command)
}

func ControlPrinter(printerName string, command uint32) error {
	namePtr, err := windows.UTF16PtrFromString(printerName)
	if err != nil {
		return err
	}

	h, err := OpenPrinterAdmin(namePtr, PRINTER_ACCESS_ADMINISTER)
	if err != nil {
		return err
	}
	defer ClosePrinter(h)

	return SetPrinter(h, command)
}

func parseJob(h syscall.Handle, jobID uint32) (*PrintJob, error) {
	buf, err := GetJob(h, jobID, 2)
	if err != nil {
		return nil, err
	}

	if len(buf) < 156 {
		return nil, nil
	}

	raw := (*jobInfo2Raw)(unsafe.Pointer(&buf[0]))

	submitted := time.Date(
		int(raw.SubmittedYear),
		time.Month(raw.SubmittedMonth),
		int(raw.SubmittedDay),
		int(raw.SubmittedHour),
		int(raw.SubmittedMinute),
		int(raw.SubmittedSec),
		int(raw.SubmittedMS)*int(time.Millisecond),
		time.Local,
	)

	job := &PrintJob{
		JobID:        raw.JobID,
		PrinterName:  getStringFromBuffer(raw.PrinterName),
		MachineName:  getStringFromBuffer(raw.MachineName),
		UserName:     getStringFromBuffer(raw.UserName),
		Document:     getStringFromBuffer(raw.Document),
		DataType:     getStringFromBuffer(raw.DataType),
		Status:       raw.Status,
		Priority:     raw.Priority,
		Position:     raw.Position,
		TotalPages:   raw.TotalPages,
		PagesPrinted: raw.PagesPrinted,
		SizeBytes:    raw.Size,
		Submitted:    submitted,
		Color:        readColorFromDevMode(raw.DevMode),
	}
	return job, nil
}

func parseEnumJobs(h syscall.Handle) ([]PrintJob, error) {
	buf, count, err := EnumJobs(h, 0, 99, 2)
	if err != nil {
		return nil, err
	}

	const jobInfo2Size = 156
	var jobs []PrintJob

	for i := uint32(0); i < count; i++ {
		offset := i * jobInfo2Size
		if int(offset)+jobInfo2Size > len(buf) {
			break
		}
		raw := (*jobInfo2Raw)(unsafe.Pointer(&buf[offset]))

		submitted := time.Date(
			int(raw.SubmittedYear),
			time.Month(raw.SubmittedMonth),
			int(raw.SubmittedDay),
			int(raw.SubmittedHour),
			int(raw.SubmittedMinute),
			int(raw.SubmittedSec),
			int(raw.SubmittedMS)*int(time.Millisecond),
			time.Local,
		)

		job := PrintJob{
			JobID:        raw.JobID,
			PrinterName:  getStringFromBuffer(raw.PrinterName),
			MachineName:  getStringFromBuffer(raw.MachineName),
			UserName:     getStringFromBuffer(raw.UserName),
			Document:     getStringFromBuffer(raw.Document),
			DataType:     getStringFromBuffer(raw.DataType),
			Status:       raw.Status,
			Priority:     raw.Priority,
			Position:     raw.Position,
			TotalPages:   raw.TotalPages,
			PagesPrinted: raw.PagesPrinted,
			SizeBytes:    raw.Size,
			Submitted:    submitted,
			Color:        readColorFromDevMode(raw.DevMode),
		}
		jobs = append(jobs, job)
	}
	return jobs, nil
}


