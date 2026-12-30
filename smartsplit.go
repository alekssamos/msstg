// режет текст на куски заданной длины.
package main

import "unicode"

// SmartSplit разбивает текст на куски длиной от minchar до maxchar символов
// (символ = руна Unicode).
//
// Правила:
//   - граница по возможности ставится по пробельному символу или переводу
//     строки; сам пробел/перевод строки может остаться в конце текущего куска
//     или уйти в начало следующего — выбирается вариант, дающий более длинный
//     кусок в пределах maxchar;
//   - знаки препинания никогда не начинают следующий кусок: если граница
//     попала прямо перед ними, они забираются в текущий кусок (он может
//     превысить maxchar на длину этой серии знаков препинания);
//   - если в допустимом промежутке пробелов нет, кусок режется по maxchar;
//   - последний кусок может быть короче minchar;
//   - при minchar > maxchar значение minchar приравнивается к maxchar;
//   - при maxchar <= 0 текст возвращается одним куском;
//   - пустая строка даёт пустой результат.
func SmartSplit(text string, minchar int, maxchar int) []string {
	if text == "" {
		return nil
	}
	if maxchar <= 0 {
		return []string{text}
	}
	if minchar < 0 {
		minchar = 0
	}
	if minchar > maxchar {
		minchar = maxchar
	}

	minLen := minchar
	if minLen < 1 {
		minLen = 1
	}

	runes := []rune(text)
	n := len(runes)
	chunks := make([]string, 0, n/maxchar+1)
	pos := 0

	for pos < n {
		if n-pos <= maxchar {
			chunks = append(chunks, string(runes[pos:]))
			break
		}

		maxCut := pos + maxchar
		minCut := pos + minLen

		cut := -1
		// Ищем самую правую границу по пробельному символу в допустимом
		// диапазоне длин. Граница может быть перед пробелом (пробел уходит
		// в следующий кусок) или сразу после него (пробел остаётся в текущем).
		for c := maxCut; c >= minCut; c-- {
			if isWhitespace(runes[c]) || isWhitespace(runes[c-1]) {
				cut = c
				break
			}
		}

		if cut == -1 {
			cut = maxCut
		}

		// Знаки препинания не должны начинать следующий кусок.
		for cut < n && unicode.IsPunct(runes[cut]) {
			cut++
		}

		chunks = append(chunks, string(runes[pos:cut]))
		pos = cut
	}

	return chunks
}

func isWhitespace(r rune) bool {
	return unicode.IsSpace(r)
}
