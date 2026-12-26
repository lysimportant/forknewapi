package middleware

import (
	"bytes"
	"encoding/binary"
	"io"
	"testing"

	"github.com/stretchr/testify/require"
)

func videoDurationTestAtom(kind string, payload []byte) []byte {
	atom := binary.BigEndian.AppendUint32(nil, uint32(8+len(payload)))
	atom = append(atom, kind...)
	return append(atom, payload...)
}

func videoDurationTestMovie(version byte, timescale uint32, duration uint64) []byte {
	size := 100
	if version == 1 {
		size = 112
	}
	payload := make([]byte, size)
	payload[0] = version
	if version == 1 {
		binary.BigEndian.PutUint32(payload[20:24], timescale)
		binary.BigEndian.PutUint64(payload[24:32], duration)
	} else {
		binary.BigEndian.PutUint32(payload[12:16], timescale)
		binary.BigEndian.PutUint32(payload[16:20], uint32(duration))
	}
	return videoDurationTestAtom("moov", videoDurationTestAtom("mvhd", payload))
}

func TestVideoUploadDurationReadsOnlyRecognizedMovieHeaders(t *testing.T) {
	fragmentHeader := binary.BigEndian.AppendUint64([]byte{1, 0, 0, 0}, 3_600_001)
	fragmented := videoDurationTestAtom("moov", append(
		videoDurationTestMovie(0, 1000, 0)[8:],
		videoDurationTestAtom("mvex", videoDurationTestAtom("mehd", fragmentHeader))...,
	))
	for _, test := range []struct {
		name string
		body []byte
		over bool
	}{
		{"mp4 exactly on limit", videoDurationTestMovie(0, 1000, 3_600_000), false},
		{"mov one tick above limit", videoDurationTestMovie(0, 1000, 3_600_001), true},
		{"64-bit movie duration", videoDurationTestMovie(1, 1_000_000_000, 3_600_000_000_001), true},
		{"fragmented mp4 declares overall duration", fragmented, true},
		{"undefined v0 duration", videoDurationTestMovie(0, 1000, uint64(^uint32(0))), false},
		{"undefined v1 duration", videoDurationTestMovie(1, 1000, ^uint64(0)), false},
		{"zero timescale", videoDurationTestMovie(0, 0, 10_000), false},
		{"bad version", videoDurationTestMovie(2, 1000, 4_000_000), false},
		{"unknown container", []byte("\x1a\x45\xdf\xa3unknown video"), false},
		{"short movie header", videoDurationTestAtom("moov", videoDurationTestAtom("mvhd", make([]byte, 12))), false},
		{"malformed outer bounds", []byte("\xff\xff\xff\xffmoov"), false},
	} {
		t.Run(test.name, func(t *testing.T) {
			require.Equal(t, test.over, videoUploadExceedsDuration(bytes.NewReader(test.body), int64(len(test.body)), 3600))
		})
	}
}

type sparseVideoDurationFixture struct {
	t          *testing.T
	mdat       []byte
	moov       []byte
	moovOffset int64
	readBytes  int
}

func (f *sparseVideoDurationFixture) ReadAt(p []byte, off int64) (int, error) {
	f.readBytes += len(p)
	switch {
	case off < int64(len(f.mdat)):
		return bytes.NewReader(f.mdat).ReadAt(p, off)
	case off >= f.moovOffset:
		return bytes.NewReader(f.moov).ReadAt(p, off-f.moovOffset)
	default:
		f.t.Error("duration probe read the media payload")
		return 0, io.EOF
	}
}

func TestVideoUploadDurationSkipsLargeMediaAndBoundsAtomReads(t *testing.T) {
	const moovOffset = 180 << 20
	mdat := binary.BigEndian.AppendUint32(nil, 1)
	mdat = append(mdat, "mdat"...)
	mdat = binary.BigEndian.AppendUint64(mdat, moovOffset)
	fixture := &sparseVideoDurationFixture{
		t: t, mdat: mdat, moov: videoDurationTestMovie(1, 1000, 4_000_000), moovOffset: moovOffset,
	}
	require.True(t, videoUploadExceedsDuration(fixture, moovOffset+int64(len(fixture.moov)), 3600))
	require.Less(t, fixture.readBytes, 128)

	emptyAtom := videoDurationTestAtom("free", nil)
	headers := bytes.Repeat(emptyAtom, maxVideoDurationAtoms)
	movieAtEnd := append(headers, fixture.moov...)
	require.False(t, videoUploadExceedsDuration(bytes.NewReader(movieAtEnd), int64(len(movieAtEnd)), 3600))
}
