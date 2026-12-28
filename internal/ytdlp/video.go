package ytdlp

import "strings"

const avc = "[vcodec~='(?i)^(avc1|avc3|h264)(\\.|$)']"
const hevc = "[vcodec~='(?i)^(hev1|hvc1|hevc|h265)(\\.|$)']"
const vp9 = "[vcodec~='(?i)^vp0?9(\\.|$)']"
const av1 = "[vcodec~='(?i)^av0?1(\\.|$)']"

// Try both split and combined streams before moving to the next codec.
func streams(filter string) string {
	return "bv*" + filter + "+ba/b" + filter
}

func (d Request) videoArguments() []string {
	limit := ""
	if d.Quality != "Best" {
		limit = "[height<=" + strings.TrimSuffix(d.Quality, "p") + "]"
	}
	var args []string
	selector := streams(limit)
	switch d.Codec {
	case "Compatibility":
		selector = compatibilitySelector(limit)
	case "Efficiency":
		args = append(args, "--format-sort", "res,vcodec:av1,acodec:opus")
		selector = strings.Join([]string{streams(limit + av1), streams(limit + vp9), streams(limit + hevc), streams(limit + avc), selector}, "/")
	case "Highest bitrate":
		args = append(args, "--format-sort-force", "--format-sort", "br")
	}
	// Prefer a file with audio. A silent video is still a valid download.
	selector += "/bv" + limit
	if limit != "" {
		// When no known height fits, allow streams without a reported height.
		unknown := strings.Replace(limit, "<=", "<=?", 1)
		selector += "/" + streams(unknown) + "/bv" + unknown
	}
	// This option only affects actual merges. Never force a conversion of a
	// complete source. Stage split subtitles in MKV before inspecting codecs.
	merge := "mp4/mkv"
	if d.Subtitles != "" {
		merge = "mkv"
	}
	return append(args, "-f", selector, "--merge-output-format", merge)
}

func compatibilitySelector(limit string) string {
	const audio = "aac|mp4a(\\.40(\\.(2|5|29))?)?"
	const aac = "[acodec~='(?i)^(" + audio + ")$']"
	const audioOrNone = "[acodec~='(?i)^(none|" + audio + ")$']"
	withAAC := func(codec string) string {
		video := limit + codec
		return "bv*" + video + audioOrNone + "+ba" + aac + "/b" + video + aac
	}
	original := func(codec string) string {
		return streams(limit + codec)
	}
	return strings.Join([]string{
		withAAC(avc), original(avc), original(vp9),
		withAAC(hevc), original(hevc), original(av1), original(""),
	}, "/")
}
