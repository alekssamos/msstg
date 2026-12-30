package main

import (
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func TestRateToMultiplier(t *testing.T) {
	cases := []struct {
		in   int
		want float64
	}{
		{0, 1},
		{100, 2},
		{-50, 0.5},
		{-100, 0.1},
		{200, 3},
		{-200, 0.1},
	}
	for _, c := range cases {
		if got := rateToMultiplier(c.in); got != c.want {
			t.Errorf("rateToMultiplier(%d) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestVolumeToFraction(t *testing.T) {
	cases := []struct {
		in   int
		want float64
	}{
		{0, 1},
		{-10, 1},
		{100, 1},
		{50, 0.5},
		{200, 1},
	}
	for _, c := range cases {
		if got := volumeToFraction(c.in); got != c.want {
			t.Errorf("volumeToFraction(%d) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestClampPercent(t *testing.T) {
	if got := clampPercent(-150); got != -100 {
		t.Errorf("clampPercent(-150) = %v", got)
	}
	if got := clampPercent(250); got != 100 {
		t.Errorf("clampPercent(250) = %v", got)
	}
	if got := clampPercent(30); got != 30 {
		t.Errorf("clampPercent(30) = %v", got)
	}
}

func TestVoiceFromShortName(t *testing.T) {
	v := voiceFromShortName("ru-RU-DariyaNeural")
	if v.ShortName != "ru-RU-DariyaNeural" || v.Locale != "ru-RU" {
		t.Fatalf("unexpected voice: %+v", v)
	}
	if v.OnlyName() != "Dariya" {
		t.Errorf("OnlyName() = %q", v.OnlyName())
	}
	if v.Country() != "Russia" {
		t.Errorf("Country() = %q", v.Country())
	}
	if got := v.FriendlyName; got != "Microsoft Dariya Online (Natural) - Russia (ru-RU)" {
		t.Errorf("FriendlyName = %q", got)
	}

	unknown := voiceFromShortName("xx-YY-TestNeural")
	if unknown.OnlyName() != "Test" || unknown.Country() != "xx-YY" {
		t.Errorf("unexpected fallback voice: %+v", unknown)
	}
}

func TestMp3DetectionAndDuration(t *testing.T) {
	dir := t.TempDir()

	// ID3v2.4 заголовок с пустым тегом (10 байт) + 6000 байт аудио:
	// при 48000 бит/с это 1 секунда.
	file := filepath.Join(dir, "id3.mp3")
	header := []byte{'I', 'D', '3', 4, 0, 0, 0, 0, 0, 0}
	header = append(header, make([]byte, 6000)...)
	data := header
	if err := os.WriteFile(file, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if !IsMp3(file) {
		t.Fatal("IsMp3 должен принять файл с ID3")
	}
	dur, err := GetDuration(file)
	if err != nil {
		t.Fatal(err)
	}
	if dur != 1 {
		t.Errorf("GetDuration = %d, want 1", dur)
	}

	frame := filepath.Join(dir, "frame.mp3")
	if err := os.WriteFile(frame, []byte{0xFF, 0xFB, 0x50, 0x00}, 0o644); err != nil {
		t.Fatal(err)
	}
	if !IsMp3(frame) {
		t.Fatal("IsMp3 должен принять MPEG-фрейм")
	}

	wav := filepath.Join(dir, "wav.wav")
	if err := os.WriteFile(wav, []byte("RIFFxxxxWAVE"), 0o644); err != nil {
		t.Fatal(err)
	}
	if IsMp3(wav) {
		t.Fatal("IsMp3 не должен принять WAV")
	}
	if !IsWav(wav) {
		t.Fatal("IsWav должен принять WAV")
	}
	if IsOgg(wav) {
		t.Fatal("IsOgg не должен принять WAV")
	}
	// WAV: 48000 байт/с, 6000 байт данных = 0.125 с → 0 целых секунд,
	// поэтому берём 96000 байт = 2 секунды.
	wavData := make([]byte, 44+96000)
	copy(wavData[0:4], "RIFF")
	wavData[4] = 36 // размер не важен для парсера
	copy(wavData[8:12], "WAVE")
	copy(wavData[12:16], "fmt ")
	wavData[16] = 16
	wavData[20] = 1
	wavData[22] = 1
	binary.LittleEndian.PutUint32(wavData[24:28], 24000)
	binary.LittleEndian.PutUint32(wavData[28:32], 48000)
	wavData[32] = 2
	wavData[34] = 16
	copy(wavData[36:40], "data")
	binary.LittleEndian.PutUint32(wavData[40:44], 96000)
	wavFile := filepath.Join(dir, "dur.wav")
	if err := os.WriteFile(wavFile, wavData, 0o644); err != nil {
		t.Fatal(err)
	}
	if !IsWav(wavFile) || IsMp3(wavFile) || IsOgg(wavFile) {
		t.Fatal("неверное определение WAV")
	}
	dur, err = GetDuration(wavFile)
	if err != nil || dur != 2 {
		t.Errorf("GetDuration(wav) = %d, %v, want 2", dur, err)
	}

	// OGG Opus: первая страница с OpusHead (pre-skip 312), последняя с
	// granule 48000*2+312 → 2 секунды.
	ogg := filepath.Join(dir, "dur.ogg")
	page1 := makeOggPage([]byte("OpusHead\x01\x02\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00"), 0)
	page2 := makeOggPage(nil, 48000*2+312)
	if err := os.WriteFile(ogg, append(page1, page2...), 0o644); err != nil {
		t.Fatal(err)
	}
	if !IsOgg(ogg) || IsWav(ogg) || IsMp3(ogg) {
		t.Fatal("IsOgg должен принять OGG")
	}
	dur, err = GetDuration(ogg)
	if err != nil || dur != 2 {
		t.Errorf("GetDuration(ogg) = %d, %v, want 2", dur, err)
	}
}

// makeOggPage собирает минимальную Ogg-страницу с одной lacing-записью.
func makeOggPage(body []byte, granule uint64) []byte {
	page := make([]byte, 27)
	copy(page[0:4], "OggS")
	binary.LittleEndian.PutUint64(page[6:14], granule)
	page[26] = 1
	page = append(page, byte(len(body)))
	return append(page, body...)
}

func TestSpeakLive(t *testing.T) {
	if os.Getenv("NEURALVOICES_LIVE") != "1" {
		t.Skip("живой тест: нужен запущенный сервер NeuralVoicesLocal")
	}
	ctx := context.Background()
	out := filepath.Join(t.TempDir(), "live.mp3")
	if !Speak(ctx, "Привет! Это проверка синтеза из msstg.", "ru-RU-DariyaNeural", out, 10, 0, 0, "mp3") {
		t.Fatal("Speak вернул false")
	}
	if !IsMp3(out) {
		t.Fatal("результат не распознан как mp3")
	}
	dur, err := GetDuration(out)
	if err != nil || dur <= 0 {
		t.Fatalf("GetDuration: %d, %v", dur, err)
	}

	// Голос, которого нет на сервере (старое значение по умолчанию),
	// должен откатиться на голос сервера, а не ломать озвучку.
	out2 := filepath.Join(t.TempDir(), "fallback.mp3")
	if !Speak(ctx, "Проверка запасного голоса.", "ru-RU-SvetlanaNeural", out2, 0, 0, 0, "mp3") {
		t.Fatal("Speak с неизвестным голосом вернул false")
	}

	for _, tc := range []struct {
		format string
		check  func(string) bool
	}{
		{"wav", IsWav},
		{"mp3", IsMp3},
		{"ogg", IsOgg},
	} {
		outFmt := filepath.Join(t.TempDir(), "live."+tc.format)
		if !Speak(ctx, "Проверка формата: это достаточно длинная фраза, чтобы звучала больше секунды.", "ru-RU-DmitryNeural", outFmt, 0, 0, 0, tc.format) {
			t.Fatalf("Speak(%s) вернул false", tc.format)
		}
		if !tc.check(outFmt) {
			t.Fatalf("файл %s не распознан как %s", outFmt, tc.format)
		}
		d, err := GetDuration(outFmt)
		if err != nil || d <= 0 {
			t.Fatalf("GetDuration(%s) = %d, %v", tc.format, d, err)
		}
	}
	if Speak(ctx, "Текст.", "", filepath.Join(t.TempDir(), "x.mp3"), 0, 0, 0, "flac") {
		t.Fatal("Speak с неподдерживаемым форматом должен вернуть false")
	}
}

func TestValidateBotToken(t *testing.T) {
	if err := validateBotToken(""); err == nil {
		t.Error("пустой токен должен отклоняться")
	}
	if err := validateBotToken("123456:ABC-def"); err != nil {
		t.Errorf("валидный токен отклонён: %v", err)
	}
	if err := validateBotToken("ABC"); err == nil {
		t.Error("токен без двоеточия должен отклоняться")
	}
}
