package spooler

import (
	"math"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	maxUserModeAddr = 0x0008000000000000
	minValidAddr    = 0x10000
)

func isValidPtr(ptr uintptr) bool {
	if ptr == 0 || ptr == math.MaxUint64 {
		return false
	}
	if ptr < minValidAddr {
		return false
	}
	if ptr >= maxUserModeAddr {
		return false
	}
	return true
}

type printerInfo2Raw struct {
	ServerName         uintptr
	PrinterName        uintptr
	ShareName          uintptr
	PortName           uintptr
	DriverName         uintptr
	Comment            uintptr
	Location           uintptr
	DevMode            uintptr
	SepFile            uintptr
	PrintProcessor     uintptr
	DataType           uintptr
	Parameters         uintptr
	SecurityDescriptor uintptr
	Attributes         uint32
	Priority           uint32
	DefaultPriority    uint32
	StartTime          uint32
	UntilTime          uint32
	Status             uint32
	Jobs               uint32
	AveragePPM         uint32
}

func EnumPrintersAll() ([]Printer, error) {
	flags := uint32(PRINTER_ENUM_LOCAL | PRINTER_ENUM_CONNECTIONS)
	buf, count, err := EnumPrinters(flags, nil, 2)
	if err != nil {
		return nil, err
	}

	const structSize = 136
	var printers []Printer

	for i := uint32(0); i < count; i++ {
		offset := i * structSize
		if int(offset)+structSize > len(buf) {
			break
		}
		raw := (*printerInfo2Raw)(unsafe.Pointer(&buf[offset]))

		p := Printer{
			Name:       readUTF16(raw.PrinterName),
			DriverName: readUTF16(raw.DriverName),
			PortName:   readUTF16(raw.PortName),
			Location:   readUTF16(raw.Location),
			Comment:    readUTF16(raw.Comment),
			Status:     raw.Status,
			Attributes: raw.Attributes,
			Default:    (raw.Attributes & PRINTER_ENUM_DEFAULT) != 0,
			Network:    (raw.Attributes & 0x00000010) != 0,
			Shared:     (raw.Attributes & PRINTER_ATTRIBUTE_SHARED) != 0,
			Jobs:       raw.Jobs,
		}
		printers = append(printers, p)
	}
	return printers, nil
}

func GetDefaultPrinterName() string {
	name, err := GetDefaultPrinter()
	if err != nil {
		return ""
	}
	return name
}

func readUTF16(ptr uintptr) string {
	if !isValidPtr(ptr) {
		return ""
	}
	s := windows.UTF16PtrToString((*uint16)(unsafe.Pointer(ptr)))
	return strings.TrimRight(s, "\x00")
}

type devModeHeader struct {
	DeviceName       [32]uint16
	SpecVersion      uint16
	DriverVersion    uint16
	Size             uint16
	DriverExtra      uint16
	Fields           uint32
	Orientation      int16
	PaperSize        int16
	PaperLength      int16
	PaperWidth       int16
	Scale            int16
	Copies           int16
	DefaultSource    int16
	PrintQuality     int16
	Color            int16
	Duplex           int16
	YResolution      int16
	TTOption         int16
	Collate          int16
	FormName         [32]uint16
	LogPixels        uint16
	BitsPerPel       uint32
	PelsWidth        uint32
	PelsHeight       uint32
	DisplayFlags     uint32
	DisplayFrequency uint32
	ICMMethod        uint32
	ICMIntent        uint32
	MediaType        uint32
	DitherType       uint32
	Reserved1        uint32
	Reserved2        uint32
	PanningWidth     uint32
	PanningHeight    uint32
}

func readColorFromDevMode(devModePtr uintptr) bool {
	if !isValidPtr(devModePtr) {
		return false
	}
	dm := (*devModeHeader)(unsafe.Pointer(devModePtr))
	return dm.Color == DMCOLOR_COLOR
}

func getStringFromBuffer(ptr uintptr) string {
	if !isValidPtr(ptr) {
		return ""
	}
	return windows.UTF16PtrToString((*uint16)(unsafe.Pointer(ptr)))
}
