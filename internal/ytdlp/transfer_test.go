package ytdlp

import (
	"strings"
	"testing"
)

func TestSmoothTransfer(t *testing.T) {
	const mib = 1 << 20
	var m transferMeter
	p := transferSample{Filename: "video", Downloaded: 10 * mib, Total: 110 * mib, Speed: 10 * mib, Elapsed: 1}
	if line := m.status(p); line != "9.1% | 10.0 MiB/s | ETA 00:10 | 10.49MB/115.34MB" {
		t.Fatal(line)
	}
	// A quarter-second spike shouldn't make the ETA collapse.
	p.Elapsed += 0.25
	p.Speed = 100 * mib
	p.Downloaded += mib
	if line := m.status(p); !strings.Contains(line, "ETA 00:09") || m.speed >= 12*mib || m.speed <= 10*mib {
		t.Fatal(line)
	}
	p.Speed = mib
	for range 80 {
		p.Elapsed += 0.25
		m.status(p)
	}
	if m.speed > 1.3*mib {
		t.Fatal("failed to adapt to a sustained slowdown", m.speed)
	}
	p.Filename = "audio"
	p.Speed = mib / 2
	p.Elapsed = 1
	p.Downloaded = 0
	p.Total = 3600 * mib
	if line := m.status(p); line != "0.0% | 512.0 KiB/s | ETA 02:00:00 | 0B/3.77GB" {
		t.Fatal(line)
	}
	p.Status = "finished"
	if line := m.status(p); line != "100%" || m.speed != 0 {
		t.Fatal(line)
	}
}

func TestTransferUnknowns(t *testing.T) {
	var m transferMeter
	if line := m.status(transferSample{Downloaded: 2048}); line != "2.0 KiB" {
		t.Fatal(line)
	}
	if line := m.status(transferSample{Downloaded: 4096, Speed: 1024}); line != "4.0 KiB | 1.0 KiB/s" {
		t.Fatal(line)
	}
	if line := m.status(transferSample{Downloaded: 1, Estimated: 2, Speed: 0}); line != "50.0% | 1B/~2B" {
		t.Fatal(line)
	}
	if line := m.status(transferSample{Downloaded: 1, Estimated: 8, Elapsed: 1}); line != "33.3% | 1B/~3B" {
		t.Fatal("estimated size jumped", line)
	}
	if line := m.status(transferSample{Total: 1 << 60, Speed: 0.00001}); strings.Contains(line, "ETA") {
		t.Fatal("impossible ETA", line)
	}
	if line := m.status(transferSample{Filename: "overrun", Total: 10, Downloaded: 20}); line != "100.0%" {
		t.Fatal(line)
	}
}

func TestDownloadSizes(t *testing.T) {
	var m transferMeter
	video := transferSample{Filename: "video", Downloaded: 23e6, Total: 100e6, Speed: 1e6, Elapsed: 23}
	if got := m.status(video); got != "23.0% | 976.6 KiB/s | ETA 01:17 | 23MB/100MB" {
		t.Fatal(got)
	}
	video.Downloaded, video.Total, video.Elapsed = 400e6, 1.4e9, 400
	if got := m.status(video); !strings.HasSuffix(got, " | ETA 16:40 | 400MB/1.4GB") {
		t.Fatal(got)
	}
	audio := transferSample{Filename: "audio", Downloaded: 500e3, Estimated: 2e6}
	if got := m.status(audio); got != "25.0% | 500KB/~2MB" {
		t.Fatal(got)
	}
	audio.Total = 2.5e6
	if got := m.status(audio); got != "20.0% | 500KB/2.5MB" {
		t.Fatal(got)
	}
	if got := m.status(transferSample{Filename: "next", Downloaded: 1024}); got != "1.0 KiB" {
		t.Fatal("stale total", got)
	}
}

func TestNumericStream(t *testing.T) {
	stream := "transfer:garbage\n" + `transfer:{"downloaded_bytes":2048,"total_bytes_estimate":4096,"speed":1024,"elapsed":2,"filename":"video"}` + "\n"
	var events []string
	_, err := ReadProgress(strings.NewReader(stream), func(p Progress) { events = append(events, p.Status) })
	if err != nil || len(events) != 1 || events[0] != "50.0% | 1.0 KiB/s | ETA 00:02 | 2.05KB/~4.1KB" {
		t.Fatal(err, events)
	}
}
