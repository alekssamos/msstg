package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/alekssamos/msstg/neuralvoices"
)

const BITRATE = 48000

const (
	MAXRETRY = 3
	// таймаут одной попытки синтеза и конвертации
	speakTimeout = 3 * time.Minute
)

// rateToMultiplier переводит скорость в процентах (-100..+100) в множитель
// для NeuralVoicesLocal (0.1..10, где 1.0 — обычная скорость).
func rateToMultiplier(rate int) float64 {
	m := 1 + float64(rate)/100
	if m < 0.1 {
		m = 0.1
	}
	if m > 10 {
		m = 10
	}
	return m
}

func clampPercent(v int) float64 {
	if v < -100 {
		v = -100
	}
	if v > 100 {
		v = 100
	}
	return float64(v)
}

// volumeToFraction переводит громкость в процентах в долю 0..1.
// Ноль в msstg означает «без изменения», то есть полную громкость.
func volumeToFraction(volume int) float64 {
	if volume <= 0 {
		return 1.0
	}
	if volume > 100 {
		volume = 100
	}
	return float64(volume) / 100
}

// wavToMp3 конвертирует WAV от NeuralVoicesLocal в MP3 для Telegram.
func wavToMp3(ctx context.Context, wav, mp3 string) error {
	cmd := exec.CommandContext(ctx, "ffmpeg",
		"-y", "-hide_banner", "-loglevel", "error",
		"-i", wav,
		"-vn", "-ac", "1", "-ar", "24000",
		"-codec:a", "libmp3lame",
		"-b:a", fmt.Sprintf("%dk", BITRATE/1000),
		mp3,
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("ffmpeg: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// wavToOgg конвертирует WAV от NeuralVoicesLocal в OGG/Opus.
func wavToOgg(ctx context.Context, wav, ogg string) error {
	cmd := exec.CommandContext(ctx, "ffmpeg",
		"-y", "-hide_banner", "-loglevel", "error",
		"-i", wav,
		"-vn", "-ac", "1", "-ar", "48000",
		"-codec:a", "libopus",
		"-b:a", fmt.Sprintf("%dk", BITRATE/1000),
		ogg,
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("ffmpeg: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// convertAudio конвертирует WAV в нужный формат.
func convertAudio(ctx context.Context, format, wav, out string) error {
	switch format {
	case "wav":
		return os.Rename(wav, out)
	case "mp3":
		return wavToMp3(ctx, wav, out)
	case "ogg":
		return wavToOgg(ctx, wav, out)
	default:
		return fmt.Errorf("unsupported format %q", format)
	}
}

// isValidAudio проверяет, что файл соответствует ожидаемому формату.
func isValidAudio(format, filename string) bool {
	switch format {
	case "wav":
		return IsWav(filename)
	case "mp3":
		return IsMp3(filename)
	case "ogg":
		return IsOgg(filename)
	default:
		return false
	}
}

// Speak синтезирует текст через NeuralVoicesLocal и сохраняет результат в
// writeMedia в формате format: "wav", "mp3" или "ogg".
func Speak(ctx context.Context, text, voice, writeMedia string, rate, pitch, volume int, format string) bool {
	if strings.TrimSpace(text) == "" {
		log.Println("empty text")
		return false
	}
	format = strings.ToLower(strings.TrimSpace(format))
	switch format {
	case "wav", "mp3", "ogg":
	default:
		log.Printf("Speak: unsupported format %q\n", format)
		return false
	}

	baseOpts := []neuralvoices.Option{
		neuralvoices.WithRate(rateToMultiplier(rate)),
		neuralvoices.WithPitch(clampPercent(pitch)),
		neuralvoices.WithVolume(volumeToFraction(volume)),
	}
	var opts []neuralvoices.Option
	if voice != "" {
		opts = append([]neuralvoices.Option{neuralvoices.WithVoice(voice)}, baseOpts...)
	} else {
		opts = baseOpts
	}

	tmpWav := writeMedia + ".src.wav"
	defer func() { LogError(os.Remove(tmpWav)) }()

	for i := 1; i <= MAXRETRY; i++ {
		attemptCtx, cancel := context.WithTimeout(ctx, speakTimeout)

		client, err := neuralvoices.New(attemptCtx, opts...)
		if err != nil && voice != "" && errors.Is(err, neuralvoices.ErrVoiceNotFound) {
			log.Printf("voice %q is not available on server, using default: %s\n", voice, err.Error())
			client, err = neuralvoices.New(attemptCtx, baseOpts...)
		}
		if err != nil {
			cancel()
			log.Printf("Speak init error: %s\n", err.Error())
			continue
		}

		err = client.Speak(text, tmpWav)
		if err == nil {
			err = convertAudio(attemptCtx, format, tmpWav, writeMedia)
		}
		cancel()
		if err != nil {
			log.Printf("Speak error: %s\n", err.Error())
			LogError(os.Remove(writeMedia))
			continue
		}
		if isValidAudio(format, writeMedia) {
			return true
		}
		LogError(os.Remove(writeMedia))
	}
	log.Println("couldn't voice the text")
	return false
}
