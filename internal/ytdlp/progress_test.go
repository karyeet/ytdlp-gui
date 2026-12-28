package ytdlp

import (
	"slices"
	"strings"
	"testing"
)

func TestMetadataAndArtwork(t *testing.T) {
	stream := "file:broken\nmeta:{\"duration_string\":\"1:20\",\"uploader\":\"A\\nB\"}\ncover:\"frame.jpg\"\n"
	var events []Progress
	failure, err := ReadProgress(strings.NewReader(stream), func(p Progress) { events = append(events, p) })
	if err != nil || failure != "" || len(events) != 2 ||
		events[0].Meta != (Metadata{Duration: "1:20", Uploader: "A B"}) || events[1].CoverPath != "frame.jpg" {
		t.Fatal(events, failure, err)
	}
}

func TestProgress(t *testing.T) {
	var events []Progress
	failure, err := ReadProgress(strings.NewReader("log\ntitle:\"Song: 演奏\"\r\nprogress: 12%\nfile:\"/Music/test.mp3\"\nERROR: not available\n"),
		func(p Progress) { events = append(events, p) })
	if err != nil || failure != "not available" || !slices.Equal(events, []Progress{
		{Title: "Song: 演奏"}, {Status: "12%"}, {Title: "test.mp3", File: "/Music/test.mp3"},
	}) {
		t.Fatalf("unexpected progress: %v, %s, %v", events, failure, err)
	}
}

func TestVideoSourceFormat(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  bool
	}{
		{`"mp4"`, true}, {`"MP4"`, true}, {`"webm"`, false}, {`"mkv"`, false}, {`"mp4.exe"`, false}, {`"mp4\\n"`, false}, {"NA", false}, {"", false},
	} {
		var events []Progress
		_, err := ReadProgress(strings.NewReader("source:"+tc.value+"\nfile:\"/path/temporary.mkv\"\n"), func(p Progress) { events = append(events, p) })
		if err != nil || len(events) != 1 || events[0].SourceMP4 != tc.want {
			t.Errorf("source %q: %v, %v", tc.value, events, err)
		}
	}
}
