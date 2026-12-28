//go:build integration

package desktop

import (
	"bytes"
	"encoding/binary"
	"strings"
)

// Keep the MP4 parseable while providing enough bytes to test range requests.
// A zero-size free box extends through the end of the file.
func paddedMP4(size int) []byte {
	data := make([]byte, size)
	n := copy(data, codecSample("resume", "avc1", "mp4a"))
	copy(data[n+4:], "free")
	return data
}

// Build tiny ISO BMFF samples entirely in memory. One synthetic packet per
// track exercises demux, stream selection and stream copy, not decoding.
// Put the ID in a packet so we can identify it even after remux to Matroska.
func codecSample(id, video, audio string) []byte {
	word := func(values ...uint32) []byte {
		var b []byte
		for _, v := range values {
			b = binary.BigEndian.AppendUint32(b, v)
		}
		return b
	}
	box := func(tag string, fields ...[]byte) []byte {
		data := bytes.Join(fields, nil)
		header := append(word(uint32(len(data)+8)), tag...)
		return append(header, data...)
	}
	track := func(n uint32, handler string, entry []byte, offset, size int) []byte {
		mdhd := box("mdhd", word(0, 0, 0, 1000, 1000, 0))
		hdlr := box("hdlr", word(0, 0), []byte(handler), make([]byte, 13))
		table := box("stbl", box("stsd", word(0, 1), entry), box("stts", word(0, 1, 1, 1000)), box("stsc", word(0, 1, 1, 1, 1)),
			box("stsz", word(0, uint32(size), 1)), box("stco", word(0, 1, uint32(offset))))
		return box("trak", box("tkhd", word(3, 0, 0, n, 0, 1000), make([]byte, 60)), box("mdia", mdhd, hdlr, box("minf", table)))
	}
	// Video sample entry, 16 x 16, 72 dpi.
	header := word(0, 1, 0, 0, 0, 0, 0x100010, 0x480000, 0x480000, 0)
	header = append(header, 0, 1)
	header = append(header, make([]byte, 32)...)
	header = append(header, word(0x18ffff)...)
	var entry, packet []byte
	switch strings.Split(video, ".")[0] {
	case "avc1":
		entry = box("avc1", header, box("avcC", []byte{1, 66, 0, 30, 255, 224, 0}))
		packet = []byte{0, 0, 0, 2, 0x65, 0x88}
	case "av01":
		entry = box("av01", header, box("av1C", word(0x81000c00)))
		packet = []byte{0x12, 0}
	case "hev1":
		entry = box("hvc1", header, box("hvcC", []byte{1}, make([]byte, 22)))
		packet = []byte{0, 0, 0, 3, 0x26, 1, 0x80}
	case "vp09", "vp9":
		entry = box("vp09", header, box("vpcC", word(0x01000000, 0x000a8201, 0x01010000)))
		packet = word(0x82498342, 0xf000, 0xf6000000, 0)
	}
	packet = append(packet, []byte("sample-"+id+"!")...)
	sound := box("mp4a", word(0, 1, 0, 0, 0x20010, 0, 44100<<16), box("esds", word(0), []byte{
		3, 25, 0, 1, 0, 4, 17, 0x40, 0x15, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 5, 2, 0x12, 0x10, 6, 1, 2}))
	frame := []byte{0x21, 0x10, 4, 0x60, 0x8c, 0x1c}
	if audio == "opus" {
		sound = box("Opus", word(0, 1, 0, 0, 0x20010, 0, 48000<<16), box("dOps", []byte{0, 2, 0, 0}, word(48000), []byte{0, 0, 0}))
		frame = []byte{0xf8, 0xff, 0xfe}
	}
	ftyp := box("ftyp", []byte("isom"), word(1), []byte("isommp42"))
	offset := len(ftyp) + 8
	var videoTrack, audioTrack []byte
	if video != "none" {
		videoTrack = track(1, "vide", entry, offset, len(packet))
	}
	if audio != "none" {
		audioTrack = track(2, "soun", sound, offset+len(packet), len(frame))
	}
	movie := box("moov", box("mvhd", word(0, 0, 0, 1000, 1000), make([]byte, 80)), videoTrack, audioTrack)
	return bytes.Join([][]byte{ftyp, box("mdat", packet, frame), movie}, nil)
}
