package middleware

import (
	"encoding/binary"
	"fmt"
	"io"
	"os"
)

// Movie duration probing reads only bounded atom headers and duration fields.
// Media payloads are skipped by offset, including when moov follows mdat.
const maxVideoDurationAtoms = 512

type videoAtom struct {
	kind    string
	payload int64
	end     int64
}

// A multipart part is not seekable. Spool it within the upload limit so the
// atom probe can jump to the movie header without holding the file in memory.
func videoUploadPartExceedsDuration(source io.Reader, maxBytes int64, maxSeconds uint32) (bool, error) {
	file, err := os.CreateTemp("", "video-duration-*")
	if err != nil {
		return false, err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	size, err := io.Copy(file, io.LimitReader(source, maxBytes+1))
	if err != nil {
		return false, err
	}
	if size > maxBytes {
		return false, fmt.Errorf("video file exceeds size limit")
	}
	return videoUploadExceedsDuration(file, size, maxSeconds), nil
}

func nextVideoAtom(file io.ReaderAt, offset, end int64, budget *int) (videoAtom, bool) {
	if *budget <= 0 || end-offset < 8 {
		return videoAtom{}, false
	}
	(*budget)--
	var header [16]byte
	if _, err := file.ReadAt(header[:8], offset); err != nil {
		return videoAtom{}, false
	}
	size := uint64(binary.BigEndian.Uint32(header[:4]))
	headerSize := int64(8)
	switch size {
	case 0:
		size = uint64(end - offset)
	case 1:
		if end-offset < 16 {
			return videoAtom{}, false
		}
		if _, err := file.ReadAt(header[8:], offset+8); err != nil {
			return videoAtom{}, false
		}
		size = binary.BigEndian.Uint64(header[8:])
		headerSize = 16
	}
	if size < uint64(headerSize) || size > uint64(end-offset) {
		return videoAtom{}, false
	}
	return videoAtom{kind: string(header[4:8]), payload: offset + headerSize, end: offset + int64(size)}, true
}

// videoUploadExceedsDuration returns false for unknown, malformed, or
// fragmented containers that do not state a finite overall movie duration.
func videoUploadExceedsDuration(file io.ReaderAt, size int64, maxSeconds uint32) bool {
	budget := maxVideoDurationAtoms
	for offset := int64(0); offset < size; {
		atom, ok := nextVideoAtom(file, offset, size, &budget)
		if !ok {
			return false
		}
		offset = atom.end
		if atom.kind != "moov" {
			continue
		}
		return videoMovieExceedsDuration(file, atom, &budget, maxSeconds)
	}
	return false
}

func videoMovieExceedsDuration(file io.ReaderAt, movie videoAtom, budget *int, maxSeconds uint32) bool {
	var timescale uint32
	var movieExtends videoAtom
	for offset := movie.payload; offset < movie.end; {
		child, ok := nextVideoAtom(file, offset, movie.end, budget)
		if !ok {
			return false
		}
		offset = child.end
		switch child.kind {
		case "mvhd":
			var duration uint64
			timescale, duration = videoMovieHeaderDuration(file, child)
			// Compare integer ticks instead of rounding a fractional second.
			if timescale != 0 && duration > uint64(maxSeconds)*uint64(timescale) {
				return true
			}
		case "mvex":
			movieExtends = child
		}
	}
	// A fragmented MP4 can declare its overall duration in mvex/mehd,
	// in the mvhd timescale. No per-fragment samples are read.
	if timescale == 0 {
		return false
	}
	for offset := movieExtends.payload; offset < movieExtends.end; {
		child, ok := nextVideoAtom(file, offset, movieExtends.end, budget)
		if !ok {
			return false
		}
		offset = child.end
		if child.kind == "mehd" {
			return videoFragmentHeaderDuration(file, child) > uint64(maxSeconds)*uint64(timescale)
		}
	}
	return false
}

func videoMovieHeaderDuration(file io.ReaderAt, atom videoAtom) (uint32, uint64) {
	var header [32]byte
	if atom.end-atom.payload < 20 {
		return 0, 0
	}
	if _, err := file.ReadAt(header[:20], atom.payload); err != nil {
		return 0, 0
	}
	// Returning a zero duration for the reserved unknown marker still lets
	// the caller interpret a valid mehd using the movie timescale.
	switch header[0] {
	case 0:
		timescale := binary.BigEndian.Uint32(header[12:16])
		duration := binary.BigEndian.Uint32(header[16:20])
		if duration == ^uint32(0) {
			duration = 0
		}
		return timescale, uint64(duration)
	case 1:
		if atom.end-atom.payload < int64(len(header)) {
			return 0, 0
		}
		if _, err := file.ReadAt(header[20:], atom.payload+20); err != nil {
			return 0, 0
		}
		timescale := binary.BigEndian.Uint32(header[20:24])
		duration := binary.BigEndian.Uint64(header[24:])
		if duration == ^uint64(0) {
			duration = 0
		}
		return timescale, duration
	}
	return 0, 0
}

func videoFragmentHeaderDuration(file io.ReaderAt, atom videoAtom) uint64 {
	var header [12]byte
	if atom.end-atom.payload < 8 {
		return 0
	}
	if _, err := file.ReadAt(header[:8], atom.payload); err != nil {
		return 0
	}
	switch header[0] {
	case 0:
		if duration := binary.BigEndian.Uint32(header[4:8]); duration != ^uint32(0) {
			return uint64(duration)
		}
	case 1:
		if atom.end-atom.payload < int64(len(header)) {
			return 0
		}
		if _, err := file.ReadAt(header[8:], atom.payload+8); err != nil {
			return 0
		}
		if duration := binary.BigEndian.Uint64(header[4:]); duration != ^uint64(0) {
			return duration
		}
	}
	return 0
}
