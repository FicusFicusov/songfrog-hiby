//go:build windows && !songfrogusb

package main

import (
	"context"
	"golang.org/x/sys/windows"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

const desktopInterval = 12

func wstr(s string) *uint16 { return windows.StringToUTF16Ptr(s) }
func configureADB(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
}
func adbCandidates() []string {
	var list []string
	if dir := os.Getenv("LOCALAPPDATA"); dir != "" {
		list = append(list, filepath.Join(dir, "Android", "Sdk", "platform-tools", "adb.exe"))
	}
	for _, key := range []string{"ANDROID_HOME", "ANDROID_SDK_ROOT"} {
		if dir := os.Getenv(key); dir != "" {
			list = append(list, filepath.Join(dir, "platform-tools", "adb.exe"))
		}
	}
	if p, err := exec.LookPath("adb.exe"); err == nil {
		list = append(list, p)
	}
	return list
}

func usbWritable(dir string) bool {
	// Directory permissions can be checked without creating any test files.
	h, err := windows.CreateFile(wstr(dir), 0x0002, /* FILE_ADD_FILE */
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return false
	}
	windows.CloseHandle(h)
	var flags uint32
	root := filepath.VolumeName(dir) + "\\"
	return windows.GetVolumeInformation(wstr(root), nil, 0, nil, nil, &flags, nil, 0) == nil && flags&windows.FILE_READ_ONLY_VOLUME == 0
}

func usbVolumes() []string {
	drives, err := windows.GetLogicalDrives()
	if err != nil {
		return nil
	}
	paths := []string{}
	for i := 0; i < 26; i++ {
		if drives&(1<<i) == 0 {
			continue
		}
		root := string(rune('A'+i)) + ":\\"
		kind := windows.GetDriveType(wstr(root))
		if kind != windows.DRIVE_REMOVABLE && kind != windows.DRIVE_FIXED {
			continue
		}
		if strings.EqualFold(filepath.VolumeName(root), os.Getenv("SystemDrive")) {
			continue
		}
		var fs [32]uint16
		if windows.GetVolumeInformation(wstr(root), nil, 0, nil, nil, nil, &fs[0], uint32(len(fs))) != nil {
			continue
		}
		switch strings.ToLower(windows.UTF16ToString(fs[:])) {
		case "exfat", "fat", "fat32":
			paths = append(paths, root)
		}
	}
	return paths
}

func readBus(ctx context.Context) (b usbBus) {
	devs, err := windows.SetupDiGetClassDevsEx(nil, "USB", 0, windows.DIGCF_PRESENT|windows.DIGCF_ALLCLASSES, 0, "")
	if err != nil {
		return
	}
	defer devs.Close()
	for i := 0; ctx.Err() == nil; i++ {
		dev, err := devs.EnumDeviceInfo(i)
		if err != nil {
			break
		}
		prop, err := devs.DeviceRegistryProperty(dev, windows.SPDRP_COMPATIBLEIDS)
		if err != nil {
			continue
		}
		ids, _ := prop.([]string)
		for _, id := range ids {
			switch strings.ToUpper(id) {
			case "USB\\CLASS_FF&SUBCLASS_42&PROT_01":
				name, _ := devs.DeviceInstanceID(dev)
				b.adb += name + ";"
			case "USB\\CLASS_08":
				if name, _ := devs.DeviceInstanceID(dev); strings.HasPrefix(strings.ToUpper(name), "USB\\VID_32BB") {
					b.storage = name
				}
			}
		}
	}
	return
}
