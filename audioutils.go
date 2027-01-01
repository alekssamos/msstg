package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// this is an mp3 file or not?
func IsMp3(filename string) bool {
	f, err := os.Open(filename)
	LogError(err)
	if err != nil {
		return false
	}
	defer func() { LogError(f.Close()) }()
	buff := make([]byte, 4)
	_, err = io.ReadAtLeast(f, buff, 4)
	LogError(err)
	if err != nil {
		return false
	}
	// ID3v2 tag в начале файла (ffmpeg/libmp3lame пишет его по умолчанию)
	if bytes.HasPrefix(buff, []byte("ID3")) {
		return true
	}
	// синхрослово кадра MPEG Audio: 11 единичных бит
	return buff[0] == 0xFF && buff[1]&0xE0 == 0xE0
}

// IsWav проверяет, что файл является WAV (RIFF/WAVE).
func IsWav(filename string) bool {
	f, err := os.Open(filename)
	LogError(err)
	if err != nil {
		return false
	}
	defer func() { LogError(f.Close()) }()
	buff := make([]byte, 12)
	if _, err := io.ReadFull(f, buff); err != nil {
		return false
	}
	return bytes.Equal(buff[0:4], []byte("RIFF")) && bytes.Equal(buff[8:12], []byte("WAVE"))
}

// IsOgg проверяет, что файл является OGG.
func IsOgg(filename string) bool {
	f, err := os.Open(filename)
	LogError(err)
	if err != nil {
		return false
	}
	defer func() { LogError(f.Close()) }()
	buff := make([]byte, 4)
	if _, err := io.ReadFull(f, buff); err != nil {
		return false
	}
	return bytes.Equal(buff, []byte("OggS"))
}

// GetDuration возвращает длительность аудиофайла в секундах.
// Поддерживаются WAV, MP3 и OGG (Opus); формат определяется по содержимому.
func GetDuration(filename string) (int, error) {
	switch {
	case IsWav(filename):
		return wavDuration(filename)
	case IsOgg(filename):
		return oggDuration(filename)
	case IsMp3(filename):
		return mp3Duration(filename)
	default:
		return 0, fmt.Errorf("unsupported audio format")
	}
}

// wavDuration считает длительность WAV по заголовкам fmt/data.
func wavDuration(filename string) (int, error) {
	f, err := os.Open(filename)
	if err != nil {
		return 0, err
	}
	defer func() { LogError(f.Close()) }()
	stat, err := f.Stat()
	if err != nil {
		return 0, err
	}
	header := make([]byte, 12)
	if _, err := io.ReadFull(f, header); err != nil {
		return 0, fmt.Errorf("wav: read header: %w", err)
	}
	if !bytes.Equal(header[0:4], []byte("RIFF")) || !bytes.Equal(header[8:12], []byte("WAVE")) {
		return 0, fmt.Errorf("wav: invalid header")
	}
	var byteRate uint32
	var dataSize int64 = -1
	var dataOffset int64
	for {
		chunk := make([]byte, 8)
		if _, err := io.ReadFull(f, chunk); err != nil {
			break
		}
		id := string(chunk[0:4])
		size := int64(binary.LittleEndian.Uint32(chunk[4:8]))
		pos, err := f.Seek(0, io.SeekCurrent)
		if err != nil {
			return 0, err
		}
		switch id {
		case "fmt ":
			buf := make([]byte, 16)
			n, err := io.ReadFull(f, buf)
			if err != nil && err != io.ErrUnexpectedEOF {
				return 0, fmt.Errorf("wav: read fmt: %w", err)
			}
			if n < 16 {
				return 0, fmt.Errorf("wav: short fmt chunk")
			}
			byteRate = binary.LittleEndian.Uint32(buf[8:12])
			if size > 16 {
				if _, err := f.Seek(pos+size+size%2, io.SeekStart); err != nil {
					return 0, err
				}
			}
		case "data":
			dataSize = size
			dataOffset = pos
			goto done
		default:
			if _, err := f.Seek(pos+size+size%2, io.SeekStart); err != nil {
				return 0, err
			}
		}
	}
done:
	if byteRate == 0 {
		return 0, fmt.Errorf("wav: byte rate not found")
	}
	remaining := stat.Size() - dataOffset
	if dataSize < 0 || dataSize > remaining {
		dataSize = remaining
	}
	if dataSize <= 0 {
		return 0, fmt.Errorf("wav: empty audio data")
	}
	return int(dataSize / int64(byteRate)), nil
}

