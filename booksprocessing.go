package main

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/alekssamos/bookparser"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const (
	// bookSpeakWorkers — сколько частей книги озвучивается одновременно.
	bookSpeakWorkers = 3
	// bookAudioDir — каталог для озвученных частей книг.
	bookAudioDir = "audio"
	// bookArchiveDir — каталог для zip-архивов с озвученными книгами.
	bookArchiveDir = "zips"
	// MB и GB — размеры в байтах, в духе time.Minute/time.Second.
	MB = 1 << 20
	GB = 1 << 30
)

// bookArchiveMaxBytes — максимальный размер одного zip-архива.
// По умолчанию 45 * MB: обычный Telegram Bot API не принимает файлы больше 50 МБ.
// При запуске через локальный telegram-bot-api с Premium-аккаунтом лимит 4 ГБ —
// можно поставить, например, 2*GB или 4*GB.
var bookArchiveMaxBytes int64 = 45 * MB

// BooksQueue передаёт идентификаторы книг воркерам обработки.
var BooksQueue = make(chan uint)

// bookMessenger — часть Telegram-бота, нужная для отправки результата книги.
type bookMessenger interface {
	SendMessage(ctx context.Context, params *bot.SendMessageParams) (*models.Message, error)
	SendDocument(ctx context.Context, params *bot.SendDocumentParams) (*models.Message, error)
	SendAudio(ctx context.Context, params *bot.SendAudioParams) (*models.Message, error)
}

// BookWorker ждёт книги в очереди и завершает работу при отмене контекста.
func BookWorker(ctx context.Context, b bookMessenger) {
	for {
		select {
		case <-ctx.Done():
			return
		case bookID := <-BooksQueue:
			processBook(ctx, b, bookID)
		}
	}
}

type voiceResult struct {
	index    int
	filename string
}

func processBook(ctx context.Context, b bookMessenger, bookID uint) {
	var book Book
	if err := DB(ctx).First(&book, bookID).Error; err != nil {
		log.Printf("book %d: %v", bookID, err)
		return
	}
	var user User
	if err := DB(ctx).First(&user, book.UserID).Error; err != nil {
		log.Printf("book %d: load user %d: %v", bookID, book.UserID, err)
	}
	parsed, err := bookparser.Load(book.Filename)
	if err != nil {
		log.Printf("parse book %d: %v", bookID, err)
		if b != nil {
			_, err = b.SendMessage(ctx, &bot.SendMessageParams{
				ChatID: book.UserID,
				Text:   fmt.Sprintf("Не удалось открыть книгу %d: %v", bookID, err),
			})
			LogError(err)
		}
		return
	}
	defer func() { log.Printf("close book %d: %v", bookID, parsed.Close()) }()
	title := ""
	if info, err := parsed.GetInfo(); err == nil {
		title = strings.TrimSpace(info.Title)
	}
	chapters, err := parsed.Read(true)
	if err != nil {
		log.Printf("read book %d: %v", bookID, err)
		if b != nil {
			_, err = b.SendMessage(ctx, &bot.SendMessageParams{
				ChatID: book.UserID,
				Text:   fmt.Sprintf("Не удалось прочитать книгу %d: %v", bookID, err),
			})
			LogError(err)
		}
		return
	}
	maxChars := bookSplitMaxChars
	minChars := maxChars - 1000
	if minChars < 1 {
		minChars = 1
	}
	parts := make([]BookPart, 0)
	for chapter, text := range chapters {
		for _, chunk := range SmartSplit(text, minChars, maxChars) {
			parts = append(parts, BookPart{BookID: book.ID, Chapter: uint(chapter + 1), Text: chunk})
		}
	}
	if len(parts) == 0 {
		log.Printf("book %d has no text", bookID)
		if b != nil {
			_, err = b.SendMessage(ctx, &bot.SendMessageParams{
				ChatID: book.UserID,
				Text:   fmt.Sprintf("В книге %d не найден текст.", bookID),
			})
			LogError(err)
		}
		return
	}
	if err := os.MkdirAll(bookAudioDirFor(book.ID), 0755); err != nil {
		log.Printf("create audio dir: %v", err)
		return
	}
	if err := DB(ctx).Create(&parts).Error; err != nil {
		log.Printf("save book parts %d: %v", bookID, err)
		return
	}
	voiced := voiceBookParts(ctx, &book, parts)
	audioChapters := concatBookChapters(parts)
	fmt.Printf("Книга %d разобрана: %d частей, озвучено: %d, глав: %d\n", bookID, len(parts), voiced, len(audioChapters))
	if b != nil {
		deliverBook(ctx, b, &book, &user, title, parts, voiced, audioChapters)
	}
}

