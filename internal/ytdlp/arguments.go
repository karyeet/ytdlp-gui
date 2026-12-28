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
var AudioFormats = []string{"Original", "MP3", "M4A"}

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
		validFormat = slices.Contains(AudioFormats, d.Format)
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
		if d.Format == "Original" {
			args = append(args, "-f", "bestaudio")
		} else {
			if ffmpeg == "" {
				return nil, errors.New("Audio conversion requires FFmpeg. Choose Original or install FFmpeg.")
			}
			args = append(args, "-f", "bestaudio/best", "-x", "--audio-format", strings.ToLower(d.Format))
		}
	} else {
		if ffmpeg == "" {
			return nil, errors.New("Video downloads require the bundled FFmpeg.")
		}
		// Before merging or embedding subtitles, record the selected video
		// stream's extension. For a combined stream, use the format itself.
		args = append(args, "--print", "before_dl:source:%(requested_formats.0.ext,ext)j")
		args = append(args, d.videoArguments()...)
		if d.Subtitles != "" {
			langs, err := LanguageSelector(d.Subtitles)
			if err != nil {
				return nil, err
			}
			args = append(args, "--embed-subs", "--sub-langs", langs, "--sub-format", "srt/vtt/ass/ttml/best", "--convert-subs", "srt")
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
