package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"gorm.io/gorm"
)

type User struct {
	ChatID       int64     `gorm:"primaryKey;not null;unique"`
	CreatedAt    time.Time // Время создания записи (заполняется автоматически)
	UpdatedAt    time.Time // Время последнего обновления записи (заполняется автоматически)
	Lang         string    `gorm:"size:3;default:ru"`
	VoiceName    string    `gorm:"size:64"`
	VoiceFormat  string    `gorm:"size:4;default:ogg"`
	VoiceRate    int       `gorm:"default:0"`
	VoicePitch   int       `gorm:"default:0"`
	State        string    `gorm:"size:64;default:"`
	BookDelivery string    `gorm:"size:8;default:zip"` // zip или files
	BookSplitMax int       `gorm:"default:29000"`      // максимум символов в части книги
	Books        []Book    `gorm:"foreignKey:UserID"`
}

type Book struct {
	ID                uint       `gorm:"primaryKey"`
	UserID            int64      // Внешний ключ
	CreatedAt         time.Time  // Время создания записи (заполняется автоматически)
	UpdatedAt         time.Time  // Время последнего обновления записи (заполняется автоматически)
	Filename          string     `gorm:"size:256;not null;unique"`
	ConvertedFilename string     `gorm:"size:256;unique"`
	VoiceName         string     `gorm:"size:64"`
	VoiceRate         int        `gorm:"default:0"`
	VoicePitch        int        `gorm:"default:0"`
	BookParts         []BookPart `gorm:"foreignKey:BookID"`
}

type BookPart struct {
	ID            uint      `gorm:"primaryKey"`
	CreatedAt     time.Time // Время создания записи (заполняется автоматически)
	UpdatedAt     time.Time // Время последнего обновления записи (заполняется автоматически)
	Chapter       uint
	Text          string `gorm:"size:60000"`
	BookID        uint   // Внешний ключ
	AudioFilename string `gorm:"size:256"` // Имя mp3-файла с озвучкой части
}

// helpers

func checkFile(filename string) error {
	fi, er := os.Stat(filename)
	if os.IsNotExist(er) {
		return fmt.Errorf("the file %q dus not exists", filename)
	}
	if er != nil {
		return er
	}
	if fi.IsDir() {
		return fmt.Errorf("%q - is a directory", filename)
	}
	return nil
}

// hooks:

func (book *Book) BeforeCreate(tx *gorm.DB) (err error) {
	if book.VoiceRate < -100 || book.VoiceRate > 100 || book.VoicePitch < -100 || book.VoicePitch > 100 {
		return fmt.Errorf("voice rate and voice pitch must be value between from -100 to +100")
	}
	var result error
	result = checkFile(book.Filename)
	if result != nil {
		return result
	}
	if book.ConvertedFilename != "" {
		result = checkFile(book.ConvertedFilename)
		if result != nil {
			return result
		}
	}
	return result
}

func (book *Book) BeforeDelete(tx *gorm.DB) (err error) {
	if err := os.Remove(book.Filename); err != nil && !os.IsNotExist(err) {
		return err
	}
	if book.ConvertedFilename != "" {
		if err := os.Remove(book.ConvertedFilename); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func (user *User) BeforeCreate(tx *gorm.DB) (err error) {
	if user.ChatID == 0 {
		return fmt.Errorf("ChatID is required")
	}
	if user.VoiceRate < -100 || user.VoiceRate > 100 || user.VoicePitch < -100 || user.VoicePitch > 100 {
		return fmt.Errorf("voice rate and voice pitch must be value between from -100 to +100")
	}
	return nil
}

// ctx getters

func DB(ctx context.Context) *gorm.DB {
	db, _ := ctx.Value(ctxDbKey{}).(*gorm.DB)
	if db == nil {
		panic("unknown var db type in ctx")
	}
	return db
}

func USER(ctx context.Context) *User {
	v := ctx.Value(ctxUserKey{})
	switch x := v.(type) {
	case *User:
		return x
	default:
		fmt.Println("unknown var user type in ctx", x)
		panic("unknown var user type in ctx")
	}
}

// normalizeVoiceFormat приводит формат голосовых к одному из wav/mp3/ogg;
// неизвестное или пустое значение заменяется на ogg по умолчанию.
func normalizeVoiceFormat(format string) string {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "wav", "mp3", "ogg":
		return strings.ToLower(strings.TrimSpace(format))
	default:
		return "ogg"
	}
}

func userVoiceFormat(u *User) string {
	if u == nil {
		return "ogg"
	}
	return normalizeVoiceFormat(u.VoiceFormat)
}

const (
	defaultBookDelivery = "zip"
	defaultBookSplitMax = 29000
	minBookSplitMax     = 1000
)

// bookSplitPresets — варианты размера части книги (символов), предлагаемые в настройках.
var bookSplitPresets = []int{5000, 10000, 15000, 20000, 29000}

// normalizeBookDelivery приводит способ отправки книг к zip или files;
// неизвестное или пустое значение заменяется на zip по умолчанию.
func normalizeBookDelivery(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "files":
		return "files"
	default:
		return defaultBookDelivery
	}
}

func userBookDelivery(u *User) string {
	if u == nil {
		return defaultBookDelivery
	}
	return normalizeBookDelivery(u.BookDelivery)
}

// normalizeBookSplitMax ограничивает размер части книги допустимым диапазоном.
func normalizeBookSplitMax(v int) int {
	if v < minBookSplitMax || v > defaultBookSplitMax {
		return defaultBookSplitMax
	}
	return v
}

func userBookSplitMax(u *User) int {
	if u == nil {
		return defaultBookSplitMax
	}
	return normalizeBookSplitMax(u.BookSplitMax)
}
