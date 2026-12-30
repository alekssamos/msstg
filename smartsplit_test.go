package main

import (
	"strings"
	"testing"
	"unicode"
)

func TestSmartSplitTable(t *testing.T) {
	tests := []struct {
		name    string
		text    string
		minchar int
		maxchar int
		want    []string
	}{
		{
			name:    "empty",
			text:    "",
			minchar: 4,
			maxchar: 7,
			want:    nil,
		},
		{
			name:    "short text fits",
			text:    "short",
			minchar: 4,
			maxchar: 7,
			want:    []string{"short"},
		},
		{
			name:    "user example",
			text:    "очень длинный текст",
			minchar: 4,
			maxchar: 7,
			want:    []string{"очень ", "длинный", " текст"},
		},
		{
			name:    "exact fit",
			text:    "одно",
			minchar: 4,
			maxchar: 7,
			want:    []string{"одно"},
		},
		{
			name:    "no spaces hard cut",
			text:    "abcdefghijkl",
			minchar: 4,
			maxchar: 5,
			want:    []string{"abcde", "fghij", "kl"},
		},
		{
			name:    "exact multiple without spaces",
			text:    "abcdef",
			minchar: 3,
			maxchar: 3,
			want:    []string{"abc", "def"},
		},
		{
			name:    "punctuation stays with previous chunk",
			text:    "abcdefg, hij",
			minchar: 4,
			maxchar: 7,
			want:    []string{"abcdefg,", " hij"},
		},
		{
			name:    "multiple punctuation at boundary",
			text:    "abcdefg?!... hij",
			minchar: 4,
			maxchar: 7,
			want:    []string{"abcdefg?!...", " hij"},
		},
		{
			name:    "whitespace before punctuation keeps original order",
			text:    "abcdef ,hij",
			minchar: 4,
			maxchar: 6,
			want:    []string{"abcdef", " ,hij"},
		},
		{
			name:    "space goes to next when chunk is full",
			text:    "abcdefg hij",
			minchar: 4,
			maxchar: 7,
			want:    []string{"abcdefg", " hij"},
		},
		{
			name:    "space stays previous when it helps keep word",
			text:    "abcdef ghijkl",
			minchar: 4,
			maxchar: 7,
			want:    []string{"abcdef ", "ghijkl"},
		},
		{
			name:    "newline stays previous",
			text:    "строка\nвторая",
			minchar: 4,
			maxchar: 7,
			want:    []string{"строка\n", "вторая"},
		},
		{
			name:    "newline goes to next chunk",
			text:    "абвгд\nеж",
			minchar: 4,
			maxchar: 5,
			want:    []string{"абвгд", "\nеж"},
		},
		{
			name:    "few spaces in a row",
			text:    "абв   гдеж",
			minchar: 4,
			maxchar: 7,
			want:    []string{"абв   ", "гдеж"},
		},
		{
			name:    "tab boundary",
			text:    "абв\tгдеж",
			minchar: 4,
			maxchar: 5,
			want:    []string{"абв\t", "гдеж"},
		},
		{
			name:    "leading spaces",
			text:    "   abcdefgh",
			minchar: 4,
			maxchar: 7,
			want:    []string{"   abcd", "efgh"},
		},
		{
			name:    "only spaces",
			text:    "       ",
			minchar: 3,
			maxchar: 4,
			want:    []string{"    ", "   "},
		},
		{
			name:    "cyrillic runes not bytes",
			text:    "привет",
			minchar: 4,
			maxchar: 5,
			want:    []string{"приве", "т"},
		},
		{
			name:    "emoji runes",
			text:    "😀😁😂😃😄😅",
			minchar: 2,
			maxchar: 3,
			want:    []string{"😀😁😂", "😃😄😅"},
		},
		{
			name:    "minchar greater than maxchar is clamped",
			text:    "abcdefgh",
			minchar: 10,
			maxchar: 4,
			want:    []string{"abcd", "efgh"},
		},
		{
			name:    "non-positive maxchar disables splitting",
			text:    "abcdef",
			minchar: 2,
			maxchar: 0,
			want:    []string{"abcdef"},
		},
		{
			name:    "negative maxchar disables splitting",
			text:    "abcdef",
			minchar: 2,
			maxchar: -5,
			want:    []string{"abcdef"},
		},
		{
			name:    "zero minchar still makes non-empty chunks",
			text:    "abcdef",
			minchar: 0,
			maxchar: 3,
			want:    []string{"abc", "def"},
		},
		{
			name:    "negative minchar treated as zero",
			text:    "abcdefg",
			minchar: -3,
			maxchar: 4,
			want:    []string{"abcd", "efg"},
		},
		{
			name:    "punctuation at original start is preserved",
			text:    "!!!abcdefgh",
			minchar: 3,
			maxchar: 5,
			want:    []string{"!!!ab", "cdefg", "h"},
		},
		{
			name:    "punctuation overflow at very end",
			text:    "abcdefg...",
			minchar: 4,
			maxchar: 7,
			want:    []string{"abcdefg..."},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := SmartSplit(tc.text, tc.minchar, tc.maxchar)
			if len(got) != len(tc.want) {
				t.Fatalf("SmartSplit(%q, %d, %d) = %q, want %q",
					tc.text, tc.minchar, tc.maxchar, got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("SmartSplit(%q, %d, %d)[%d] = %q, want %q (full: %q)",
						tc.text, tc.minchar, tc.maxchar, i, got[i], tc.want[i], got)
				}
			}
		})
	}
}

