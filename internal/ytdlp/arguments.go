// Package ytdlp builds download commands and parses yt-dlp output.
package ytdlp

import (
	"errors"
	"regexp"
	"slices"
	"strings"

	"github.com/karyeet/ytdlp-gui/internal/validate"
)

var MediaTypes = []string{"Video", "Audio"}
var Qualities = []string{"Best", "2160p", "1440p", "1080p", "720p", "480p", "360p"}
var CodecFormats = []string{"Automatic", "Highest bitrate", "Compatibility", "Efficiency"}

type Request struct {
	Codec                                string // Empty in queues saved before codec preferences were available.
	Link, Folder, Media, Quality, Format string
	Subtitles                            string // Comma-separated language tags, empty for no subtitles.
}

// Arguments validates the request and terminates option parsing before the URL.
func (d Request) Arguments(ffmpeg string) ([]string, error) {
	if d.Codec != "" && !slices.Contains(CodecFormats, d.Codec) {
		return nil, errors.New("Invalid codec preference.")
	}
	// Accept previous queue values but never use them to select a video container.
	validFormat := d.Format == "Auto" || d.Format == "MP4" || d.Format == "MKV"
	if d.Media == "Audio" {
		validFormat = d.Format == "Auto" || d.Format == "Original" || d.Format == "MP3" || d.Format == "M4A"
	}
	if !validate.Link(d.Link) || !validate.LocalPath(d.Folder) || !slices.Contains(MediaTypes, d.Media) || !slices.Contains(Qualities, d.Quality) || !validFormat {
		return nil, errors.New("Invalid URL, output folder or download options.")
	}
	args := []string{
		"--ignore-config", "--no-plugin-dirs", "--windows-filenames", "--no-playlist", "--playlist-items", "1", "--no-simulate", "--no-overwrites", "--continue", "--part",
		"--encoding", "utf-8", "--newline", "--progress", "--progress-delta", "0.25", "--color", "never",
		"--print", "before_dl:title:%(title)j",
		"--print", "before_dl:meta:%(.{duration_string,height,fps,uploader})j",
		"--print", "after_move:file:%(filepath)j",
		"--progress-template", "download:transfer:%(progress.{filename,status,downloaded_bytes,total_bytes,total_bytes_estimate,speed,elapsed})j",
		"--paths", ".", "--output", "%(title).160B [%(id)s].%(ext)s",
	}
	if ffmpeg != "" {
		args = append(args, "--ffmpeg-location", ffmpeg)
	}
	if d.Media == "Audio" {
		if d.Format != "Original" && ffmpeg == "" {
			return nil, errors.New("Audio extraction requires the bundled FFmpeg.")
		}
		args = append(args, d.audioArguments()...)
	} else {
		if ffmpeg == "" {
			return nil, errors.New("Video downloads require the bundled FFmpeg.")
		}
		// A second requested stream means yt-dlp must merge tracks.
		// Print a fixed marker only, never the per-stream URLs.
		args = append(args, "--print", "before_dl:split:%(requested_formats.1.ext&yes|no)s")
		args = append(args, d.videoArguments()...)
		if d.Subtitles != "" {
			langs, err := LanguageSelector(d.Subtitles)
			if err != nil {
				return nil, err
			}
			// WebM accepts only WebVTT subtitles. Matroska can also carry them,
			// and yt-dlp converts them to timed text when embedding into MP4.
			args = append(args, "--embed-subs", "--sub-langs", langs, "--sub-format", "vtt/srt/ass/ttml/best", "--convert-subs", "vtt")
		}
	}
	return append(args, "--", d.Link), nil
}

var languageTag = regexp.MustCompile("^[A-Za-z]{2,3}(-[A-Za-z0-9]{1,8})*$")

// yt-dlp treats language selectors as regular expressions. Accept only literal
// language tags and include regional variants of each requested language.
func LanguageSelector(input string) (string, error) {
	invalid := errors.New("Enter comma-separated language codes such as en, es, pt-BR.")
	if len(input) > 512 {
		return "", invalid
	}
	tags := strings.Split(input, ",")
	for i, tag := range tags {
		tag = strings.Trim(tag, " ")
		if !languageTag.MatchString(tag) || strings.EqualFold(tag, "all") {
			return "", invalid
		}
		tags[i] = tag + "(?:-.*)?"
	}
	return strings.Join(tags, ","), nil
}
