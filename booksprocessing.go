package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"

	"github.com/alekssamos/bookparser"
)

const (
	// bookSpeakWorkers — сколько частей книги озвучивается одновременно.
	bookSpeakWorkers = 3
	// bookAudioDir — каталог для озвученных частей книг.
	bookAudioDir = "audio"
)

// BooksQueue передаёт идентификаторы книг воркерам обработки.
var BooksQueue = make(chan uint)

// BookWorker ждёт книги в очереди и завершает работу при отмене контекста.
func BookWorker(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case bookID := <-BooksQueue:
			processBook(ctx, bookID)
		}
	}
}

type voiceResult struct {
	index    int
	filename string
}

func processBook(ctx context.Context, bookID uint) {
	var book Book
	if err := DB(ctx).First(&book, bookID).Error; err != nil {
		log.Printf("book %d: %v", bookID, err)
		return
	}
	parsed, err := bookparser.Load(book.Filename)
	if err != nil {
		log.Printf("parse book %d: %v", bookID, err)
		return
	}
	defer func() { log.Printf("close book %d: %v", bookID, parsed.Close()) }()
	chapters, err := parsed.Read(true)
	if err != nil {
		log.Printf("read book %d: %v", bookID, err)
		return
	}
	parts := make([]BookPart, 0)
	for chapter, text := range chapters {
		for _, chunk := range SmartSplit(text, 28000, 29000) {
			parts = append(parts, BookPart{BookID: book.ID, Chapter: uint(chapter + 1), Text: chunk})
		}
	}
	if len(parts) == 0 {
		log.Printf("book %d has no text", bookID)
		return
	}
	if err := os.MkdirAll(bookAudioDir, 0755); err != nil {
		log.Printf("create audio dir: %v", err)
		return
	}
	if err := DB(ctx).Create(&parts).Error; err != nil {
		log.Printf("save book parts %d: %v", bookID, err)
		return
	}
	voiced := voiceBookParts(ctx, &book, parts)
	fmt.Printf("Книга %d разобрана: %d частей, озвучено: %d\n", bookID, len(parts), voiced)
}

// voiceBookParts озвучивает части книги в mp3 через Speak, не более
// bookSpeakWorkers одновременно. Имя файла каждой успешно озвученной части
// сохраняется в BookParts; возвращает число озвученных частей.
func voiceBookParts(ctx context.Context, book *Book, parts []BookPart) int {
	sem := make(chan struct{}, bookSpeakWorkers)
	results := make(chan voiceResult, len(parts))

	var wg sync.WaitGroup
	for i := range parts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()

			part := &parts[i]
			filename := filepath.Join(bookAudioDir, fmt.Sprintf("%d_%d.mp3", book.ID, part.ID))
			if !Speak(ctx, part.Text, book.VoiceName, filename, book.VoiceRate, book.VoicePitch, 0, "mp3") {
				log.Printf("book %d part %d: voice failed", book.ID, part.ID)
				return
			}
			results <- voiceResult{index: i, filename: filename}
		}(i)
	}
	go func() {
		wg.Wait()
		close(results)
	}()

	voiced := 0
	for r := range results {
		part := &parts[r.index]
		if err := DB(ctx).Model(part).Update("AudioFilename", r.filename).Error; err != nil {
			log.Printf("book %d part %d: save audio filename: %v", book.ID, part.ID, err)
			continue
		}
		part.AudioFilename = r.filename
		voiced++
	}
	return voiced
}
