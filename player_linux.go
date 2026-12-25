//go:build linux && !songfrogusb && !songfrogdesktop

package main

import (
	"fmt"
	"os"
)

func main() {
	if os.Getenv("COMPAS_APP_PROTOCOL") != "" {
		if err := compas(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if err := startPlayer(radio); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
