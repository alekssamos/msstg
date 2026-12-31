package main

import (
	"context"
	"fmt"
	"log"

	"github.com/alekssamos/bookparser"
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
	if err := DB(ctx).Create(&parts).Error; err != nil {
		log.Printf("save book parts %d: %v", bookID, err)
		return
	}
	fmt.Printf("Книга %d разобрана: %d частей\n", bookID, len(parts))
}
