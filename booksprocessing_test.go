package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestProcessBookLive(t *testing.T) {
	if os.Getenv("NEURALVOICES_LIVE") != "1" {
		t.Skip("живой тест: нужен запущенный сервер NeuralVoicesLocal")
	}
	ctx := context.Background()
	dir := t.TempDir()
	oldWd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(oldWd) }()

	db, err := gorm.Open(sqlite.Open(filepath.Join(dir, "test.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&User{}, &Book{}, &BookPart{}); err != nil {
		t.Fatal(err)
	}
	ctx = context.WithValue(ctx, ctxDbKey{}, db.WithContext(ctx))

	bookFile := filepath.Join(dir, "book.txt")
	if err := os.WriteFile(bookFile, []byte("Привет, это маленькая книга для проверки озвучки."), 0o644); err != nil {
		t.Fatal(err)
	}
	book := Book{UserID: 1, Filename: bookFile, VoiceName: "ru-RU-DariyaNeural"}
	if err := db.Create(&book).Error; err != nil {
		t.Fatal(err)
	}

	processBook(ctx, book.ID)

	var parts []BookPart
	if err := db.Find(&parts, "book_id = ?", book.ID).Error; err != nil {
		t.Fatal(err)
	}
	if len(parts) != 1 {
		t.Fatalf("parts = %d, want 1", len(parts))
	}
	if parts[0].AudioFilename == "" {
		t.Fatal("AudioFilename не заполнен")
	}
	if !IsMp3(parts[0].AudioFilename) {
		t.Fatalf("%s не mp3", parts[0].AudioFilename)
	}
	if dur, err := GetDuration(parts[0].AudioFilename); err != nil || dur <= 0 {
		t.Fatalf("GetDuration = %d, %v", dur, err)
	}

	// Несколько частей: проверяем параллельную озвучку и сохранение имён.
	parts2 := []BookPart{
		{BookID: book.ID, Chapter: 1, Text: "Первая часть."},
		{BookID: book.ID, Chapter: 1, Text: "Вторая часть."},
		{BookID: book.ID, Chapter: 2, Text: "Третья часть."},
		{BookID: book.ID, Chapter: 2, Text: "Четвёртая часть."},
	}
	if err := db.Create(&parts2).Error; err != nil {
		t.Fatal(err)
	}
	voiced := voiceBookParts(ctx, &book, parts2)
	if voiced != len(parts2) {
		t.Fatalf("voiced = %d, want %d", voiced, len(parts2))
	}
	var voicedParts []BookPart
	if err := db.Find(&voicedParts, "book_id = ? AND id > ?", book.ID, parts[0].ID).Error; err != nil {
		t.Fatal(err)
	}
	for _, p := range voicedParts {
		if p.AudioFilename == "" {
			t.Errorf("part %d: пустое AudioFilename", p.ID)
			continue
		}
		if !IsMp3(p.AudioFilename) {
			t.Errorf("part %d: %s не mp3", p.ID, p.AudioFilename)
		}
	}
}
