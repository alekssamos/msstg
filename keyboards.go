package main

import (
	"context"
	"fmt"

	"github.com/go-telegram/bot/models"
)

var CallbackCancelButton []models.InlineKeyboardButton
var CallbackOKButton []models.InlineKeyboardButton

func init() {
	CallbackCancelButton = []models.InlineKeyboardButton{{Text: "Отмена", CallbackData: "btn_cancel"}}
	CallbackOKButton = []models.InlineKeyboardButton{{Text: "OK", CallbackData: "btn_ok"}}
}

/*
func BuildStartKeyboard() models.ReplyKeyboardMarkup {
	return models.ReplyKeyboardMarkup{Keyboard: [][]models.KeyboardButton{
		{
			{Text: "/settings"},
//			{Text: "два"},
//			{Text: "три"},
		},
//		{
//			{Text: "четыре"},
//			{Text: "пять"},
//			{Text: "шесть"},
//		},
	}}
}
*/

func BuildSettingsKeyboard(ctx context.Context) *models.InlineKeyboardMarkup {
	u := USER(ctx)
	vn := "по умолчанию"
	if u.VoiceName != "" {
		v, err := FindVoices(u.VoiceName)
		LogError(err)
		if err == nil && len(v) > 0 {
			vn = v[0].OnlyName()
		}
	}
	return &models.InlineKeyboardMarkup{
		InlineKeyboard: [][]models.InlineKeyboardButton{
			{
				{Text: fmt.Sprintf("Выбрать голос \t 🗣 %s", vn), CallbackData: "selectvoice"},
			}, {
				{Text: fmt.Sprintf("Формат голосовых \t 🎧 %s", userVoiceFormat(u)), CallbackData: "selectformat"},
			}, {
				{Text: fmt.Sprintf("Изменить скорость речи \t 🎯 %d", u.VoiceRate), CallbackData: "selectrate"},
			}, {
				{Text: fmt.Sprintf("Изменить высоту голоса \t 🎯 %d", u.VoicePitch), CallbackData: "selectpitch"},
			}, {
				{Text: fmt.Sprintf("Отправка книг \t 📦 %s", bookDeliveryLabel(userBookDelivery(u))), CallbackData: "selectbookdelivery"},
			}, {
				{Text: fmt.Sprintf("Размер части книги \t 📏 %d", userBookSplitMax(u)), CallbackData: "selectbooksplit"},
			},
			CallbackCancelButton,
		},
	}
}

type adjustmentType int

const (
	KeyboardRate adjustmentType = iota + 1
	KeyboardPitch
)

func BuildAdjustmentKeyboard(ctx context.Context, what adjustmentType) *models.InlineKeyboardMarkup {
	u := USER(ctx)
	v := 0
	btn := ""
	switch what {
	case KeyboardRate:
		v = u.VoiceRate
		btn = "rate"
	case KeyboardPitch:
		v = u.VoicePitch
		btn = "pitch"
	default:
		panic("unknown keyboard type")
	}
	return &models.InlineKeyboardMarkup{
		InlineKeyboard: [][]models.InlineKeyboardButton{
			{
				{Text: "➖ -10", CallbackData: fmt.Sprintf("%s:-10", btn)},
				{Text: fmt.Sprintf("🎯 %d", v), CallbackData: "currentvalue"},
				{Text: "➕ +10", CallbackData: fmt.Sprintf("%s:+10", btn)},
			},
			CallbackOKButton,
		},
	}
}

// BuildFormatKeyboard строит клавиатуру выбора формата голосовых (wav/mp3/ogg).
// Выбранный формат отмечен галочкой.
func BuildFormatKeyboard(ctx context.Context) *models.InlineKeyboardMarkup {
	current := userVoiceFormat(USER(ctx))
	var row []models.InlineKeyboardButton
	for _, f := range []string{"wav", "mp3", "ogg"} {
		label := f
		if f == current {
			label = "✅ " + f
		}
		row = append(row, models.InlineKeyboardButton{Text: label, CallbackData: "format_" + f})
	}
	return &models.InlineKeyboardMarkup{
		InlineKeyboard: [][]models.InlineKeyboardButton{
			row,
			CallbackOKButton,
		},
	}
}

func bookDeliveryLabel(v string) string {
	if normalizeBookDelivery(v) == "files" {
		return "файлы"
	}
	return "zip"
}

// BuildBookDeliveryKeyboard строит клавиатуру выбора способа отправки книг:
// архивом (zip) или отдельными mp3-файлами.
func BuildBookDeliveryKeyboard(ctx context.Context) *models.InlineKeyboardMarkup {
	current := userBookDelivery(USER(ctx))
	var row []models.InlineKeyboardButton
	for _, o := range []struct{ value, label string }{
		{"zip", "zip"},
		{"files", "файлы"},
	} {
		label := o.label
		if o.value == current {
			label = "✅ " + label
		}
		row = append(row, models.InlineKeyboardButton{Text: label, CallbackData: "bookdelivery_" + o.value})
	}
	return &models.InlineKeyboardMarkup{
		InlineKeyboard: [][]models.InlineKeyboardButton{
			row,
			CallbackOKButton,
		},
	}
}

// BuildBookSplitKeyboard строит клавиатуру выбора максимального размера
// части книги в символах; выбранный вариант отмечен галочкой.
func BuildBookSplitKeyboard(ctx context.Context) *models.InlineKeyboardMarkup {
	current := userBookSplitMax(USER(ctx))
	var rows [][]models.InlineKeyboardButton
	var row []models.InlineKeyboardButton
	for i, v := range bookSplitPresets {
		label := fmt.Sprintf("%d", v)
		if v == current {
			label = "✅ " + label
		}
		row = append(row, models.InlineKeyboardButton{Text: label, CallbackData: fmt.Sprintf("booksplit_%d", v)})
		if len(row) == 3 || i == len(bookSplitPresets)-1 {
			rows = append(rows, row)
			row = nil
		}
	}
	rows = append(rows, CallbackOKButton)
	return &models.InlineKeyboardMarkup{InlineKeyboard: rows}
}
