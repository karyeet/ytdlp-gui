package ytdlp

import "strings"

// VideoContainer returns the preset's required container, or an empty
// string when the user chooses it. Older queue entries may have a manual
// format even when the preset now determines the output.
func VideoContainer(codec string) string {
	switch codec {
	case "Compatibility":
		return "MP4"
	case "Highest bitrate", "Efficiency":
		return "Auto"
	default:
		return ""
	}
}

func (d Request) videoArguments() []string {
	limit := ""
	if d.Quality != "Best" {
		limit = "[height<=" + strings.TrimSuffix(d.Quality, "p") + "]"
	}
	format := strings.ToLower(d.Format)
	merge, remux := format, format
	if VideoContainer(d.Codec) == "Auto" {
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
		// Match both split tracks and video with embedded audio. Never fall
		// back to an unrestricted format when either codec is unavailable.
		const avc = "[vcodec~='(?i)^(avc1|avc3|h264)(\\.|$)']"
		const audio = "aac|mp4a(\\.40(\\.(2|5|29))?)?"
		const aac = "[acodec~='(?i)^(" + audio + ")$']"
		const audioOrNone = "[acodec~='(?i)^(none|" + audio + ")$']"
		args = append(args, "-f", "bv*"+limit+avc+audioOrNone+"+ba"+aac+"/b"+limit+avc+aac)
		merge, remux = "mp4", "mp4"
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
