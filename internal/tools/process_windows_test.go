package tools

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/karyeet/ytdlp-gui/internal/validate"
)

func TestWindowsAppContainer(t *testing.T) {
	// A successful exit from a normal user process does not meet this contract.
	if os.Getenv("IN_CHILD") == "yes" {
		if len(os.Args) != 5 || os.Args[3] != `C:\Local media & interviews\March` || os.Args[4] != "https://example.org/?a=A+B&b=4%25#part" {
			os.Exit(4)
		}
		var active uint32
		var size uint32
		if windows.GetTokenInformation(windows.GetCurrentProcessToken(), 29, (*byte)(unsafe.Pointer(&active)), 4, &size) != nil || active != 1 {
			os.Exit(2)
		}
		os.Exit(0)
	}
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	work := filepath.Join(base, "work")
	if err := os.Mkdir(work, 0700); err != nil {
		t.Fatal(err)
	}
	staged, err := Stage(Paths{YTDLP: path}, base)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), staged.YTDLP, "-test.run=^TestWindowsAppContainer$", "--", `C:\Local media & interviews\March`, "https://example.org/?a=A+B&b=4%25#part")
	cmd.Dir = work
	cmd.Env = append(Environment(filepath.Dir(cmd.Path), work), "IN_CHILD=yes")
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer pipe.Close()
	cmd.Stderr = &bytes.Buffer{}
	wait, err := Start(t.Context(), cmd)
	if err != nil {
		t.Fatal(err)
	}
	if err := wait(); err != nil {
		t.Fatal(err)
	}
}

func TestStageExecutables(t *testing.T) {
	base := t.TempDir()
	dir := t.TempDir()
	for _, name := range []string{"yt-dlp", "deno", "ffmpeg", "ffprobe"} {
		if err := os.WriteFile(filepath.Join(dir, name+".exe"), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	tools := Paths{filepath.Join(dir, "yt-dlp.exe"), filepath.Join(dir, "deno.exe"), filepath.Join(dir, "ffmpeg.exe")}
	staged, err := Stage(tools, base)
	if err != nil || !validate.Inside(base, staged.FFmpeg) {
		t.Fatal("failed to stage tools", err)
	}
	if _, err := Stage(tools, base); err == nil {
		t.Fatal("reused stale tools")
	}
	if err := copyTool(tools.FFmpeg, staged.FFmpeg); err == nil {
		t.Fatal("overwrote existing executable")
	}
}

// Exercise allocation failures before CreateProcess. Each must fail
// closed, leaving no unsandboxed fallback or application process.
func TestWindowsSetupFailures(t *testing.T) {
	denied := windows.ERROR_ACCESS_DENIED
	cases := map[string]func(){
		"create job": func() {
			newJob = func(*windows.SecurityAttributes, *uint16) (windows.Handle, error) { return 0, denied }
		},
		"job settings": func() { setJob = func(windows.Handle, uint32, uintptr, uint32) (int, error) { return 0, denied } },
		"pipe":         func() { newPipe = func() (*os.File, *os.File, error) { return nil, nil, denied } },
		"user":         func() { tokenUser = func(windows.Token) (*windows.Tokenuser, error) { return nil, denied } },
		"access list": func() {
			getACL = func(*windows.SECURITY_DESCRIPTOR) (*windows.ACL, bool, error) { return nil, false, denied }
		},
		"network": func() { capability = func(windows.WELL_KNOWN_SID_TYPE) (*windows.SID, error) { return nil, denied } },
		"attributes": func() {
			newAttributes = func(uint32) (*windows.ProcThreadAttributeListContainer, error) { return nil, denied }
		},
		"attach": func() {
			updateAttribute = func(*windows.ProcThreadAttributeListContainer, uintptr, unsafe.Pointer, uintptr) error { return denied }
		},
	}
	for name, inject := range cases {
		t.Run(name, func(t *testing.T) {
			defer func() {
				newJob = windows.CreateJobObject
				setJob = windows.SetInformationJobObject
				newPipe = os.Pipe
				tokenUser = windows.Token.GetTokenUser
				getACL = (*windows.SECURITY_DESCRIPTOR).DACL
				capability = windows.CreateWellKnownSid
				newAttributes = windows.NewProcThreadAttributeList
				updateAttribute = (*windows.ProcThreadAttributeListContainer).Update
			}()
			cmd := sandboxCommand(t)
			inject()
			if _, err := Start(t.Context(), cmd); !errors.Is(err, denied) {
				t.Fatal("lost setup error", err)
			}
		})
	}
}

func sandboxCommand(t *testing.T) *exec.Cmd {
	base := t.TempDir()
	work := filepath.Join(base, "work")
	bin := filepath.Join(base, "bin")
	for _, dir := range []string{work, bin} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(filepath.Join(bin, "missing.exe"))
	cmd.Dir = work
	cmd.Env = Environment(bin, work)
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pipe.Close(); cmd.Stdout.(*os.File).Close() })
	return cmd
}

