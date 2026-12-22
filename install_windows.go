// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package main

import (
	"errors"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Create a protected directory before writing any secrets. The service
// account is granted access separately during service registration.
func makeInstallDir(path string) error {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	parent, err := windows.UTF16PtrFromString(filepath.Dir(path))
	if err != nil {
		return err
	}
	volume := make([]uint16, 32768)
	if err := windows.GetVolumePathName(parent, &volume[0], uint32(len(volume))); err != nil {
		return err
	}
	var flags uint32
	if err := windows.GetVolumeInformation(&volume[0], nil, 0, nil, nil, &flags, nil, 0); err != nil {
		return err
	}
	if flags&windows.FILE_PERSISTENT_ACLS == 0 {
		return errors.New("Installationsordner auf einem Datenträger mit Zugriffsrechten wie NTFS wählen")
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	// Inherit only the installing account, local administrators and SYSTEM.
	acl := "D:P(A;OICI;FA;;;" + user.User.Sid.String() + ")(A;OICI;FA;;;BA)(A;OICI;FA;;;SY)"
	sd, err := windows.SecurityDescriptorFromString(acl)
	if err != nil {
		return err
	}
	var sa windows.SecurityAttributes
	sa.Length = uint32(unsafe.Sizeof(sa))
	sa.SecurityDescriptor = sd
	return windows.CreateDirectory(name, &sa)
}

func isAdministrator() bool { return windows.GetCurrentProcessToken().IsElevated() }
