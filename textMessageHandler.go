package main

import (
	"context"
	"fmt"
	"os"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

func voiceMessageHandler(ctx context.Context, b *bot.Bot, update *models.Update) {
	text := update.Message.Text
	user := USER(ctx)
	format := userVoiceFormat(user)
	writeMedia := fmt.Sprintf("%d_%d.%s", update.Message.Chat.ID, update.Message.ID, format)
	_, err := b.SendChatAction(ctx, &bot.SendChatActionParams{ChatID: update.Message.Chat.ID, Action: models.ChatActionRecordVoice})
	LogError(err)
	if !Speak(ctx, text, user.VoiceName, writeMedia, user.VoiceRate, user.VoicePitch, 0, format) {
		LogError(os.Remove(writeMedia))
		text = "Произошла ошибка."
		p := &bot.SendMessageParams{ChatID: update.Message.Chat.ID, Text: text}
		_, err = b.SendMessage(ctx, p)
		LogError(err)
		return
	}
	f, err := os.OpenFile(writeMedia, os.O_RDONLY, 0644)
	LogError(err)
	defer (func() {
		LogError(f.Close())
		LogError(os.Remove(writeMedia))
	})()
	duration, err := GetDuration(writeMedia)
	LogError(err)
	upload := &models.InputFileUpload{Filename: writeMedia, Data: f}
	action := models.ChatActionUploadDocument
	if format == "ogg" {
		action = models.ChatActionUploadVoice
	}
	_, err = b.SendChatAction(ctx, &bot.SendChatActionParams{ChatID: update.Message.Chat.ID, Action: action})
	LogError(err)
	switch format {
	case "ogg":
		_, err = b.SendVoice(ctx, &bot.SendVoiceParams{ChatID: update.Message.Chat.ID, Duration: duration, Voice: upload})
	case "wav":
		_, err = b.SendDocument(ctx, &bot.SendDocumentParams{ChatID: update.Message.Chat.ID, Document: upload})
	default:
		_, err = b.SendAudio(ctx, &bot.SendAudioParams{ChatID: update.Message.Chat.ID, Duration: duration, Audio: upload})
	}
	LogError(err)
}
