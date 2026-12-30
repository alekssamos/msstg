package main

import (
	"context"
	"fmt"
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
			fmt.Printf("Книга получена, идентификатор %d\n", bookID)
		}
	}
}
