// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

//go:build !cpuonly && windows && amd64

package meshstick

import (
	"context"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	winDLL        = windows.NewLazySystemDLL("winusb.dll")
	winInitialize = winDLL.NewProc("WinUsb_Initialize")
	winFree       = winDLL.NewProc("WinUsb_Free")
	winDescriptor = winDLL.NewProc("WinUsb_GetDescriptor")
	winInterface  = winDLL.NewProc("WinUsb_QueryInterfaceSettings")
	winPipe       = winDLL.NewProc("WinUsb_QueryPipe")
	winPolicy     = winDLL.NewProc("WinUsb_SetPipePolicy")
	winRead       = winDLL.NewProc("WinUsb_ReadPipe")
	winWrite      = winDLL.NewProc("WinUsb_WritePipe")
)

type winUSB struct{}

func loadWinUSB() (windowsBackend, error) {
	for _, proc := range []*windows.LazyProc{winInitialize, winFree, winDescriptor, winInterface, winPipe, winPolicy, winRead, winWrite} {
		if proc.Find() != nil {
			return nil, failure{DriverMissing, "WinUSB ist auf diesem System nicht verfügbar."}
		}
	}
	return winUSB{}, nil
}

func winError(err error) error {
	switch err {
	case windows.ERROR_ACCESS_DENIED:
		return failure{AccessDenied, "Keine Berechtigung für den Meshstick."}
	case windows.ERROR_BUSY, windows.ERROR_SHARING_VIOLATION, windows.ERROR_LOCK_VIOLATION:
		return errBusy
	case windows.ERROR_FILE_NOT_FOUND, windows.ERROR_PATH_NOT_FOUND, windows.ERROR_DEVICE_NOT_CONNECTED, windows.ERROR_NO_SUCH_DEVICE, windows.ERROR_INVALID_HANDLE:
		return failure{Disconnected, "Meshstick wurde getrennt."}
	case windows.ERROR_SEM_TIMEOUT, windows.ERROR_TIMEOUT:
		return failure{Timeout, "Zeitüberschreitung am Meshstick."}
	case windows.ERROR_NOT_SUPPORTED, windows.ERROR_BAD_DEVICE, windows.ERROR_INVALID_FUNCTION:
		return failure{Unsupported, "USB-Schnittstelle unterstützt die Messung nicht."}
	}
	return failure{Unknown, "Fehler beim Zugriff auf den Meshstick über WinUSB."}
}

// WinUSB's installer registers a device-specific interface GUID. Only use
// active symbolic links returned by the system for this exact instance.
func winInterfacePath(set windows.DevInfo, dev *windows.DevInfoData, id string) (string, error) {
	service, err := set.DeviceRegistryProperty(dev, windows.SPDRP_SERVICE)
	if err == windows.ERROR_ACCESS_DENIED {
		return "", winError(err)
	}
	name, _ := service.(string)
	if !strings.EqualFold(name, "winusb") {
		return "", errWinDriver
	}
	h, err := set.OpenDevRegKey(dev, windows.DICS_FLAG_GLOBAL, 0, windows.DIREG_DEV, registry.QUERY_VALUE)
	if err != nil {
		if err == windows.ERROR_ACCESS_DENIED {
			return "", winError(err)
		}
		return "", errWinDriver
	}
	key := registry.Key(h)
	defer key.Close()
	var guids []string
	for _, field := range []string{"DeviceInterfaceGUIDs", "DeviceInterfaceGUID"} {
		if values, _, err := key.GetStringsValue(field); err == nil {
			guids = append(guids, values...)
		} else if single, _, err := key.GetStringValue(field); err == nil {
			guids = append(guids, single)
		}
	}
	for _, value := range guids {
		if len(value) != 38 || value[0] != '{' || value[37] != '}' {
			continue
		}
		guid, err := windows.GUIDFromString(value)
		if err != nil {
			continue
		}
		paths, err := windows.CM_Get_Device_Interface_List(id, &guid, windows.CM_GET_DEVICE_INTERFACE_LIST_PRESENT)
		if err == nil && len(paths) == 1 && paths[0] != "" {
			return paths[0], nil
		}
	}
	return "", errWinDriver
}

