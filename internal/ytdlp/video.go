package ytdlp

import "strings"

func (d Request) videoArguments() []string {
	limit := ""
	if d.Quality != "Best" {
		limit = "[height<=" + strings.TrimSuffix(d.Quality, "p") + "]"
	}
	// Preserve MP4 for inspection. Stage other video containers in Matroska.
	merge, remux := "mp4/mkv", "mp4>mp4/mkv"
	// Embed SRT in Matroska before inspecting the tracks. Rewriting a VP9
	// MP4 to add subtitles can destroy its codec configuration.
	if d.Subtitles != "" {
		merge, remux = "mkv", "mkv"
	}
	var args []string
	switch d.Codec {
	case "Compatibility":
		args = append(args, "-f", compatibilitySelector(limit))
	case "Efficiency":
		limit += "[vcodec~='(?i)^(av0?1|vp0?9)(\\.|$)']"
		args = append(args, "--format-sort", "res,vcodec:av1,acodec:opus")
	case "Highest bitrate":
		args = append(args, "--format-sort-force", "--format-sort", "br")
	}
	if limit != "" && d.Codec != "Compatibility" {
		args = append(args, "-f", "bv*"+limit+"+ba/b"+limit)
	}
	return append(args, "--merge-output-format", merge, "--remux-video", remux)
}

// Use yt-dlp's ordered alternatives so only the winning streams are fetched.
// Try both split and combined tracks at each tier, with the same quality cap.
func compatibilitySelector(limit string) string {
	const avc = "[vcodec~='(?i)^(avc1|avc3|h264)(\\.|$)']"
	const hevc = "[vcodec~='(?i)^(hev1|hvc1|hevc|h265)(\\.|$)']"
	const vp9 = "[vcodec~='(?i)^vp0?9(\\.|$)']"
	const av1 = "[vcodec~='(?i)^av0?1(\\.|$)']"
	const audio = "aac|mp4a(\\.40(\\.(2|5|29))?)?"
	const aac = "[acodec~='(?i)^(" + audio + ")$']"
	const audioOrNone = "[acodec~='(?i)^(none|" + audio + ")$']"
	withAAC := func(codec string) string {
		video := limit + codec
		return "bv*" + video + audioOrNone + "+ba" + aac + "/b" + video + aac
	}
	original := func(codec string) string {
		video := limit + codec
		return "bv*" + video + "+ba/b" + video
	}
	return strings.Join([]string{
		withAAC(avc), original(avc), original(vp9),
		withAAC(hevc), original(hevc), original(av1), original(""),
	}, "/")
}
