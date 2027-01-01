package main

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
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

	processBook(ctx, nil, book.ID)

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
	chapterFile := filepath.Join(bookAudioDirFor(book.ID), "chapter1.mp3")
	if !IsMp3(chapterFile) {
		t.Fatalf("нет склеенной главы %s", chapterFile)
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

// fakeMessenger записывает отправленные сообщения и файлы вместо Telegram.
type fakeMessenger struct {
	messages []string
	docs     []string
	audios   []string
}

func (f *fakeMessenger) SendMessage(_ context.Context, p *bot.SendMessageParams) (*models.Message, error) {
	f.messages = append(f.messages, p.Text)
	return &models.Message{}, nil
}

func (f *fakeMessenger) SendDocument(_ context.Context, p *bot.SendDocumentParams) (*models.Message, error) {
	up, ok := p.Document.(*models.InputFileUpload)
	if !ok {
		return nil, fmt.Errorf("document is not an upload")
	}
	if _, err := io.ReadAll(up.Data); err != nil {
		return nil, err
	}
	f.docs = append(f.docs, up.Filename)
	return &models.Message{}, nil
}

func (f *fakeMessenger) SendAudio(_ context.Context, p *bot.SendAudioParams) (*models.Message, error) {
	up, ok := p.Audio.(*models.InputFileUpload)
	if !ok {
		return nil, fmt.Errorf("audio is not an upload")
	}
	if _, err := io.ReadAll(up.Data); err != nil {
		return nil, err
	}
	f.audios = append(f.audios, up.Filename)
	return &models.Message{}, nil
}

func testZipNames(t *testing.T, path string) []string {
	t.Helper()
	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatalf("open zip %s: %v", path, err)
	}
	defer func() { LogError(zr.Close()) }()
	names := make([]string, 0, len(zr.File))
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	return names
}

