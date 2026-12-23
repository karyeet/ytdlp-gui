package main

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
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

// Keep the fallible OS allocation calls replaceable in error-path tests.
var (
	newJob          = windows.CreateJobObject
	setJob          = windows.SetInformationJobObject
	newPipe         = os.Pipe
	tokenUser       = windows.Token.GetTokenUser
	getACL          = (*windows.SECURITY_DESCRIPTOR).DACL
	capability      = windows.CreateWellKnownSid
	newAttributes   = windows.NewProcThreadAttributeList
	updateAttribute = (*windows.ProcThreadAttributeListContainer).Update
)

func platformEnvironment(env []string) []string {
	return append(env, "SystemRoot="+os.Getenv("SystemRoot"))
}

const executableSuffix = ".exe"
const downloaderSuffix = ".zip"

// Stage only verified executables. Never change permissions on the user's
// installation, signed update cache, or selected download folder.
func stageTools(t toolset, base string) (toolset, error) {
	bin := filepath.Join(base, "bin")
	if err := os.Mkdir(bin, 0700); err != nil {
		return t, err
	}
	files := map[string]string{"yt-dlp.exe": t.ytdlp}
	if strings.HasSuffix(t.ytdlp, downloaderSuffix) {
		if err := unpackDownloader(t.ytdlp, bin); err != nil {
			return t, err
		}
		delete(files, "yt-dlp.exe")
	}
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

// Use the official one-directory distribution: the self-extracting
// executable cannot reliably load its private Python DLLs in AppContainer.
func unpackDownloader(path, bin string) error {
	archive, err := zip.OpenReader(path)
	if err != nil {
		return err
	}
	defer archive.Close()
	remaining := uint64(256 << 20)
	found := false
	for _, entry := range archive.File {
		name := strings.TrimSuffix(entry.Name, "/")
		if name == "yt-dlp.exe" && entry.Mode().IsRegular() {
			found = true
		} else if (name != "_internal" && !strings.HasPrefix(name, "_internal/")) ||
			(!entry.Mode().IsRegular() && !entry.FileInfo().IsDir()) ||
			!fs.ValidPath(name) || !filepath.IsLocal(name) || strings.ContainsAny(name, ":\\") || strings.TrimRight(name, ". ") != name {
			return errors.New("Unsafe downloader archive entry.")
		}
		if entry.UncompressedSize64 > remaining {
			return errors.New("Downloader archive too large.")
		}
		remaining -= entry.UncompressedSize64
	}
	if !found {
		return errors.New("Missing downloader executable.")
	}
	return os.CopyFS(bin, archive)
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
	// Private, newly created directories only. The user and SYSTEM
	// retain full control. The sandbox gets read/execute OR writable data.
	user, err := tokenUser(windows.GetCurrentProcessToken())
	if err != nil {
		return err
	}
	deny := ""
	if rights == "0x1301bf" {
		// Inherit a FILE_EXECUTE denial on newly created files only.
		deny = "(D;OIIO;0x20;;;" + sid.String() + ")"
	}
	sd, err := windows.SecurityDescriptorFromString("D:P" + deny + "(A;OICI;FA;;;" + user.User.Sid.String() + ")(A;OICI;FA;;;SY)(A;OICI;" + rights + ";;;" + sid.String() + ")")
	if err != nil {
		return err
	}
	acl, _, err := getACL(sd)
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
	network, err := capability(windows.WinCapabilityInternetClientSid)
	if err != nil {
		return 0, err
	}
	caps := securityCapabilities{sid, &windows.SIDAndAttributes{Sid: network, Attributes: windows.SE_GROUP_ENABLED}, 1, 0}
	list, err := newAttributes(3)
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
	for _, attr := range []struct {
		key  uintptr
		data unsafe.Pointer
		size uintptr
	}{
		{security, unsafe.Pointer(&caps), unsafe.Sizeof(caps)},
		{jobs, unsafe.Pointer(&job), unsafe.Sizeof(job)},
		{windows.PROC_THREAD_ATTRIBUTE_HANDLE_LIST, unsafe.Pointer(&handles), unsafe.Sizeof(handles)},
	} {
		if err := updateAttribute(list, attr.key, attr.data, attr.size); err != nil {
			return 0, err
		}
	}
	var si windows.StartupInfoEx
	si.Cb = uint32(unsafe.Sizeof(si))
	si.Flags = windows.STARTF_USESTDHANDLES
	si.StdOutput = stdout
	si.StdErr = stderr
	si.ProcThreadAttributeList = list.List()
	exe, e1 := windows.UTF16PtrFromString(cmd.Path)
	line, e2 := windows.UTF16PtrFromString(windows.ComposeCommandLine(cmd.Args))
	cwd, e3 := windows.UTF16PtrFromString(cmd.Dir)
	if err := errors.Join(e1, e2, e3); err != nil {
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
	job, err := newJob(nil, nil)
	if err != nil {
		return nil, err
	}
	var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := setJob(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		windows.CloseHandle(job)
		return nil, err
	}
	reader, writer, err := newPipe()
	if err != nil {
		windows.CloseHandle(job)
		return nil, err
	}
	defer writer.Close()
	stdout := cmd.Stdout.(*os.File)
	name, _ := windows.UTF16PtrFromString("Karyeet.Download." + filepath.Base(filepath.Dir(filepath.Dir(cmd.Path))))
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
	canceled := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { windows.TerminateJobObject(job, 1); close(canceled) })
	drained := make(chan struct{})
	go func() {
		defer reader.Close()
		_, _ = io.Copy(cmd.Stderr, reader)
		close(drained)
	}()
	go func() {
		_, err := windows.WaitForSingleObject(proc, windows.INFINITE)
		if !stop() {
			<-canceled
		}
		var code uint32
		if err == nil {
			err = windows.GetExitCodeProcess(proc, &code)
		}
		windows.CloseHandle(proc)
		windows.CloseHandle(job)
		<-drained
		cleanup()
		if err == nil && code != 0 {
			err = fmt.Errorf("exit status %d", code)
		}
		done <- err
	}()
	return func() error { return <-done }, nil
}
