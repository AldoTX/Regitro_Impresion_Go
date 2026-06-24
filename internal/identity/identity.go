package identity

import (
	"fmt"
	"net"
	"os"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	iphlpapi               = windows.NewLazySystemDLL("Iphlpapi.dll")
	procGetAdaptersInfo    = iphlpapi.NewProc("GetAdaptersInfo")
	procGetAdaptersAddress = iphlpapi.NewProc("GetAdaptersAddresses")
	kernel32               = windows.NewLazySystemDLL("kernel32.dll")
	procGetComputerNameExW = kernel32.NewProc("GetComputerNameExW")
	advapi32               = windows.NewLazySystemDLL("Advapi32.dll")
	procGetUserNameW       = advapi32.NewProc("GetUserNameW")
)

const (
	// maxAdapterName = MAX_ADAPTER_NAME_LENGTH (256) + 4 de padding.
	maxAdapterName = 256
	// maxDescription = MAX_ADAPTER_DESCRIPTION_LENGTH (128) + 4 de padding.
	// OJO: 128, no 256. Usar 256 desplaza AddressLength/Address y la MAC sale vacia.
	maxDescription = 128
	// ifMaxPhysAddressLen = MAX_ADAPTER_ADDRESS_LENGTH (8).
	ifMaxPhysAddressLen = 8
)

type ipAdapterInfo struct {
	Next                *ipAdapterInfo
	ComboIndex          int32
	AdapterName         [maxAdapterName + 4]byte
	Description         [maxDescription + 4]byte
	AddressLength       uint32
	Address             [ifMaxPhysAddressLen]byte
	Index               uint32
	Type                uint32
	DhcpEnabled         uint32
	CurrentIpAddress    *ipAddrString
	IpAddressList       ipAddrString
	GatewayList         ipAddrString
	DhcpServer          ipAddrString
	HaveWins            bool
	PrimaryWinsServer   ipAddrString
	SecondaryWinsServer ipAddrString
	LeaseObtained       int64
	LeaseExpires        int64
}

type ipAddrString struct {
	Next      *ipAddrString
	IpAddress [16]byte
	IpMask    [16]byte
	Context   uint32
}

type sockaddr struct {
	Family uint16
	Data   [14]byte
}

// GetMACAddress devuelve la MAC del primer adaptador físico activo.
// Cadena vacia si no se detecta.
func GetMACAddress() (string, error) {
	var bufLen uint32 = 0
	r, _, _ := procGetAdaptersInfo.Call(0, uintptr(unsafe.Pointer(&bufLen)))
	if r != 0 && r != uintptr(syscall.ERROR_BUFFER_OVERFLOW) {
		return "", fmt.Errorf("GetAdaptersInfo size query: errno=%d", r)
	}
	if bufLen == 0 {
		return "", nil
	}

	buf := make([]byte, bufLen)
	r, _, _ = procGetAdaptersInfo.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&bufLen)))
	if r != 0 {
		return "", fmt.Errorf("GetAdaptersInfo: errno=%d", r)
	}

	cur := (*ipAdapterInfo)(unsafe.Pointer(&buf[0]))
	for cur != nil {
		if cur.AddressLength > 0 && cur.AddressLength <= ifMaxPhysAddressLen {
			mac := make([]byte, cur.AddressLength)
			copy(mac, cur.Address[:cur.AddressLength])
			if !isZeroMAC(mac) {
				return formatMAC(mac), nil
			}
		}
		if cur.Next == nil {
			break
		}
		nextAddr := uintptr(unsafe.Pointer(cur.Next))
		cur = (*ipAdapterInfo)(unsafe.Pointer(nextAddr))
	}
	return "", nil
}

func isZeroMAC(b []byte) bool {
	for _, v := range b {
		if v != 0 {
			return false
		}
	}
	return true
}

func formatMAC(b []byte) string {
	parts := make([]string, len(b))
	for i, v := range b {
		parts[i] = fmt.Sprintf("%02X", v)
	}
	return strings.Join(parts, ":")
}

// GetMachineName devuelve el nombre NETBIOS del equipo.
func GetMachineName() string {
	const nameTypeNetBIOS = 1
	size := uint32(256)
	buf := make([]uint16, size)
	r, _, _ := procGetComputerNameExW.Call(
		uintptr(nameTypeNetBIOS),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&size)),
	)
	if r == 0 {
		return windows.UTF16ToString(buf[:size])
	}
	if host, err := os.Hostname(); err == nil {
		return host
	}
	return ""
}

// GetCurrentUser devuelve el usuario de Windows (sin dominio).
func GetCurrentUser() string {
	size := uint32(256)
	buf := make([]uint16, size)
	r, _, _ := procGetUserNameW.Call(
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&size)),
	)
	if r != 0 {
		return ""
	}
	full := windows.UTF16ToString(buf[:size])
	if idx := strings.LastIndex(full, `\`); idx >= 0 {
		return full[idx+1:]
	}
	return full
}

// GetLocalIP devuelve la primera IP IPv4 no-loopback activa.
// Cadena vacia si no se detecta.
func GetLocalIP() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagLoopback != 0 || iface.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil || ip.IsLoopback() {
				continue
			}
			ip4 := ip.To4()
			if ip4 == nil {
				continue
			}
			return ip4.String()
		}
	}
	return ""
}

// GetOSVersion devuelve algo como "Windows 11" o "Windows 10".
func GetOSVersion() string {
	v := windows.RtlGetVersion()
	major := v.MajorVersion
	minor := v.MinorVersion
	build := v.BuildNumber

	switch {
	case major == 10 && build >= 22000:
		return "Windows 11"
	case major == 10:
		return "Windows 10"
	case major == 6 && minor == 3:
		return "Windows 8.1"
	case major == 6 && minor == 2:
		return "Windows 8"
	case major == 6 && minor == 1:
		return "Windows 7"
	default:
		return fmt.Sprintf("Windows %d.%d", major, minor)
	}
}

// Snapshot junta todos los datos del host en una sola estructura.
type Snapshot struct {
	MachineName string
	OSVersion   string
	CurrentUser string
	MACAddress  string
	LocalIP     string
}

func Collect() Snapshot {
	return Snapshot{
		MachineName: GetMachineName(),
		OSVersion:   GetOSVersion(),
		CurrentUser: GetCurrentUser(),
		MACAddress:  safeGet(GetMACAddress),
		LocalIP:     GetLocalIP(),
	}
}

func safeGet(f func() (string, error)) string {
	v, err := f()
	if err != nil {
		return ""
	}
	return v
}
