package main

import (
	"context"
	"os/exec"
	"path/filepath"
)

// Use a static profile. User-controlled paths are parameters, never part
// of the policy source. sandbox-exec is required on this distribution.
const downloadProfile = `(version 1)
(deny default)
(import "system.sb")
(allow process-fork)
(allow ipc-sysv-sem)
(allow signal (target self))
(allow file-map-executable (subpath "/System") (subpath "/usr/lib") (subpath (param "WORK"))
 (literal (param "DOWNLOADER")) (literal (param "DENO"))
 (literal (param "FFMPEG")) (literal (param "FFPROBE")))
(allow process-exec
 (literal (param "DOWNLOADER")) (literal (param "DENO"))
 (literal (param "FFMPEG")) (literal (param "FFPROBE")))
(allow sysctl-read file-read-metadata)
(allow file-read*
 (subpath "/System") (subpath "/usr/lib") (subpath "/usr/share")
 (subpath "/private/etc") (subpath "/private/var/db/timezone")
 (subpath "/Library/Preferences") (subpath "/Library/Apple")
 (literal "/dev/random") (literal "/dev/urandom")
 (literal (param "DOWNLOADER")) (literal (param "DENO"))
 (literal (param "FFMPEG")) (literal (param "FFPROBE")))
(allow file-read* file-write* (literal "/dev/null") (subpath (param "WORK")))
(allow mach-lookup
 (global-name "com.apple.system.logger") (global-name "com.apple.system.notification_center")
 (global-name "com.apple.SystemConfiguration.configd") (global-name "com.apple.trustd.agent")
 (global-name "com.apple.SecurityServer") (global-name "com.apple.networkd")
 (global-name "com.apple.dnssd.service"))
(allow network-outbound (remote tcp) (remote udp) (literal "/private/var/run/mDNSResponder"))`

func startTool(ctx context.Context, cmd *exec.Cmd) (func() error, error) {
	work, err := filepath.EvalSymlinks(cmd.Dir)
	if err != nil {
		return nil, err
	}
	bin, err := filepath.EvalSymlinks(toolBin(cmd))
	if err != nil {
		return nil, err
	}
	exe, err := filepath.EvalSymlinks(cmd.Path)
	if err != nil {
		return nil, err
	}
	cmd.Path = "/usr/bin/sandbox-exec"
	args := []string{cmd.Path, "-D", "WORK=" + work, "-D", "DOWNLOADER=" + exe,
		"-D", "DENO=" + filepath.Join(bin, "deno"), "-D", "FFMPEG=" + filepath.Join(bin, "ffmpeg"), "-D", "FFPROBE=" + filepath.Join(bin, "ffprobe"), "-p", downloadProfile}
	cmd.Args = append(args, cmd.Args...)
	configureProcess(cmd)
	return cmd.Wait, cmd.Start()
}
