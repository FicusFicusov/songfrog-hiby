//go:build songfrogbundle && (windows || (linux && songfrogdesktop)) && !songfrogusb

package main

import _ "embed"

//go:embed build/usb/sfusb
var portableHelper []byte

func init() { portableImage = portableHelper }
