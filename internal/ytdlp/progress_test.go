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