// oggDuration считает длительность OGG Opus по granule position последней страницы.
func oggDuration(filename string) (int, error) {
	f, err := os.Open(filename)
	if err != nil {
		return 0, err
	}
	defer func() { LogError(f.Close()) }()
	var preSkip uint32
	var lastGranule int64 = -1
	firstPage := true
	for {
		header := make([]byte, 27)
		if _, err := io.ReadFull(f, header); err != nil {
			break
		}
		if !bytes.Equal(header[0:4], []byte("OggS")) {
			return 0, fmt.Errorf("ogg: invalid page header")
		}
		granule := int64(binary.LittleEndian.Uint64(header[6:14]))
		segments := int(header[26])
		table := make([]byte, segments)
		if _, err := io.ReadFull(f, table); err != nil {
			return 0, fmt.Errorf("ogg: read segment table: %w", err)
		}
		bodySize := 0
		for _, s := range table {
			bodySize += int(s)
		}
		if firstPage {
			body := make([]byte, bodySize)
			if _, err := io.ReadFull(f, body); err != nil {
				return 0, fmt.Errorf("ogg: read first page: %w", err)
			}
			if bytes.HasPrefix(body, []byte("OpusHead")) && len(body) >= 12 {
				preSkip = uint32(binary.LittleEndian.Uint16(body[10:12]))
			}
			firstPage = false
		} else if bodySize > 0 {
			if _, err := f.Seek(int64(bodySize), io.SeekCurrent); err != nil {
				return 0, err
			}
		}
		if granule > lastGranule {
			lastGranule = granule
		}
	}
	if lastGranule < 0 {
		return 0, fmt.Errorf("ogg: granule position not found")
	}
	samples := lastGranule - int64(preSkip)
	if samples <= 0 {
		samples = lastGranule
	}
	// Opus всегда считает granule в отсчётах 48 кГц
	return int(samples / 48000), nil
}

// id3v2TagSize возвращает размер ID3v2-тега в начале файла (0, если его нет).
func id3v2TagSize(filename string) int64 {
	f, err := os.Open(filename)
	if err != nil {
		return 0
	}
	defer func() { LogError(f.Close()) }()
	header := make([]byte, 10)
	if _, err := io.ReadFull(f, header); err != nil {
		return 0
	}
	if !bytes.HasPrefix(header, []byte("ID3")) {
		return 0
	}
	size := int64(header[6]&0x7F)<<21 | int64(header[7]&0x7F)<<14 | int64(header[8]&0x7F)<<7 | int64(header[9]&0x7F)
	size += 10
	if header[5]&0x10 != 0 {
		size += 10 // footer
	}
	return size
}

// mp3Bitrate определяет битрейт первого кадра MP3 в битах/с.
func mp3Bitrate(filename string, tagSize int64) int {
	f, err := os.Open(filename)
	if err != nil {
		return BITRATE
	}
	defer func() { LogError(f.Close()) }()
	if _, err := f.Seek(tagSize, io.SeekStart); err != nil {
		return BITRATE
	}
	buf := make([]byte, 8192)
	n, _ := io.ReadFull(f, buf)
	buf = buf[:n]
	mpeg1L3 := []int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 0}
	mpeg2L3 := []int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160, 0}
	for i := 0; i+3 < len(buf); i++ {
		if buf[i] != 0xFF || buf[i+1]&0xE0 != 0xE0 {
			continue
		}
		version := (buf[i+1] >> 3) & 0x03
		layer := (buf[i+1] >> 1) & 0x03
		bitrateIdx := int(buf[i+2] >> 4)
		sampleRateIdx := int((buf[i+2] >> 2) & 0x03)
		if version == 1 || layer != 1 || bitrateIdx == 0 || bitrateIdx == 15 || sampleRateIdx == 3 {
			continue
		}
		if version == 3 {
			if kbps := mpeg1L3[bitrateIdx]; kbps > 0 {
				return kbps * 1000
			}
		} else {
			if kbps := mpeg2L3[bitrateIdx]; kbps > 0 {
				return kbps * 1000
			}
		}
	}
	return BITRATE
}

