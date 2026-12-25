//go:build !windows && (darwin || songfrogdesktop || songfrogusb)

package main

import "syscall"

func usbWritable(path string) bool { return syscall.Access(path, 2) == nil }
