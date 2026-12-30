package main

import (
	"context"
	"testing"
)

func TestNormalizeVoiceFormat(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", "ogg"},
		{"ogg", "ogg"},
		{"mp3", "mp3"},
		{"WAV", "wav"},
		{" ogg ", "ogg"},
		{"flac", "ogg"},
		{"unknown", "ogg"},
	}
	for _, tc := range cases {
		if got := normalizeVoiceFormat(tc.in); got != tc.want {
			t.Errorf("normalizeVoiceFormat(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestBuildFormatKeyboard(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxUserKey{}, &User{VoiceFormat: "mp3"})
	kb := BuildFormatKeyboard(ctx)
	if len(kb.InlineKeyboard) != 2 {
		t.Fatalf("ожидалось 2 ряда кнопок, got %d", len(kb.InlineKeyboard))
	}
	row := kb.InlineKeyboard[0]
	if len(row) != 3 {
		t.Fatalf("ожидалось 3 формата, got %d", len(row))
	}
	want := map[string]string{
		"format_wav": "wav",
		"format_mp3": "✅ mp3",
		"format_ogg": "ogg",
	}
	for _, btn := range row {
		if btn.Text != want[btn.CallbackData] {
			t.Errorf("%s: text %q, want %q", btn.CallbackData, btn.Text, want[btn.CallbackData])
		}
	}

	// по умолчанию (пустой формат) отмечен ogg
	ctx2 := context.WithValue(context.Background(), ctxUserKey{}, &User{})
	kb2 := BuildFormatKeyboard(ctx2)
	for _, btn := range kb2.InlineKeyboard[0] {
		if btn.CallbackData == "format_ogg" && btn.Text != "✅ ogg" {
			t.Errorf("по умолчанию должен быть отмечен ogg, got %q", btn.Text)
		}
	}
}
