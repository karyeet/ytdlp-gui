package ytdlp

import "strings"

// AudioOutput resolves the profile while honoring manual choices in old queues.
func (d Request) AudioOutput() string {
	if d.Format != "Auto" {
		return d.Format
	}
	if d.Codec == "Compatibility" {
		return "MP3"
	}
	return "Original"
}

func (d Request) audioArguments() []string {
	if d.Format == "Original" {
		return []string{"-f", "bestaudio"}
	}
	// Prefer audio-only streams. Fall back to extracting audio from a video.
	selector := "bestaudio/best"
	var args []string
	if d.Format == "Auto" {
		switch d.Codec {
		case "Highest bitrate":
			args = append(args, "--format-sort-force", "--format-sort", "abr,br")
		case "Efficiency":
			selector = "bestaudio[acodec~='(?i)^opus']/bestaudio[acodec~='(?i)^(aac|mp4a)']/" + selector
		case "Compatibility":
			selector = "bestaudio[acodec=mp3]/" + selector
		}
	}
	output := strings.ToLower(d.AudioOutput())
	if output == "original" {
		output = "best"
	}
	return append(args, "-f", selector, "-x", "--audio-format", output)
}