func TestSmartSplitCombinatorialInvariants(t *testing.T) {
	texts := []string{
		"",
		"о",
		"одно",
		"очень длинный текст для проверки разбиения",
		"короткий",
		"слово, ещё слово! И \"цитата\" (в скобках) — тире.",
		"abcdefghijklmnopqrstuvwxyz",
		"строка1\nстрока2\n\nстрока3",
		"   много   пробелов   подряд   ",
		"привет,мир!как:дела?",
		"😀😀 😁😁😁 \n 😂😂😂😂😂",
		"abcdefg?!... hij",
		"a b c d e f g h i j k l m n o p",
		"конец...\n\nНачало",
	}

	for _, text := range texts {
		for minchar := 0; minchar <= 8; minchar++ {
			for maxchar := 1; maxchar <= 10; maxchar++ {
				got := SmartSplit(text, minchar, maxchar)
				verifyInvariants(t, text, minchar, maxchar, got)
			}
		}
	}
}

func TestSmartSplitPropertiesFixed(t *testing.T) {
	cases := []struct {
		text    string
		minchar int
		maxchar int
	}{
		{"очень длинный текст", 4, 7},
		{"abcdefg, hij", 4, 7},
		{"abcdefg?!... hij", 4, 7},
		{"строка1\nстрока2\n\nстрока3", 3, 8},
		{"привет,мир!как:дела?", 2, 6},
		{"😀😀😁😁😁\n😂😂😂😂😂", 1, 4},
		{"", 4, 7},
		{"abcdef", 5, 2},
		{"abcdef", 0, 3},
		{"abcdef", 1, 0},
	}

	for _, tc := range cases {
		got := SmartSplit(tc.text, tc.minchar, tc.maxchar)
		verifyInvariants(t, tc.text, tc.minchar, tc.maxchar, got)
	}
}

func FuzzSmartSplit(f *testing.F) {
	seeds := []struct {
		text    string
		minchar int
		maxchar int
	}{
		{"очень длинный текст", 4, 7},
		{"abcdefg, hij", 4, 7},
		{"строка1\nстрока2", 3, 8},
		{"   ", 1, 3},
		{"привет,мир!", 2, 5},
		{"😀😁😂😃😄", 1, 3},
		{"", 1, 3},
	}
	for _, s := range seeds {
		f.Add(s.text, s.minchar, s.maxchar)
	}

	f.Fuzz(func(t *testing.T, text string, minchar int, maxchar int) {
		// Ограничиваем аргументы, чтобы фаззер не уходил в огромные строки.
		if len(text) > 200 || minchar < -5 || minchar > 30 || maxchar < -5 || maxchar > 30 {
			t.Skip()
		}
		got := SmartSplit(text, minchar, maxchar)
		verifyInvariants(t, text, minchar, maxchar, got)
	})
}

func verifyInvariants(t *testing.T, text string, minchar, maxchar int, chunks []string) {
	t.Helper()

	if text == "" {
		if len(chunks) != 0 {
			t.Fatalf("SmartSplit(%q, %d, %d): пустой текст дал %q", text, minchar, maxchar, chunks)
		}
		return
	}

	if maxchar <= 0 {
		if len(chunks) != 1 || chunks[0] != text {
			t.Fatalf("SmartSplit(%q, %d, %d) = %q, want one unchanged chunk", text, minchar, maxchar, chunks)
		}
		return
	}

	if strings.Join(chunks, "") != text {
		t.Fatalf("SmartSplit(%q, %d, %d) = %q: текст не сохраняется при склейке", text, minchar, maxchar, chunks)
	}

	if len(chunks) == 0 {
		t.Fatalf("SmartSplit(%q, %d, %d) вернул пустой результат", text, minchar, maxchar)
	}

	effectiveMin := minchar
	if effectiveMin < 1 {
		effectiveMin = 1
	}
	if effectiveMin > maxchar {
		effectiveMin = maxchar
	}

	for i, chunk := range chunks {
		runes := []rune(chunk)
		if len(runes) == 0 {
			t.Fatalf("SmartSplit(%q, %d, %d): пустой кусок на позиции %d", text, minchar, maxchar, i)
		}

		// Знаки препинания не начинают кусок, кроме первого (там начало
		// исходного текста).
		if i > 0 && unicode.IsPunct(runes[0]) {
			t.Fatalf("SmartSplit(%q, %d, %d): кусок %d начинается со знака препинания: %q",
				text, minchar, maxchar, i, chunk)
		}

		// Любой кусок, кроме последнего, должен быть не короче minchar.
		if i < len(chunks)-1 && len(runes) < effectiveMin {
			t.Fatalf("SmartSplit(%q, %d, %d): кусок %d короче minchar: %d < %d (%q)",
				text, minchar, maxchar, i, len(runes), effectiveMin, chunk)
		}

		// Превышать maxchar можно только хвостом из знаков препинания.
		if len(runes) > maxchar {
			for _, r := range runes[maxchar:] {
				if !unicode.IsPunct(r) {
					t.Fatalf("SmartSplit(%q, %d, %d): кусок %d длиннее maxchar не из-за пунктуации: %d > %d (%q)",
						text, minchar, maxchar, i, len(runes), maxchar, chunk)
				}
			}
		}
	}
}
