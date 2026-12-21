package main

import (
	"bytes"
	"errors"
	"net"
	"sort"
	"strings"
	"unicode"

	"github.com/godbus/dbus/v5"
)

type inventory = map[dbus.ObjectPath]map[string]map[string]dbus.Variant
type pairedDevice struct {
	local, peer mac
	name        string
	connected   bool
}

func readMAC(v dbus.Variant) (mac, bool) {
	s, _ := v.Value().(string)
	a, err := net.ParseMAC(s)
	if err != nil || len(a) != 6 || mac(a) == (mac{}) {
		return mac{}, false
	}
	return mac(a), true
}

// Only use existing BR/EDR pairings. A service cache can be empty until
// tethering starts, so accept the Bluetooth phone class as well as NAP.
func pairedPhones(objects inventory) []pairedDevice {
	var list []pairedDevice
	for _, obj := range objects {
		dev := obj["org.bluez.Device1"]
		if dev == nil || dev["Paired"].Value() != true || dev["Blocked"].Value() == true || dev["AddressType"].Value() == "random" {
			continue
		}
		class, _ := dev["Class"].Value().(uint32)
		phone := class&0x1f00 == 0x0200 || dev["Icon"].Value() == "phone"
		services, _ := dev["UUIDs"].Value().([]string)
		for _, s := range services {
			if strings.EqualFold(s, "00001116-0000-1000-8000-00805f9b34fb") {
				phone = true
			}
		}
		if !phone {
			continue
		}
		path, _ := dev["Adapter"].Value().(dbus.ObjectPath)
		adapter := objects[path]["org.bluez.Adapter1"]
		if adapter["Powered"].Value() != true {
			continue
		}
		local, ok := readMAC(adapter["Address"])
		if !ok {
			continue
		}
		addr, ok := readMAC(dev["Address"])
		if !ok || local == addr {
			continue
		}
		name, _ := dev["Alias"].Value().(string)
		name = strings.TrimSpace(strings.Map(func(r rune) rune {
			if !unicode.IsPrint(r) {
				return -1
			}
			return r
		}, name))
		if name == "" {
			name = "Phone"
		}
		connected, _ := dev["Connected"].Value().(bool)
		list = append(list, pairedDevice{local: local, peer: addr, name: name, connected: connected})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].connected != list[j].connected {
			return list[i].connected
		}
		return bytes.Compare(list[i].peer[:], list[j].peer[:]) < 0
	})
	return list
}

// An adapter that is off needs a different instruction from an empty list.
func availablePhones(objects inventory) ([]pairedDevice, error) {
	for _, obj := range objects {
		if obj["org.bluez.Adapter1"]["Powered"].Value() == true {
			return pairedPhones(objects), nil
		}
	}
	return nil, errors.New("Bluetooth adapter unavailable")
}
