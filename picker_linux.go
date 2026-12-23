package main

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"fyne.io/fyne/v2/driver"
	"github.com/godbus/dbus/v5"
)

type folderBus interface {
	Close() error
	Signal(chan<- *dbus.Signal)
	AddMatchSignalContext(context.Context, ...dbus.MatchOption) error
	Object(string, dbus.ObjectPath) dbus.BusObject
}

var connectPortal = func() (folderBus, error) { return dbus.ConnectSessionBus() }

func nativeFolder(owner any, start string) (string, error) {
	const service = "org.freedesktop.portal.Desktop"
	const request = "org.freedesktop.portal.Request"
	bus, err := connectPortal()
	if err != nil {
		return "", err
	}
	defer bus.Close()
	parent := ""
	if x, ok := owner.(driver.X11WindowContext); ok && x.WindowHandle != 0 {
		parent = fmt.Sprintf("x11:%x", x.WindowHandle)
	}

	// Subscribe before opening so a fast response cannot be lost. Only the
	// initial D-Bus calls have a deadline. The user can browse at their pace.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	replies := make(chan *dbus.Signal, 8)
	bus.Signal(replies)
	const daemon = "org.freedesktop.DBus"
	for _, match := range [][]dbus.MatchOption{
		{dbus.WithMatchSender(service), dbus.WithMatchInterface(request), dbus.WithMatchMember("Response")},
		{dbus.WithMatchSender(daemon), dbus.WithMatchInterface(daemon), dbus.WithMatchMember("NameOwnerChanged"), dbus.WithMatchArg(0, service)},
	} {
		if err := bus.AddMatchSignalContext(ctx, match...); err != nil {
			return "", err
		}
	}
	options := map[string]dbus.Variant{
		"directory":      dbus.MakeVariant(true),
		"current_folder": dbus.MakeVariant([]byte(start + "\x00")),
	}
	var handle dbus.ObjectPath
	portal := bus.Object(service, "/org/freedesktop/portal/desktop")
	if err := portal.CallWithContext(ctx, "org.freedesktop.portal.FileChooser.OpenFile", 0, parent, "Choose download folder", options).Store(&handle); err != nil {
		return "", err
	}
	for reply := range replies {
		// A crashed portal leaves the session bus open but can no longer reply.
		if reply.Sender == daemon && reply.Name == daemon+".NameOwnerChanged" && len(reply.Body) == 3 && reply.Body[0] == service && reply.Body[1] != "" {
			return "", pickerUnavailable
		}
		if reply.Path != handle || reply.Name != request+".Response" {
			continue
		}
		var status uint32
		var result map[string]dbus.Variant
		if err := dbus.Store(reply.Body, &status, &result); err != nil {
			return "", err
		}
		if status == 1 {
			return "", nil
		}
		uris, _ := result["uris"].Value().([]string)
		if status != 0 || len(uris) != 1 {
			return "", pickerUnavailable
		}
		u, err := url.Parse(uris[0])
		if err != nil || u.Scheme != "file" || u.Path == "" || u.Host != "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return "", pickerUnavailable
		}
		// URL.Path has already decoded percent escapes and preserves literal '+'.
		if u.Path == "/" {
			return "/", nil
		}
		return strings.TrimSuffix(u.Path, "/"), nil
	}
	return "", pickerUnavailable
}
