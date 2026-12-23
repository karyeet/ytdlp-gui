package main

import (
	"context"
	"errors"
	"testing"

	"fyne.io/fyne/v2/driver"
	"github.com/godbus/dbus/v5"
)

type mockPortal struct {
	dbus.BusObject
	reply   *dbus.Signal
	ch      chan<- *dbus.Signal
	parent  string
	options map[string]dbus.Variant
	fail    string
	closed  bool
}

func (m *mockPortal) Close() error                                  { m.closed = true; return nil }
func (m *mockPortal) Signal(ch chan<- *dbus.Signal)                 { m.ch = ch }
func (m *mockPortal) Object(string, dbus.ObjectPath) dbus.BusObject { return m }
func (m *mockPortal) AddMatchSignalContext(context.Context, ...dbus.MatchOption) error {
	if m.fail == "subscribe" {
		return errors.New("no bus")
	}
	return nil
}
func (m *mockPortal) CallWithContext(ctx context.Context, method string, flags dbus.Flags, args ...any) *dbus.Call {
	if method != "org.freedesktop.portal.FileChooser.OpenFile" || m.fail == "call" {
		return &dbus.Call{Err: errors.New("unavailable")}
	}
	m.parent = args[0].(string)
	m.options = args[2].(map[string]dbus.Variant)
	if m.reply == nil {
		close(m.ch)
	} else {
		m.ch <- &dbus.Signal{Path: "/other", Name: "org.freedesktop.portal.Request.Response"}
		m.ch <- m.reply
		if m.fail == "portal died" {
			m.ch <- &dbus.Signal{Path: "/request", Name: "org.freedesktop.portal.Request.Response", Body: []any{uint32(1), map[string]dbus.Variant{}}}
		}
		close(m.ch)
	}
	return &dbus.Call{Body: []any{dbus.ObjectPath("/request")}}
}

func TestLinuxNativeFolder(t *testing.T) {
	original := connectPortal
	t.Cleanup(func() { connectPortal = original })
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path=/nonexistent/no-session-bus")
	if _, err := pickNativeFolder(nil, "/start"); err == nil {
		t.Fatal("missing desktop did not request fallback")
	}
	for _, tc := range []struct {
		name   string
		status uint32
		uris   []string
		want   string
		failed bool
	}{
		{"selected", 0, []string{"file:///home/me/A+B%20%23%2520/"}, "/home/me/A+B #%20", false},
		{"root", 0, []string{"file:///"}, "/", false},
		{"cancelled", 1, nil, "", false},
		{"failed", 2, nil, "", true},
		{"subscribe", 0, nil, "", true},
		{"call", 0, nil, "", true},
		{"disconnected", 0, nil, "", true},
		{"portal died", 0, nil, "", true},
		{"no path", 0, []string{"file:"}, "", true},
		{"broken", 0, nil, "", true},
		{"empty", 0, nil, "", true},
		{"multiple", 0, []string{"file:///a", "file:///b"}, "", true},
		{"remote", 0, []string{"file://server/share"}, "", true},
		{"wrong scheme", 0, []string{"https://example.org/a"}, "", true},
		{"bad escape", 0, []string{"file:///tmp/%zz"}, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &mockPortal{fail: tc.name}
			if tc.name != "disconnected" {
				m.reply = &dbus.Signal{Path: "/request", Name: "org.freedesktop.portal.Request.Response", Body: []any{tc.status, map[string]dbus.Variant{"uris": dbus.MakeVariant(tc.uris)}}}
				if tc.name == "portal died" {
					m.reply = &dbus.Signal{Name: "org.freedesktop.DBus.NameOwnerChanged", Sender: "org.freedesktop.DBus", Body: []any{"org.freedesktop.portal.Desktop", ":1.80", ""}}
				}
				if tc.name == "broken" {
					m.reply.Body = nil
				}
			}
			connectPortal = func() (folderBus, error) { return m, nil }
			path, err := pickNativeFolder(driver.X11WindowContext{WindowHandle: 0x2a}, "/start")
			if (err != nil) != tc.failed || path != tc.want || !m.closed {
				t.Fatalf("result %q err %v closed=%v", path, err, m.closed)
			}
			if tc.name == "selected" && (m.parent != "x11:2a" || m.options["directory"].Value() != true || string(m.options["current_folder"].Value().([]byte)) != "/start\x00") {
				t.Fatal("incorrect portal request")
			}
		})
	}
}
