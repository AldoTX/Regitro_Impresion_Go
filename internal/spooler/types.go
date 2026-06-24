package spooler

import "time"

const (
	PRINTER_ENUM_LOCAL       = 0x00000002
	PRINTER_ENUM_CONNECTIONS = 0x00000004
	PRINTER_ENUM_DEFAULT     = 0x00000001
	PRINTER_ATTRIBUTE_SHARED = 0x00000008
)

const (
	PRINTER_CHANGE_ALL        = 0xFF
	PRINTER_CHANGE_ADD_JOB    = 0x00000100
	PRINTER_CHANGE_SET_JOB    = 0x00000200
	PRINTER_CHANGE_DELETE_JOB = 0x00000400
	PRINTER_CHANGE_WRITE_JOB  = 0x00000800
)

const (
	JOB_STATUS_PAUSED            = 0x00000001
	JOB_STATUS_ERROR             = 0x00000002
	JOB_STATUS_DELETING          = 0x00000004
	JOB_STATUS_SPOOLING          = 0x00000008
	JOB_STATUS_PRINTING          = 0x00000010
	JOB_STATUS_OFFLINE           = 0x00000020
	JOB_STATUS_PAPEROUT          = 0x00000040
	JOB_STATUS_PRINTED           = 0x00000080
	JOB_STATUS_DELETED           = 0x00000100
	JOB_STATUS_BLOCKED_DEVQ      = 0x00000200
	JOB_STATUS_USER_INTERVENTION = 0x00000400
	JOB_STATUS_RESTART           = 0x00000800
)

const (
	DMCOLOR_MONOCHROME = 1
	DMCOLOR_COLOR      = 2
)

const (
	JOB_CONTROL_PAUSE   = 1
	JOB_CONTROL_RESUME  = 2
	JOB_CONTROL_CANCEL  = 3
	JOB_CONTROL_RESTART = 4
	JOB_CONTROL_DELETE  = 5
)

const (
	PRINTER_CONTROL_PAUSE   = 1
	PRINTER_CONTROL_RESUME  = 2
	PRINTER_CONTROL_PURGE   = 3
)

const (
	PRINTER_ACCESS_USE      = 0x00000008
	PRINTER_ACCESS_ADMINISTER = 0x00000004
	JOB_ACCESS_ADMINISTER   = 0x00000010
)

type Printer struct {
	Name       string `json:"name"`
	DriverName string `json:"driver_name"`
	PortName   string `json:"port_name"`
	Location   string `json:"location"`
	Comment    string `json:"comment"`
	Status     uint32 `json:"status"`
	Attributes uint32 `json:"attributes"`
	Default    bool   `json:"is_default"`
	Network    bool   `json:"is_network"`
	Shared     bool   `json:"is_shared"`
	Jobs       uint32 `json:"active_jobs"`
}

type PrintJob struct {
	JobID        uint32
	PrinterName  string
	MachineName  string
	UserName     string
	Document     string
	DataType     string
	Status       uint32
	Priority     uint32
	Position     uint32
	TotalPages   uint32
	PagesPrinted uint32
	SizeBytes    uint32
	Submitted    time.Time
	Color        bool
}

type DatabaseStore interface {
	UpsertPrinter(p Printer) error
	GetPrinterNames() ([]string, error)
	DeletePrinter(name string) error
	UpsertJob(job PrintJob) error
	GetJobIDs(printerName string) (map[uint32]bool, error)
	MarkJobCompleted(jobID uint32, printerName string, pagesPrinted uint32, sizeBytes uint32, success bool, cost float64, currency string) error
	CleanOldJobs(before time.Time) error
}
