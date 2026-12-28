package ytdlp

import "strings"

// AutoContainer also applies to older queue entries with a fixed format.
func AutoContainer(codec string) bool {
	return codec == "Compatibility" || codec == "Highest bitrate" || codec == "Efficiency"
}

func (d Request) videoArguments() []string {
	limit := ""
	if d.Quality != "Best" {
		limit = "[height<=" + strings.TrimSuffix(d.Quality, "p") + "]"
	}
	format := strings.ToLower(d.Format)
	merge, remux := format, format
	// Even Automatic may receive VP9 inside MP4. Avoid rewriting those
	// tracks in MP4 until the result has been inspected.
	if AutoContainer(d.Codec) || d.Format == "MP4" {
		// Ask yt-dlp to use its codec table for separate tracks. Preserve
		// existing MP4 files for inspection and convert other containers to MKV.
		merge, remux = "mp4/mkv", "mp4>mp4/mkv"
		// Embed SRT directly in Matroska. Rewriting a VP9 MP4 to add
		// subtitles can destroy its codec configuration before we probe it.
		if d.Subtitles != "" {
			merge, remux = "mkv", "mkv"
		}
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
