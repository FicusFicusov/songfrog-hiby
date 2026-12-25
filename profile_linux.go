package main

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
)

// The listener stays in this process to request the BNEP receive MTU.
// BlueZ registers the service and includes the UUID in inquiry responses.
// Without PSM/Channel options ProfileManager does not open another socket.
const localNAPRecord = `<?xml version="1.0" encoding="UTF-8" ?>
<record>
  <attribute id="0x0001"><sequence><uuid value="0x1116"/></sequence></attribute>
  <attribute id="0x0004"><sequence>
     <sequence><uuid value="0x0100"/><uint16 value="0x000f"/></sequence>
     <sequence><uuid value="0x000f"/><uint16 value="0x0100"/><sequence><uint16 value="0x0800"/><uint16 value="0x0806"/></sequence></sequence>
  </sequence></attribute>
  <attribute id="0x0005"><sequence><uuid value="0x1002"/></sequence></attribute>
  <attribute id="0x0006"><sequence><uint16 value="0x656e"/><uint16 value="0x006a"/><uint16 value="0x0100"/></sequence></attribute>
  <attribute id="0x0008"><uint8 value="0xff"/></attribute>
  <attribute id="0x0009"><sequence><sequence><uuid value="0x1116"/><uint16 value="0x0100"/></sequence></sequence></attribute>
  <attribute id="0x0100"><text value="SongFrog Local"/></attribute>
  <attribute id="0x030a"><uint16 value="0x0001"/></attribute>
  <attribute id="0x030b"><uint16 value="0xfffe"/></attribute>
  <attribute id="0x030c"><uint32 value="1000000"/></attribute>
</record>`
const napUUID = "00001116-0000-1000-8000-00805f9b34fb"
const objectPath = dbus.ObjectPath("/app/songfrog/nap")

type advertised struct{ *dbus.Conn }

func (a *advertised) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	a.Object("org.bluez", "/org/bluez").CallWithContext(ctx, "org.bluez.ProfileManager1.UnregisterProfile", 0, objectPath)
	return a.Conn.Close()
}

func advertise(ctx context.Context) (*advertised, error) {
	bus, err := dbus.ConnectSystemBus()
	if err != nil {
		return nil, err
	}
	if err = bus.ExportMethodTable(map[string]any{"Release": func() *dbus.Error { return nil }}, objectPath, "org.bluez.Profile1"); err != nil {
		bus.Close()
		return nil, err
	}
	options := map[string]dbus.Variant{
		"Name":                  dbus.MakeVariant("SongFrog Local"),
		"Role":                  dbus.MakeVariant("server"),
		"RequireAuthentication": dbus.MakeVariant(true),
		"ServiceRecord":         dbus.MakeVariant(localNAPRecord),
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err = bus.Object("org.bluez", "/org/bluez").CallWithContext(ctx, "org.bluez.ProfileManager1.RegisterProfile", 0, objectPath, napUUID, options).Err; err != nil {
		bus.Close()
		return nil, err
	}
	active := &advertised{bus}
	var objects inventory
	err = bus.Object("org.bluez", "/").CallWithContext(ctx, "org.freedesktop.DBus.ObjectManager.GetManagedObjects", 0).Store(&objects)
	if err == nil {
		for _, o := range objects {
			uuids, _ := o["org.bluez.Adapter1"]["UUIDs"].Value().([]string)
			for _, u := range uuids {
				if strings.EqualFold(u, napUUID) {
					return active, nil
				}
			}
		}
	}
	active.Close()
	return nil, errors.New("local service not in adapter UUIDs")
}