// bookAudioDirFor возвращает каталог с mp3 одного издания книги.
func bookAudioDirFor(bookID uint) string {
	return filepath.Join(bookAudioDir, fmt.Sprintf("%d", bookID))
}

// voiceBookParts озвучивает части книги в mp3 через Speak, не более
// bookSpeakWorkers одновременно. Имя файла каждой успешно озвученной части
// сохраняется в BookParts; возвращает число озвученных частей.
func voiceBookParts(ctx context.Context, book *Book, parts []BookPart) int {
	sem := make(chan struct{}, bookSpeakWorkers)
	results := make(chan voiceResult, len(parts))
	partNums := make([]int, len(parts))
	perChapter := make(map[uint]int)
	for i, p := range parts {
		perChapter[p.Chapter]++
		partNums[i] = perChapter[p.Chapter]
	}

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
			filename := filepath.Join(bookAudioDirFor(book.ID), fmt.Sprintf("%d_%d.mp3", part.Chapter, partNums[i]))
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

// bookChapter — склеенный mp3 одной главы книги.
type bookChapter struct {
	Chapter uint
	Path    string
	Size    int64
}

// concatBookChapters склеивает озвученные части каждой главы в один файл
// chapter<N>.mp3 через ffmpeg concat. Возвращает главы в порядке номеров.
func concatBookChapters(parts []BookPart) []bookChapter {
	byChapter := make(map[uint][]string)
	for _, p := range parts {
		if p.AudioFilename == "" {
			continue
		}
		byChapter[p.Chapter] = append(byChapter[p.Chapter], p.AudioFilename)
	}
	nums := make([]uint, 0, len(byChapter))
	for ch := range byChapter {
		nums = append(nums, ch)
	}
	sort.Slice(nums, func(i, j int) bool { return nums[i] < nums[j] })
	chapters := make([]bookChapter, 0, len(nums))
	for _, ch := range nums {
		path := Concat(byChapter[ch])
		if path == "" {
			log.Printf("chapter %d: concat failed", ch)
			continue
		}
		fi, err := os.Stat(path)
		if err != nil || fi.IsDir() {
			log.Printf("chapter %d: %s: %v", ch, path, err)
			continue
		}
		chapters = append(chapters, bookChapter{Chapter: ch, Path: path, Size: fi.Size()})
	}
	return chapters
}

// bookZipEntry — файл, который кладётся в zip-архив книги.
type bookZipEntry struct {
	name string
	path string
	size int64
}

// bookArchive — собранный zip-архив с озвученными главами книги.
type bookArchive struct {
	Path  string
	Files int
	Size  int64
}

// buildBookArchives упаковывает склеенные главы книги в zip-архивы не больше
// maxBytes каждый. В архивах главы лежат под именами chapter<N>.mp3.
// Возвращает список архивов.
func buildBookArchives(bookID uint, chapters []bookChapter, maxBytes int64) ([]bookArchive, error) {
	if err := os.MkdirAll(bookArchiveDir, 0755); err != nil {
		return nil, err
	}
	entries := make([]bookZipEntry, 0, len(chapters))
	for _, c := range chapters {
		fi, err := os.Stat(c.Path)
		if err != nil || fi.IsDir() {
			log.Printf("book %d chapter %d: audio file %q: %v", bookID, c.Chapter, c.Path, err)
			continue
		}
		entries = append(entries, bookZipEntry{
			name: filepath.Base(c.Path),
			path: c.Path,
			size: fi.Size(),
		})
	}
	if len(entries) == 0 {
		return nil, nil
	}

	var groups [][]bookZipEntry
	var current []bookZipEntry
	var currentSize int64
	for _, e := range entries {
		if len(current) > 0 && currentSize+e.size > maxBytes {
			groups = append(groups, current)
			current, currentSize = nil, 0
		}
		current = append(current, e)
		currentSize += e.size
	}
	if len(current) > 0 {
		groups = append(groups, current)
	}

	archives := make([]bookArchive, 0, len(groups))
	for i, group := range groups {
		name := fmt.Sprintf("book_%d.zip", bookID)
		if len(groups) > 1 {
			name = fmt.Sprintf("book_%d_%d.zip", bookID, i+1)
		}
		path := filepath.Join(bookArchiveDir, name)
		size, err := writeBookArchive(path, group)
		if err != nil {
			return archives, err
		}
		archives = append(archives, bookArchive{Path: path, Files: len(group), Size: size})
	}
	return archives, nil
}

// writeBookArchive записывает zip-архив без сжатия (mp3 уже сжат).
func writeBookArchive(path string, entries []bookZipEntry) (int64, error) {
	f, err := os.Create(path)
	if err != nil {
		return 0, err
	}
	fail := func(err error) (int64, error) {
		LogError(f.Close())
		LogError(os.Remove(path))
		return 0, err
	}
	zw := zip.NewWriter(f)
	now := time.Now()
	for _, e := range entries {
		src, err := os.Open(e.path)
		if err != nil {
			LogError(zw.Close())
			return fail(err)
		}
		hdr := &zip.FileHeader{Name: e.name, Method: zip.Store, Modified: now}
		w, err := zw.CreateHeader(hdr)
		if err == nil {
			_, err = io.Copy(w, src)
		}
		LogError(src.Close())
		if err != nil {
			LogError(zw.Close())
			return fail(err)
		}
	}
	if err := zw.Close(); err != nil {
		return fail(err)
	}
	if err := f.Close(); err != nil {
		LogError(os.Remove(path))
		return 0, err
	}
	fi, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	return fi.Size(), nil
}

// deliverBook отправляет пользователю готовую книгу: архивом (zip) или
// отдельными mp3-главами — в зависимости от настройки пользователя.
func deliverBook(ctx context.Context, b bookMessenger, book *Book, user *User, title string, parts []BookPart, voiced int, chapters []bookChapter) {
	chatID := book.UserID
	title = strings.TrimSpace(title)
	if title == "" {
		title = fmt.Sprintf("книга %d", book.ID)
	}
	if voiced == 0 {
		_, err := b.SendMessage(ctx, &bot.SendMessageParams{
			ChatID: chatID,
			Text:   fmt.Sprintf("Не удалось озвучить книгу «%s».", title),
		})
		LogError(err)
		return
	}
	if len(chapters) == 0 {
		_, err := b.SendMessage(ctx, &bot.SendMessageParams{
			ChatID: chatID,
			Text:   fmt.Sprintf("Не удалось склеить озвученные главы книги «%s».", title),
		})
		LogError(err)
		return
	}

	var text string
	switch userBookDelivery(user) {
	case "files":
		sent := sendBookChapters(ctx, b, chatID, title, chapters)
		text = fmt.Sprintf("Книга «%s» готова: озвучено %d из %d частей, глав: %d, отправлено файлов: %d.", title, voiced, len(parts), len(chapters), sent)
	default:
		archives, err := buildBookArchives(book.ID, chapters, bookArchiveMaxBytes)
		if err != nil {
			log.Printf("book %d: build archives: %v", book.ID, err)
			text = fmt.Sprintf("Книга «%s» озвучена, но собрать архив не удалось.", title)
			break
		}
		sent := sendBookArchives(ctx, b, chatID, title, archives)
		text = fmt.Sprintf("Книга «%s» готова: озвучено %d из %d частей, глав: %d, архивов: %d.", title, voiced, len(parts), len(chapters), sent)
	}
	_, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: chatID, Text: text})
	LogError(err)
}

