package main

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"sort"
	"strings"
	"unicode"

	"github.com/godbus/dbus/v5"
)

type inventory = map[dbus.ObjectPath]map[string]map[string]dbus.Variant
type pairedDevice struct {
	local, peer                          mac
	name, playerName                     string
	connected, acceptsPAN, idleAtStartup bool
}

// Only display labels from BlueZ. Never use a display name to grant access.
func displayName(props map[string]dbus.Variant, fallback string) string {
	for _, key := range []string{"Alias", "Name"} {
		value, _ := props[key].Value().(string)
		name := strings.TrimSpace(strings.Map(func(r rune) rune {
			if !unicode.IsPrint(r) {
				return -1
			}
			return r
		}, value))
		if name != "" {
			return name
		}
	}
	return fallback
}

func readMAC(v dbus.Variant) (mac, bool) {
	s, _ := v.Value().(string)
	a, err := net.ParseMAC(s)
	if err != nil || len(a) != 6 || mac(a) == (mac{}) {
		return mac{}, false
	}
	return mac(a), true
}

// Only show existing classic Bluetooth pairings. A PAN client can initiate
// the connection without advertising a role in its cached service list.
// The user still selects the peer. Only a PANU record permits an active dial.
func pairedPhones(objects inventory) []pairedDevice {
	var list []pairedDevice
	for _, obj := range objects {
		dev := obj["org.bluez.Device1"]
		if dev == nil || dev["Paired"].Value() != true || dev["Blocked"].Value() == true || dev["AddressType"].Value() == "random" {
			continue
		}
		class, _ := dev["Class"].Value().(uint32)
		major := class & 0x1f00
		icon, _ := dev["Icon"].Value().(string)
		candidate := major == 0x0100 || major == 0x0200 || (major == 0 && (icon == "phone" || icon == "computer"))
		services, _ := dev["UUIDs"].Value().([]string)
		acceptsPAN := false
		for _, s := range services {
			if strings.EqualFold(s, "00001115-0000-1000-8000-00805f9b34fb") {
				acceptsPAN = true
				candidate = true
			}
			if strings.EqualFold(s, "00001116-0000-1000-8000-00805f9b34fb") {
				candidate = true
			}
		}
		if !candidate {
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
		name := displayName(dev, "Device")
		playerName := displayName(adapter, "your player")
		connected, _ := dev["Connected"].Value().(bool)
		d := pairedDevice{local: local, peer: addr, name: name, playerName: playerName, connected: connected, acceptsPAN: acceptsPAN}
		d.idleAtStartup = idleClassic(objects, d) != ""
		list = append(list, d)
	}
	// Distinguish identical labels in stable address order, even when the
	// connected phone moves to the top. No addresses on screen.
	raw := append([]pairedDevice(nil), list...)
	for i, d := range raw {
		n, count := 1, 0
		for _, other := range raw {
			if strings.EqualFold(d.name, other.name) {
				count++
				if bytes.Compare(other.peer[:], d.peer[:]) < 0 {
					n++
				}
			}
		}
		if count > 1 {
			list[i].name = fmt.Sprintf("%s · %d", d.name, n)
		}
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

// GetManagedObjects on CompásOS also returns these D-Bus interfaces
// on devices and cached GATT objects. Neither is a Bluetooth profile.
func busMetadata(iface string) bool {
	return iface == "org.freedesktop.DBus.Properties" || iface == "org.freedesktop.DBus.Introspectable"
}

// Only an idle, previously paired Classic bearer on the exact adapter
// can prevent the phone from initiating a new connection. Unknown
// profiles, LE, active media and other devices must be left alone.
func idleClassic(objects inventory, d pairedDevice) dbus.ObjectPath {
	if !d.connected || d.peer == (mac{}) || d.local == (mac{}) {
		return ""
	}
	for path, obj := range objects {
		dev := obj["org.bluez.Device1"]
		peer, ok := readMAC(dev["Address"])
		if !ok || peer != d.peer {
			continue
		}
		adapter, ok := dev["Adapter"].Value().(dbus.ObjectPath)
		local, valid := readMAC(objects[adapter]["org.bluez.Adapter1"]["Address"])
		br := obj["org.bluez.Bearer.BREDR1"]
		if !ok || !valid || local != d.local || objects[adapter]["org.bluez.Adapter1"]["Powered"].Value() != true ||
			dev["Connected"].Value() != true || dev["Paired"].Value() != true || dev["Blocked"].Value() != false || dev["Icon"].Value() != "phone" ||
			br["Connected"].Value() != true || br["Bonded"].Value() != true || obj["org.bluez.Bearer.LE1"]["Connected"].Value() != false {
			return ""
		}
		for iface, props := range obj {
			if busMetadata(iface) {
				continue
			}
			switch iface {
			case "org.bluez.Device1", "org.bluez.Bearer.BREDR1", "org.bluez.Bearer.LE1", "org.bluez.Battery1":
			case "org.bluez.MediaControl1", "org.bluez.Network1":
				if props["Connected"].Value() != false {
					return ""
				}
			default:
				return ""
			}
		}
		for child, profiles := range objects {
			if !strings.HasPrefix(string(child), string(path)+"/") {
				continue
			}
			for iface := range profiles {
				if !busMetadata(iface) && !strings.HasPrefix(iface, "org.bluez.Gatt") {
					return ""
				}
			}
		}
		return path
	}
	return ""
}