func TestBuildBookArchives(t *testing.T) {
	oldWd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(oldWd) }()

	makeAudio := func(name string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, make([]byte, 100), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	chapters := []bookChapter{
		{Chapter: 1, Path: makeAudio("chapter1.mp3")},
		{Chapter: 2, Path: makeAudio("chapter2.mp3")},
		{Chapter: 3, Path: makeAudio("chapter3.mp3")},
		{Chapter: 4, Path: makeAudio("chapter4.mp3")},
		{Chapter: 5, Path: makeAudio("chapter5.mp3")},
		{Chapter: 6, Path: filepath.Join(dir, "missing.mp3")}, // файла нет — пропускается
	}

	archives, err := buildBookArchives(7, chapters, 250)
	if err != nil {
		t.Fatal(err)
	}
	if len(archives) != 3 {
		t.Fatalf("archives = %d, want 3", len(archives))
	}
	wantNames := [][]string{
		{"chapter1.mp3", "chapter2.mp3"},
		{"chapter3.mp3", "chapter4.mp3"},
		{"chapter5.mp3"},
	}
	for i, a := range archives {
		if want := filepath.Join(bookArchiveDir, fmt.Sprintf("book_7_%d.zip", i+1)); a.Path != want {
			t.Errorf("archive %d path = %q, want %q", i, a.Path, want)
		}
		got := testZipNames(t, a.Path)
		if strings.Join(got, ",") != strings.Join(wantNames[i], ",") {
			t.Errorf("archive %d names = %v, want %v", i, got, wantNames[i])
		}
	}

	// Всё помещается в один архив — имя book_<id>.zip.
	single, err := buildBookArchives(7, chapters[:2], 1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(single) != 1 || single[0].Path != filepath.Join(bookArchiveDir, "book_7.zip") {
		t.Fatalf("single archive = %+v", single)
	}
}

func TestDeliverBook(t *testing.T) {
	oldWd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(oldWd) }()

	bookDir := bookAudioDirFor(5)
	if err := os.MkdirAll(bookDir, 0755); err != nil {
		t.Fatal(err)
	}
	// Валидный для GetDuration mp3: ID3-заголовок + 6000 байт (1 секунда).
	makeMp3 := func(name string) string {
		p := filepath.Join(bookDir, name)
		data := append([]byte{'I', 'D', '3', 4, 0, 0, 0, 0, 0, 0}, make([]byte, 6000)...)
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	parts := []BookPart{
		{ID: 1, Chapter: 1, AudioFilename: makeMp3("1_1.mp3")},
		{ID: 2, Chapter: 1, AudioFilename: makeMp3("1_2.mp3")},
		{ID: 3, Chapter: 2, AudioFilename: makeMp3("2_1.mp3")},
	}
	chapters := []bookChapter{
		{Chapter: 1, Path: makeMp3("chapter1.mp3")},
		{Chapter: 2, Path: makeMp3("chapter2.mp3")},
	}
	book := &Book{ID: 5, UserID: 42}

	// Режим zip: один документ-архив, после отправки архив удалён с диска.
	fm := &fakeMessenger{}
	deliverBook(context.Background(), fm, book, &User{BookDelivery: "zip"}, "Тестовая книга", parts, 3, chapters)
	if len(fm.docs) != 1 || fm.docs[0] != "book_5.zip" {
		t.Fatalf("zip docs = %v", fm.docs)
	}
	if len(fm.audios) != 0 {
		t.Fatalf("zip audios = %v", fm.audios)
	}
	if len(fm.messages) != 1 || !strings.Contains(fm.messages[0], "архивов: 1") || !strings.Contains(fm.messages[0], "озвучено 3 из 3") || !strings.Contains(fm.messages[0], "глав: 2") {
		t.Fatalf("zip messages = %v", fm.messages)
	}
	if entries, err := os.ReadDir(bookArchiveDir); err != nil || len(entries) != 0 {
		t.Fatalf("archives не удалены: %v, %v", entries, err)
	}

	// Режим files: две аудио-главы, без документов.
	fm = &fakeMessenger{}
	deliverBook(context.Background(), fm, book, &User{BookDelivery: "files"}, "Тестовая книга", parts, 3, chapters)
	if len(fm.audios) != 2 || len(fm.docs) != 0 {
		t.Fatalf("files audios = %v, docs = %v", fm.audios, fm.docs)
	}
	if fm.audios[0] != "chapter1.mp3" || fm.audios[1] != "chapter2.mp3" {
		t.Fatalf("files audios = %v", fm.audios)
	}
	if len(fm.messages) != 1 || !strings.Contains(fm.messages[0], "отправлено файлов: 2") {
		t.Fatalf("files messages = %v", fm.messages)
	}

	// Ни одной озвученной части — сообщение об ошибке.
	fm = &fakeMessenger{}
	deliverBook(context.Background(), fm, book, &User{}, "Тестовая книга", nil, 0, nil)
	if len(fm.messages) != 1 || !strings.Contains(fm.messages[0], "Не удалось озвучить") {
		t.Fatalf("fail messages = %v", fm.messages)
	}
	if len(fm.docs) != 0 || len(fm.audios) != 0 {
		t.Fatalf("fail sent files: docs=%v audios=%v", fm.docs, fm.audios)
	}

	// Части озвучены, но склеить главы не удалось.
	fm = &fakeMessenger{}
	deliverBook(context.Background(), fm, book, &User{}, "Тестовая книга", parts, 3, nil)
	if len(fm.messages) != 1 || !strings.Contains(fm.messages[0], "Не удалось склеить") {
		t.Fatalf("concat fail messages = %v", fm.messages)
	}
	if len(fm.docs) != 0 || len(fm.audios) != 0 {
		t.Fatalf("concat fail sent files: docs=%v audios=%v", fm.docs, fm.audios)
	}
}

func TestConcat(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg недоступен")
	}
	dir := t.TempDir()
	makeTone := func(name string) {
		cmd := exec.Command("ffmpeg", "-y", "-hide_banner", "-loglevel", "error",
			"-f", "lavfi", "-i", "sine=frequency=440:duration=1",
			"-ac", "1", "-ar", "24000", "-c:a", "libmp3lame", "-b:a", "48k",
			filepath.Join(dir, name))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("ffmpeg %s: %v: %s", name, err, out)
		}
	}
	makeTone("2_1.mp3")
	makeTone("2_2.mp3")
	out := Concat([]string{filepath.Join(dir, "2_1.mp3"), filepath.Join(dir, "2_2.mp3")})
	if want := filepath.Join(dir, "chapter2.mp3"); out != want {
		t.Fatalf("Concat = %q, want %q", out, want)
	}
	if !IsMp3(out) {
		t.Fatalf("%s не mp3", out)
	}
	if dur, err := GetDuration(out); err != nil || dur <= 0 {
		t.Fatalf("GetDuration = %d, %v", dur, err)
	}
	outStat, err := os.Stat(out)
	if err != nil {
		t.Fatal(err)
	}
	inStat, err := os.Stat(filepath.Join(dir, "2_1.mp3"))
	if err != nil {
		t.Fatal(err)
	}
	if outStat.Size() <= inStat.Size() {
		t.Fatalf("размер concat %d не больше одной части %d", outStat.Size(), inStat.Size())
	}
	list, err := os.ReadFile(filepath.Join(dir, "input.txt"))
	if err != nil {
		t.Fatal(err)
	}
	wantList := "file '2_1.mp3'\nfile '2_2.mp3'\n"
	if string(list) != wantList {
		t.Fatalf("input.txt = %q, want %q", list, wantList)
	}

	if got := Concat(nil); got != "" {
		t.Fatalf("Concat(nil) = %q, want empty", got)
	}
}