// mp3Duration считает длительность MP3 как CBR: размер аудиоданных / битрейт.
func mp3Duration(filename string) (int, error) {
	stat, err := os.Stat(filename)
	if err != nil {
		LogError(err)
		return 0, err
	}
	tagSize := id3v2TagSize(filename)
	audioSize := stat.Size() - tagSize
	if audioSize <= 0 {
		return 0, fmt.Errorf("mp3: empty audio data")
	}
	bitrate := mp3Bitrate(filename, tagSize)
	return int(audioSize * 8 / int64(bitrate)), nil
}

// DurationMp3 — прежнее имя, оставлено для совместимости.
func DurationMp3(filename string, bitrate int) (int, error) {
	if !IsMp3(filename) {
		return 0, fmt.Errorf("this file is not an mp3")
	}
	stat, err := os.Stat(filename)
	LogError(err)
	if err != nil {
		return 0, err
	}
	audioSize := max(stat.Size()-id3v2TagSize(filename), 0)
	return int(audioSize * int64(8) / int64(bitrate)), nil
}

// chapterNumberFromAudio достаёт номер главы из имени файла части вида
// "1_2.mp3" (глава_часть).
func chapterNumberFromAudio(name string) (uint, bool) {
	base := strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
	num, _, ok := strings.Cut(base, "_")
	if !ok {
		return 0, false
	}
	v, err := strconv.ParseUint(num, 10, 64)
	if err != nil || v == 0 {
		return 0, false
	}
	return uint(v), true
}

// Concat склеивает mp3-части одной главы в chapter<N>.mp3 через ffmpeg concat.
// В папке с mp3 создаётся input.txt со списком файлов; имя результата берётся
// из номера главы в имени первой части ("1_2.mp3" → chapter1.mp3).
// Возвращает путь к склеенному файлу или "" при ошибке.
func Concat(audios []string) string {
	if len(audios) == 0 {
		return ""
	}
	dir := filepath.Dir(audios[0])
	var list strings.Builder
	for _, a := range audios {
		name := filepath.Base(a)
		name = strings.ReplaceAll(name, "'", `'\''`)
		fmt.Fprintf(&list, "file '%s'\n", name)
	}
	inputPath := filepath.Join(dir, "input.txt")
	if err := os.WriteFile(inputPath, []byte(list.String()), 0644); err != nil {
		log.Printf("concat: write %s: %v", inputPath, err)
		return ""
	}
	chapter := uint(1)
	if n, ok := chapterNumberFromAudio(audios[0]); ok {
		chapter = n
	}
	outName := fmt.Sprintf("chapter%d.mp3", chapter)
	outPath := filepath.Join(dir, outName)
	cmd := exec.Command("ffmpeg",
		"-y", "-hide_banner", "-loglevel", "error",
		"-f", "concat", "-safe", "0",
		"-i", "input.txt",
		"-c:a", "copy",
		outName,
	)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		log.Printf("concat %s: %v: %s", outPath, err, strings.TrimSpace(string(out)))
		LogError(os.Remove(outPath))
		return ""
	}
	if fi, err := os.Stat(outPath); err != nil || fi.Size() == 0 {
		log.Printf("concat %s: result missing or empty: %v", outPath, err)
		LogError(os.Remove(outPath))
		return ""
	}
	return outPath
}