// sendBookArchives отправляет zip-архивы документами и удаляет их с диска.
func sendBookArchives(ctx context.Context, b bookMessenger, chatID int64, title string, archives []bookArchive) int {
	sent := 0
	for i, a := range archives {
		f, err := os.Open(a.Path)
		if err != nil {
			log.Printf("open archive %s: %v", a.Path, err)
			LogError(os.Remove(a.Path))
			continue
		}
		caption := fmt.Sprintf("Книга «%s»", title)
		if len(archives) > 1 {
			caption = fmt.Sprintf("Книга «%s», архив %d из %d", title, i+1, len(archives))
		}
		_, err = b.SendDocument(ctx, &bot.SendDocumentParams{
			ChatID:   chatID,
			Document: &models.InputFileUpload{Filename: filepath.Base(a.Path), Data: f},
			Caption:  caption,
		})
		LogError(f.Close())
		LogError(os.Remove(a.Path))
		if err != nil {
			LogError(err)
			continue
		}
		sent++
	}
	return sent
}

// sendBookChapters отправляет склеенные главы книги отдельными mp3-файлами.
func sendBookChapters(ctx context.Context, b bookMessenger, chatID int64, title string, chapters []bookChapter) int {
	sent := 0
	for _, c := range chapters {
		f, err := os.Open(c.Path)
		if err != nil {
			log.Printf("open chapter %d: %v", c.Chapter, err)
			continue
		}
		duration, err := GetDuration(c.Path)
		LogError(err)
		_, err = b.SendAudio(ctx, &bot.SendAudioParams{
			ChatID:   chatID,
			Audio:    &models.InputFileUpload{Filename: filepath.Base(c.Path), Data: f},
			Duration: duration,
			Title:    fmt.Sprintf("%s — глава %d", title, c.Chapter),
		})
		LogError(f.Close())
		if err != nil {
			LogError(err)
			continue
		}
		sent++
	}
	return sent
}
