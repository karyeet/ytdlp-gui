package ytdlp

import (
	"fmt"
	"math"
	"strconv"
)

type transferSample struct {
	Filename   string
	Status     string
	Downloaded float64 `json:"downloaded_bytes"`
	Total      float64 `json:"total_bytes"`
	Estimated  float64 `json:"total_bytes_estimate"`
	Speed      float64
	Elapsed    float64
}

// One meter per subprocess. A new stream must not inherit the speed or
// estimated length of a previous audio, video or subtitle transfer.
type transferMeter struct {
	file                                 string
	elapsed, downloaded, speed, estimate float64
}

func (m *transferMeter) status(p transferSample) string {
	if p.Status == "finished" {
		*m = transferMeter{}
		return "100%"
	}
	if p.Filename != m.file || p.Downloaded < m.downloaded || p.Elapsed < m.elapsed {
		*m = transferMeter{file: p.Filename}
	}

	// Use a five-second exponential moving average. Limit the influence
	// of a single burst, but follow sustained changes in either direction.
	delta := p.Elapsed - m.elapsed
	weight := delta / (5 + delta)
	m.elapsed, m.downloaded = p.Elapsed, p.Downloaded
	if m.speed <= 0 {
		m.speed = p.Speed
	} else if p.Speed > 0 {
		m.speed += weight * (min(p.Speed, 3*m.speed) - m.speed)
	}
	total := p.Total
	if total <= 0 {
		if m.estimate <= 0 {
			m.estimate = p.Estimated
		} else if p.Estimated > 0 {
			m.estimate += weight * (p.Estimated - m.estimate)
		}
		total = m.estimate
	}
	text := transferSize(p.Downloaded)
	if total > 0 {
		text = fmt.Sprintf("%.1f%%", min(100, 100*(p.Downloaded/total)))
	}
	if m.speed > 0 {
		text += " | " + transferSize(m.speed) + "/s"
		seconds := math.Round((total - p.Downloaded) / m.speed)
		if total > 0 && seconds >= 0 && seconds < 365*24*3600 {
			n := int(seconds)
			text += " | ETA "
			if n >= 3600 {
				text += fmt.Sprintf("%02d:", n/3600)
			}
			text += fmt.Sprintf("%02d:%02d", n/60%60, n%60)
		}
	}
	if total > 0 && p.Downloaded >= 0 && p.Downloaded <= total {
		prefix := ""
		if p.Total <= 0 {
			prefix = "~"
		}
		text += " | " + compactSize(p.Downloaded) + "/" + prefix + compactSize(total)
	}
	return text
}

// Use decimal units like the saved file size, keeping the existing binary speed units.
func compactSize(bytes float64) string {
	units := [...]string{"B", "KB", "MB", "GB", "TB", "PB", "EB"}
	i := 0
	for bytes >= 1000 && i < len(units)-1 {
		bytes /= 1000
		i++
	}
	return strconv.FormatFloat(math.Round(bytes*100)/100, 'f', -1, 64) + units[i]
}

func transferSize(bytes float64) string {
	if bytes >= 1<<20 {
		return fmt.Sprintf("%.1f MiB", bytes/(1<<20))
	}
	return fmt.Sprintf("%.1f KiB", bytes/1024)
}
