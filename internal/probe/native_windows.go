//go:build windows

package probe

import (
	"context"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

// Only system DLLs; no CGo, third-party DLL or USB control/IOCTL entry points.
var (
	setup               = syscall.NewLazyDLL(filepath.Join(os.Getenv("SystemRoot"), "System32", "setupapi.dll"))
	config              = syscall.NewLazyDLL(filepath.Join(os.Getenv("SystemRoot"), "System32", "cfgmgr32.dll"))
	getClassDevs        = setup.NewProc("SetupDiGetClassDevsW")
	enumDeviceInfo      = setup.NewProc("SetupDiEnumDeviceInfo")
	getInstanceID       = setup.NewProc("SetupDiGetDeviceInstanceIdW")
	getRegistryProperty = setup.NewProc("SetupDiGetDeviceRegistryPropertyW")
	getDeviceProperty   = setup.NewProc("SetupDiGetDevicePropertyW")
	destroyInfo         = setup.NewProc("SetupDiDestroyDeviceInfoList")
	enumClasses         = config.NewProc("CM_Enumerate_Classes")
	getInterfaceSize    = config.NewProc("CM_Get_Device_Interface_List_SizeW")
	getInterfaceList    = config.NewProc("CM_Get_Device_Interface_ListW")
)

type guid struct {
	D1     uint32
	D2, D3 uint16
	D4     [8]byte
}
type devInfo struct {
	Size     uint32
	Class    guid
	DevInst  uint32
	Reserved uintptr
}
type propertyKey struct {
	Format guid
	ID     uint32
}

// Values from Microsoft's devpkey.h, not device-specific guesses:
// https://github.com/microsoft/win32metadata/blob/main/generation/WinSDK/RecompiledIdlHeaders/shared/devpkey.h
var driverFormat = guid{0xa8b865dd, 0x2e3d, 0x4094, [8]byte{0xad, 0x97, 0xe5, 0x93, 0xa7, 0x0c, 0x75, 0xd6}}
var parentKey = propertyKey{guid{0x4340a6c5, 0x93fa, 0x4706, [8]byte{0x97, 0x2c, 0x7b, 0x64, 0x80, 0x08, 0xa5, 0xa7}}, 8}

type Native struct{}

func (Native) Enumerate(ctx context.Context) ([]Device, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	usb, _ := syscall.UTF16PtrFromString("USB")
	// DIGCF_PRESENT | DIGCF_ALLCLASSES. Never returns disconnected historic nodes.
	h, _, callErr := getClassDevs.Call(0, uintptr(unsafe.Pointer(usb)), 0, 0x2|0x4)
	if h == ^uintptr(0) {
		return nil, fmt.Errorf("SetupDiGetClassDevsW: %w", callErr)
	}
	defer destroyInfo.Call(h)
	devices := []Device{}
	for index := uintptr(0); ; index++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		info := devInfo{}
		info.Size = uint32(unsafe.Sizeof(info))
		ok, _, err := enumDeviceInfo.Call(h, index, uintptr(unsafe.Pointer(&info)))
		if ok == 0 {
			if err == syscall.Errno(259) { // ERROR_NO_MORE_ITEMS
				break
			}
			return nil, fmt.Errorf("SetupDiEnumDeviceInfo: %w", err)
		}
		idBuffer := make([]uint16, 1024)
		ok, _, err = getInstanceID.Call(h, uintptr(unsafe.Pointer(&info)), uintptr(unsafe.Pointer(&idBuffer[0])), uintptr(len(idBuffer)), 0)
		if ok == 0 {
			return nil, fmt.Errorf("SetupDiGetDeviceInstanceIdW: %w", err)
		}
		id := syscall.UTF16ToString(idBuffer)
		vid, _, valid := ParseUSBID(id)
		if !valid || vid != VendorID {
			continue
		}
		d := Device{InstanceID: id, Interfaces: []Interface{}}
		readReg := func(property uint32) []byte {
			data, err := readRegistry(h, &info, property)
			if err != nil {
				d.Warnings = append(d.Warnings, fmt.Sprintf("PnP property %d: %v", property, err))
			}
			return data
		}
		readKey := func(key propertyKey) string {
			data, err := readDeviceKey(h, &info, key)
			if err != nil {
				d.Warnings = append(d.Warnings, fmt.Sprintf("device property %s/%d: %v", key.Format, key.ID, err))
			}
			return firstString(data)
		}
		d.Description = firstString(readReg(0)) // SPDRP_DEVICEDESC
		d.Service = firstString(readReg(4))     // SPDRP_SERVICE
		d.HardwareIDs = multiString(readReg(1))
		d.LocationPaths = multiString(readReg(35))
		d.DriverVersion = readKey(propertyKey{driverFormat, 3})
		d.DriverINF = readKey(propertyKey{driverFormat, 5})
		d.DriverProvider = readKey(propertyKey{driverFormat, 9})
		d.ParentID = readKey(parentKey)
		caps := readReg(15)
		if len(caps) == 4 && binary.LittleEndian.Uint32(caps)&0x10 != 0 {
			d.SerialCandidate = id[strings.LastIndex(id, `\`)+1:]
			d.SerialSource = "PnP instance suffix with CM_DEVCAP_UNIQUEID; USB descriptor not read"
		}
		devices = append(devices, d)
	}
	if len(devices) == 0 {
		return devices, nil
	}
	classes, err := interfaceClasses(ctx)
	if err != nil {
		return nil, err
	}
	for i := range devices {
		for _, class := range classes {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			paths, err := interfacePaths(class, devices[i].InstanceID)
			if err != nil {
				devices[i].Warnings = append(devices[i].Warnings, fmt.Sprintf("interface %s: %v", class, err))
				continue
			}
			for _, path := range paths {
				devices[i].Interfaces = append(devices[i].Interfaces, Interface{ClassGUID: class.String(), Path: path})
			}
		}
	}
	return devices, nil
}

// https://learn.microsoft.com/en-us/windows/win32/api/fileapi/nf-fileapi-createfilew
// desiredAccess=0, OPEN_EXISTING and shared access: acquire and immediately close
// a metadata-only handle. Never request GENERIC_WRITE, ReadFile or DeviceIoControl.
func (Native) OpenMetadata(ctx context.Context, path string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	h, err := syscall.CreateFile(name, 0, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		return fmt.Errorf("CreateFileW(access=0): %w", err)
	}
	if err := syscall.CloseHandle(h); err != nil {
		return fmt.Errorf("CloseHandle: %w", err)
	}
	return ctx.Err()
}

func readRegistry(h uintptr, info *devInfo, property uint32) ([]byte, error) {
	return readBuffer(func(buffer []byte, required *uint32) (uintptr, error) {
		ok, _, err := getRegistryProperty.Call(h, uintptr(unsafe.Pointer(info)), uintptr(property), 0, uintptr(unsafe.Pointer(&buffer[0])), uintptr(len(buffer)), uintptr(unsafe.Pointer(required)))
		return ok, err
	})
}

func readDeviceKey(h uintptr, info *devInfo, key propertyKey) ([]byte, error) {
	return readBuffer(func(buffer []byte, required *uint32) (uintptr, error) {
		var kind uint32
		ok, _, err := getDeviceProperty.Call(h, uintptr(unsafe.Pointer(info)), uintptr(unsafe.Pointer(&key)), uintptr(unsafe.Pointer(&kind)), uintptr(unsafe.Pointer(&buffer[0])), uintptr(len(buffer)), uintptr(unsafe.Pointer(required)), 0)
		return ok, err
	})
}

func readBuffer(call func([]byte, *uint32) (uintptr, error)) ([]byte, error) {
	size := uint32(1024)
	for attempt := 0; attempt < 3; attempt++ {
		if size == 0 || size > 1<<20 {
			return nil, fmt.Errorf("invalid property size: %d", size)
		}
		buffer := make([]byte, size)
		var required uint32
		ok, err := call(buffer, &required)
		if ok != 0 {
			if required > uint32(len(buffer)) {
				return nil, fmt.Errorf("property size exceeds buffer")
			}
			return buffer[:required], nil
		}
		if err != syscall.ERROR_INSUFFICIENT_BUFFER {
			return nil, err
		}
		size = required
	}
	return nil, fmt.Errorf("property kept changing size")
}

// https://learn.microsoft.com/en-us/windows/win32/api/cfgmgr32/nf-cfgmgr32-cm_enumerate_classes
func interfaceClasses(ctx context.Context) ([]guid, error) {
	var classes []guid
	for index := uintptr(0); index < 65536; index++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var g guid
		code, _, _ := enumClasses.Call(index, uintptr(unsafe.Pointer(&g)), 1)
		if code == 0x25 {
			return classes, nil
		} // CR_NO_SUCH_VALUE
		if code == 0x1f {
			continue
		} // CR_INVALID_DATA: documented skippable entry
		if code != 0 {
			return nil, fmt.Errorf("CM_Enumerate_Classes: CONFIGRET 0x%x", code)
		}
		classes = append(classes, g)
	}
	return nil, fmt.Errorf("too many interface classes")
}

// https://learn.microsoft.com/en-us/windows/win32/api/cfgmgr32/nf-cfgmgr32-cm_get_device_interface_listw
func interfacePaths(class guid, id string) ([]string, error) {
	deviceID, err := syscall.UTF16PtrFromString(id)
	if err != nil {
		return nil, err
	}
	for attempt := 0; attempt < 3; attempt++ {
		var size uint32
		code, _, _ := getInterfaceSize.Call(uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&class)), uintptr(unsafe.Pointer(deviceID)), 0) // PRESENT=0
		if code != 0 {
			return nil, fmt.Errorf("CM_Get_Device_Interface_List_SizeW: CONFIGRET 0x%x", code)
		}
		if size <= 1 {
			return nil, nil
		}
		if size > 1<<20 {
			return nil, fmt.Errorf("interface list too large: %d", size)
		}
		buffer := make([]uint16, size)
		code, _, _ = getInterfaceList.Call(uintptr(unsafe.Pointer(&class)), uintptr(unsafe.Pointer(deviceID)), uintptr(unsafe.Pointer(&buffer[0])), uintptr(size), 0)
		if code == 0x1a {
			continue
		} // CR_BUFFER_SMALL: retry size after hotplug
		if code != 0 {
			return nil, fmt.Errorf("CM_Get_Device_Interface_ListW: CONFIGRET 0x%x", code)
		}
		return splitUTF16(buffer), nil
	}
	return nil, fmt.Errorf("interface list kept changing during enumeration")
}

func (g guid) String() string {
	return fmt.Sprintf("{%08x-%04x-%04x-%x-%x}", g.D1, g.D2, g.D3, g.D4[:2], g.D4[2:])
}

func multiString(data []byte) []string {
	words := make([]uint16, len(data)/2)
	for i := range words {
		words[i] = binary.LittleEndian.Uint16(data[2*i:])
	}
	return splitUTF16(words)
}

func splitUTF16(words []uint16) []string {
	result := []string{}
	start := 0
	for i, ch := range words {
		if ch != 0 {
			continue
		}
		if i == start {
			break
		}
		result = append(result, string(utf16.Decode(words[start:i])))
		start = i + 1
	}
	return result
}

func firstString(data []byte) string {
	values := multiString(data)
	if len(values) == 0 {
		return ""
	}
	return values[0]
}
