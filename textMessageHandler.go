package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

func bookFileMessageHandler(ctx context.Context, b *bot.Bot, update *models.Update) {
	doc := update.Message.Document
	if doc == nil {
		return
	}
	chatID := update.Message.Chat.ID
	filename := filepath.Base(strings.TrimSpace(doc.FileName))
	if filename == "." || filename == "" {
		filename = fmt.Sprintf("book_%s", doc.FileID)
	}
	ext := strings.ToLower(filepath.Ext(filename))
	switch ext {
	case ".txt", ".fb2", ".epub", ".html", ".htm", ".xhtml", ".docx", ".pptx", ".odt", ".md", ".markdown", ".rtf":
	default:
		_, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: chatID, Text: "Формат файла не поддерживается."})
		LogError(err)
		return
	}
	file, err := b.GetFile(ctx, &bot.GetFileParams{FileID: doc.FileID})
	if err != nil {
		LogError(err)
		return
	}
	if err := os.MkdirAll("books", 0755); err != nil {
		LogError(err)
		return
	}
	path := filepath.Join("books", fmt.Sprintf("%d_%d_%d%s", chatID, update.Message.ID, time.Now().UnixNano(), ext))
	resp, err := http.Get(b.FileDownloadLink(file))
	if err != nil {
		LogError(err)
		return
	}
	defer func() { LogError(resp.Body.Close()) }()
	if resp.StatusCode != http.StatusOK {
		LogError(fmt.Errorf("telegram file download: %s", resp.Status))
		return
	}
	out, err := os.Create(path)
	if err != nil {
		LogError(err)
		return
	}
	_, copyErr := io.Copy(out, resp.Body)
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil {
		LogError(copyErr)
		LogError(closeErr)
		_ = os.Remove(path)
		return
	}
	user := USER(ctx)
	book := Book{UserID: user.ChatID, Filename: path, VoiceName: user.VoiceName, VoiceRate: user.VoiceRate, VoicePitch: user.VoicePitch}
	if err := DB(ctx).Create(&book).Error; err != nil {
		LogError(err)
		_ = os.Remove(path)
		return
	}
	select {
	case BooksQueue <- book.ID:
	case <-ctx.Done():
		return
	}
	_, err = b.SendMessage(ctx, &bot.SendMessageParams{ChatID: chatID, Text: "Файл принят и находится в обработке"})
	LogError(err)
}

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