func discoverWinUSB(want string) ([]string, string, error) {
	set, err := windows.SetupDiGetClassDevsEx(nil, "USB", 0, windows.DIGCF_ALLCLASSES|windows.DIGCF_PRESENT, 0, "")
	if err != nil {
		return nil, "", winError(err)
	}
	defer set.Close()
	var roots []string
	var candidates []winCandidate
	for i := 0; ; i++ {
		dev, err := set.EnumDeviceInfo(i)
		if err == windows.ERROR_NO_MORE_ITEMS {
			break
		}
		if err != nil {
			return nil, "", winError(err)
		}
		id, err := set.DeviceInstanceID(dev)
		if err != nil {
			return nil, "", winError(err)
		}
		root := strings.HasPrefix(strings.ToUpper(id), `USB\ROOT_HUB`)
		if !root && !winBridge(id) {
			continue
		}
		value, _ := set.DeviceRegistryProperty(dev, windows.SPDRP_LOCATION_PATHS)
		locations, _ := value.([]string)
		location := winLocation(locations)
		if root {
			roots = append(roots, location)
			continue
		}
		path, issue := winInterfacePath(set, dev, id)
		candidates = append(candidates, winCandidate{location, path, issue})
	}
	return selectWinPort(roots, candidates, want)
}

func (winUSB) devices() ([]string, error) {
	ports, _, err := discoverWinUSB("")
	return ports, err
}

// Check the actual device and the default interface's two bulk pipes before
// allowing the first CH341 write. WinUSB reports pipes by index, not address.
func checkWinBridge(handle uintptr) error {
	var desc descriptor
	var n uint32
	ok, _, err := winDescriptor.Call(handle, 1, 0, 0, uintptr(unsafe.Pointer(&desc)), unsafe.Sizeof(desc), uintptr(unsafe.Pointer(&n)))
	if ok == 0 {
		return winError(err)
	}
	if uintptr(n) != unsafe.Sizeof(desc) || desc.vendor != 0x1a86 || desc.product != 0x5512 {
		return failure{Unsupported, "Unerwartete USB-Gerätekennung."}
	}
	var iface [9]byte
	ok, _, err = winInterface.Call(handle, 0, uintptr(unsafe.Pointer(&iface)))
	if ok == 0 {
		return winError(err)
	}
	return checkWinPipes(iface, func(i byte, pipe *winPipeInfo) error {
		if ok, _, err := winPipe.Call(handle, 0, uintptr(i), uintptr(unsafe.Pointer(pipe))); ok == 0 {
			return winError(err)
		}
		return nil
	})
}

func (winUSB) scan(ctx context.Context, port string, frequencies []int64, narrow bool, focus func() []int, emit func([]float64) error) error {
	_, path, err := discoverWinUSB(port)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return errWinDriver
	}
	file, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		return winError(err)
	}
	defer windows.CloseHandle(file)
	// A device with a serial number can retain its interface path when moved
	// between enumeration and CreateFile. Check the physical port again.
	if _, current, err := discoverWinUSB(port); err != nil {
		return err
	} else if current != path {
		return failure{Disconnected, "Meshstick-Anschluss wurde geändert."}
	}
	var handle uintptr
	if ok, _, err := winInitialize.Call(uintptr(file), uintptr(unsafe.Pointer(&handle))); ok == 0 {
		return winError(err)
	}
	defer winFree.Call(handle)
	if err := checkWinBridge(handle); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// WinUSB requires FILE_FLAG_OVERLAPPED on the file handle even for
	// synchronous I/O. Bound each direction using PIPE_TRANSFER_TIMEOUT.
	var readMS, writeMS uint32
	bridge := &ch341{bulk: func(ep byte, data []byte, timeout uint32) (int, error) {
		proc, last := winWrite, &writeMS
		if ep == readEP {
			proc, last = winRead, &readMS
		}
		if *last != timeout {
			if ok, _, err := winPolicy.Call(handle, uintptr(ep), 3, 4, uintptr(unsafe.Pointer(&timeout))); ok == 0 {
				return 0, winError(err)
			}
			*last = timeout
		}
		var n uint32
		if ok, _, err := proc.Call(handle, uintptr(ep), uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), uintptr(unsafe.Pointer(&n)), 0); ok == 0 {
			return 0, winError(err)
		}
		return int(n), nil
	}}
	r := radio{bus: bridge, narrow: narrow}
	return r.scanFocused(ctx, frequencies, focus, emit)
}