func TestContainerLaunchErrors(t *testing.T) {
	cmd := sandboxCommand(t)
	// With a profile already in use, the launcher must refuse to join it.
	name, _ := windows.UTF16PtrFromString("Karyeet.Download." + filepath.Base(filepath.Dir(cmd.Dir)))
	sid, err := containerSID(name)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.FreeSid(sid)
	defer deleteProfile.Call(uintptr(unsafe.Pointer(name)))
	if _, err := Start(t.Context(), cmd); err == nil || !strings.Contains(err.Error(), "CreateAppContainerProfile") {
		t.Fatal("shared profile", err)
	}
	if err := grantContainer(cmd.Dir, sid, "!"); err == nil {
		t.Fatal("accepted malformed permissions")
	}
	if _, err := launch(cmd, 0, 0, 0, sid); err == nil {
		t.Fatal("invalid handles")
	}
	for _, edit := range []func(*exec.Cmd){
		func(c *exec.Cmd) { c.Dir = filepath.Join(c.Dir, "gone") },
		func(c *exec.Cmd) { c.Path = filepath.Join(c.Dir, "gone", "missing.exe") },
		func(c *exec.Cmd) { c.Args = append(c.Args, "bad\x00argument") },
		func(c *exec.Cmd) {},
	} {
		c := sandboxCommand(t)
		// A unique moniker is needed when multiple commands use the same
		// test's temporary directory numbering scheme.
		edit(c)
		if _, err := Start(t.Context(), c); err == nil {
			t.Fatal("unexpected process")
		}
	}
}

func TestDownloaderArchive(t *testing.T) {
	for _, name := range []string{"yt-dlp.exe", "../escape", "_internal/../escape", "_internal/escape:stream", "_internal\\escape", "substitute.exe", "_internal/test.dll", "_internal/symlink", "broken"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			file := filepath.Join(dir, "app.zip")
			f, err := os.Create(file)
			if err != nil {
				t.Fatal(err)
			}
			w := zip.NewWriter(f)
			h := &zip.FileHeader{Name: name}
			if name == "_internal/symlink" {
				h.SetMode(os.ModeSymlink | 0777)
			}
			entry, err := w.CreateHeader(h)
			if err != nil {
				t.Fatal(err)
			}
			entry.Write([]byte("fixture"))
			if err := w.Close(); err != nil {
				t.Fatal(err)
			}
			f.Close()
			if name == "broken" {
				os.Truncate(file, 5)
			}
			out := filepath.Join(dir, "bin")
			err = unpackDownloader(file, out)
			_, stageErr := Stage(Paths{YTDLP: file}, t.TempDir())
			if (err == nil) != (stageErr == nil) {
				t.Fatal("archive was not staged consistently", stageErr)
			}
			if name == "yt-dlp.exe" {
				if err != nil {
					t.Fatal(err)
				}
				if err := unpackDownloader(file, out); err == nil {
					t.Fatal("overwrote staged file")
				}
			} else if err == nil {
				t.Fatal("unsafe or incomplete archive allowed")
			}
		})
	}
}

func TestOversizeDownloader(t *testing.T) {
	file := filepath.Join(t.TempDir(), "tool.zip")
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	_, err = zw.CreateRaw(&zip.FileHeader{Name: "yt-dlp.exe", UncompressedSize64: 300 << 20})
	if err != nil {
		t.Fatal(err)
	}
	zw.Close()
	f.Close()
	if err := unpackDownloader(file, t.TempDir()); err == nil {
		t.Fatal("oversize accepted")
	}
}

func TestRejectedLaunch(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Start(ctx, sandboxCommand(t)); !errors.Is(err, context.Canceled) {
		t.Fatal("ignored cancellation", err)
	}
	if _, err := Stage(Paths{YTDLP: filepath.Join(t.TempDir(), "missing.exe")}, t.TempDir()); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("missing executable", err)
	}
}
