package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

const executableSuffix = ".exe"

// Stage only verified executables. Never change permissions on the user's
// installation, signed update cache, or selected download folder.
func stageTools(t toolset, base string) (toolset, error) {
	bin := filepath.Join(base, "bin")
	if err := os.Mkdir(bin, 0700); err != nil {
		return t, err
	}
	files := map[string]string{"yt-dlp.exe": t.ytdlp}
	if t.ffmpeg != "" {
		files["deno.exe"] = t.deno
		files["ffmpeg.exe"] = t.ffmpeg
		files["ffprobe.exe"] = filepath.Join(filepath.Dir(t.ffmpeg), "ffprobe.exe")
	}
	for name, path := range files {
		if err := copyTool(path, filepath.Join(bin, name)); err != nil {
			return t, err
		}
	}
	out := toolset{ytdlp: filepath.Join(bin, "yt-dlp.exe"), deno: filepath.Join(bin, "deno.exe")}
	if t.ffmpeg != "" {
		out.ffmpeg = filepath.Join(bin, "ffmpeg.exe")
	}
	return out, nil
}

func copyTool(path, dest string) error {
	src, err := os.Open(path)
	if err != nil {
		return err
	}
	defer src.Close()
	f, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, src)
	return errors.Join(err, f.Close())
}

var userenv = windows.NewLazySystemDLL("userenv.dll")
var createProfile = userenv.NewProc("CreateAppContainerProfile")
var deleteProfile = userenv.NewProc("DeleteAppContainerProfile")

// Never share storage with another job or adopt an existing profile.
func containerSID(name *uint16) (*windows.SID, error) {
	var sid *windows.SID
	n := uintptr(unsafe.Pointer(name))
	status, _, _ := createProfile.Call(n, n, n, 0, 0, uintptr(unsafe.Pointer(&sid)))
	runtime.KeepAlive(name)
	if status != 0 {
		return nil, fmt.Errorf("CreateAppContainerProfile: HRESULT %#x", status)
	}
	return sid, nil
}

func grantContainer(dir string, sid *windows.SID, rights string) error {
	// Private, newly created directories only. Owner Rights and SYSTEM
	// retain full control. The sandbox gets read/execute OR writable data.
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;" + user.User.Sid.String() + ")(A;OICI;FA;;;SY)(A;OICI;" + rights + ";;;" + sid.String() + ")")
	if err != nil {
		return err
	}
	acl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil)
}

type securityCapabilities struct {
	sid             *windows.SID
	capabilities    *windows.SIDAndAttributes
	count, reserved uint32
}

func launch(cmd *exec.Cmd, job windows.Handle, stdout, stderr windows.Handle, sid *windows.SID) (windows.Handle, error) {
	if err := grantContainer(filepath.Dir(cmd.Path), sid, "FRFX"); err != nil {
		return 0, fmt.Errorf("tool access: %w", err)
	}
	if err := grantContainer(cmd.Dir, sid, "0x1301bf"); err != nil {
		return 0, fmt.Errorf("scratch access: %w", err)
	}
	network, err := windows.CreateWellKnownSid(windows.WinCapabilityInternetClientSid)
	if err != nil {
		return 0, err
	}
	caps := securityCapabilities{sid, &windows.SIDAndAttributes{Sid: network, Attributes: windows.SE_GROUP_ENABLED}, 1, 0}
	list, err := windows.NewProcThreadAttributeList(3)
	if err != nil {
		return 0, err
	}
	defer list.Delete()
	handles := [2]windows.Handle{stdout, stderr}
	for _, h := range handles {
		if err := windows.SetHandleInformation(h, windows.HANDLE_FLAG_INHERIT, windows.HANDLE_FLAG_INHERIT); err != nil {
			return 0, err
		}
	}
	const security = 0x20009 // PROC_THREAD_ATTRIBUTE_SECURITY_CAPABILITIES
	const jobs = 0x2000d     // PROC_THREAD_ATTRIBUTE_JOB_LIST
	if err := list.Update(security, unsafe.Pointer(&caps), unsafe.Sizeof(caps)); err != nil {
		return 0, err
	}
	if err := list.Update(jobs, unsafe.Pointer(&job), unsafe.Sizeof(job)); err != nil {
		return 0, err
	}
	if err := list.Update(windows.PROC_THREAD_ATTRIBUTE_HANDLE_LIST, unsafe.Pointer(&handles), unsafe.Sizeof(handles)); err != nil {
		return 0, err
	}
	var si windows.StartupInfoEx
	si.Cb = uint32(unsafe.Sizeof(si))
	si.Flags = windows.STARTF_USESTDHANDLES
	si.StdOutput = stdout
	si.StdErr = stderr
	si.ProcThreadAttributeList = list.List()
	exe, err := windows.UTF16PtrFromString(cmd.Path)
	if err != nil {
		return 0, err
	}
	line, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(cmd.Args))
	if err != nil {
		return 0, err
	}
	cwd, err := windows.UTF16PtrFromString(cmd.Dir)
	if err != nil {
		return 0, err
	}
	slices.Sort(cmd.Env)
	env := utf16.Encode([]rune(strings.Join(cmd.Env, "\x00") + "\x00\x00"))
	var pi windows.ProcessInformation
	flags := uint32(windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_UNICODE_ENVIRONMENT | windows.CREATE_NO_WINDOW)
	err = windows.CreateProcess(exe, line, nil, nil, true, flags, &env[0], cwd, &si.StartupInfo, &pi)
	runtime.KeepAlive(list)
	runtime.KeepAlive(caps)
	if err != nil {
		return 0, fmt.Errorf("CreateProcess: %w", err)
	}
	windows.CloseHandle(pi.Thread)
	return pi.Process, nil
}

func startTool(ctx context.Context, cmd *exec.Cmd) (func() error, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, err
	}
	var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		windows.CloseHandle(job)
		return nil, err
	}
	reader, writer, err := os.Pipe()
	if err != nil {
		windows.CloseHandle(job)
		return nil, err
	}
	defer writer.Close()
	stdout := cmd.Stdout.(*os.File)
	name, _ := windows.UTF16PtrFromString("Karyeet.Download." + filepath.Base(filepath.Dir(cmd.Dir)))
	sid, err := containerSID(name)
	if err != nil {
		reader.Close()
		windows.CloseHandle(job)
		return nil, err
	}
	defer windows.FreeSid(sid)
	cleanup := func() { deleteProfile.Call(uintptr(unsafe.Pointer(name))) }
	proc, err := launch(cmd, job, windows.Handle(stdout.Fd()), windows.Handle(writer.Fd()), sid)
	if err != nil {
		cleanup()
		reader.Close()
		windows.CloseHandle(job)
		return nil, err
	}
	stdout.Close()
	done := make(chan error, 1)
	stop := context.AfterFunc(ctx, func() { windows.TerminateJobObject(job, 1) })
	go func() {
		defer reader.Close()
		_, _ = io.Copy(cmd.Stderr, reader)
		_, err := windows.WaitForSingleObject(proc, windows.INFINITE)
		stop()
		var code uint32
		if err == nil {
			err = windows.GetExitCodeProcess(proc, &code)
		}
		windows.CloseHandle(proc)
		windows.CloseHandle(job)
		cleanup()
		if err == nil && code != 0 {
			err = fmt.Errorf("exit status %d", code)
		}
		done <- err
	}()
	return func() error { return <-done }, nil
}
