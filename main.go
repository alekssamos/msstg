package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"

	"github.com/glebarez/sqlite"
	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"github.com/joho/godotenv"
	"gorm.io/gorm"
)

type ctxDbKey struct{}
type ctxUserKey struct{}

func init() {
	if fi, err := os.Stat(".env"); err == nil && !fi.IsDir() {
		Must(godotenv.Load())
	}
}

// validateBotToken проверяет, что токен похож на токен Telegram-бота
// (<id>:<secret>). Иначе Telegram отвечает на getMe «Not Found», что
// непонятно выглядит в логе.
func validateBotToken(token string) error {
	if token == "" {
		return fmt.Errorf("BOT_TOKEN не задан: добавьте BOT_TOKEN=... в .env или экспортируйте переменную окружения")
	}
	if !strings.Contains(token, ":") {
		return fmt.Errorf("BOT_TOKEN имеет неверный формат: ожидается <id>:<secret> от @BotFather (в значении нет двоеточия)")
	}
	return nil
}

func main() {
	// context
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

	// db
	db, err := gorm.Open(sqlite.Open("dbmsstg.db"), &gorm.Config{})
	if err != nil {
		log.Println("failed to connect database " + err.Error())
		return
	}

	// Migrate the schema
	err = db.AutoMigrate(&User{}, &Book{}, &BookPart{})
	if err != nil {
		log.Println("failed to Migrate database " + err.Error())
		return
	}
	ctx = context.WithValue(ctx, ctxDbKey{}, db.WithContext(ctx))
	// telegram
	opts := []bot.Option{
		bot.WithDefaultHandler(handler),
		bot.WithCallbackQueryDataHandler("selectvoice", bot.MatchTypePrefix, selectVoiceCallbackHandler),
		bot.WithCallbackQueryDataHandler("selectrate", bot.MatchTypePrefix, selectRateCallbackHandler),
		bot.WithCallbackQueryDataHandler("selectpitch", bot.MatchTypePrefix, selectPitchCallbackHandler),
		bot.WithCallbackQueryDataHandler("selectformat", bot.MatchTypePrefix, selectFormatCallbackHandler),
		bot.WithCallbackQueryDataHandler("format_", bot.MatchTypePrefix, selectedFormatCallbackHandler),
		bot.WithCallbackQueryDataHandler("selectbookdelivery", bot.MatchTypePrefix, selectBookDeliveryCallbackHandler),
		bot.WithCallbackQueryDataHandler("bookdelivery_", bot.MatchTypePrefix, selectedBookDeliveryCallbackHandler),
		bot.WithCallbackQueryDataHandler("selectbooksplit", bot.MatchTypePrefix, selectBookSplitCallbackHandler),
		bot.WithCallbackQueryDataHandler("booksplit_", bot.MatchTypePrefix, selectedBookSplitCallbackHandler),
		bot.WithCallbackQueryDataHandler("voice_", bot.MatchTypePrefix, selectedVoiceCallbackHandler),
		bot.WithCallbackQueryDataHandler("rate:", bot.MatchTypePrefix, selectedRatePitchCallbackHandler),
		bot.WithCallbackQueryDataHandler("pitch:", bot.MatchTypePrefix, selectedRatePitchCallbackHandler),
		bot.WithCallbackQueryDataHandler("currentvalue", bot.MatchTypePrefix, dummyCallbackHandler),
		bot.WithCallbackQueryDataHandler("btn_cancel", bot.MatchTypePrefix, cancelCallbackHandler),
		bot.WithCallbackQueryDataHandler("btn_ok", bot.MatchTypePrefix, okCallbackHandler),
		bot.WithMiddlewares(dbUser),
	}

	token := strings.TrimSpace(os.Getenv("BOT_TOKEN"))
	if err := validateBotToken(token); err != nil {
		cwd, _ := os.Getwd()
		_, envErr := os.Stat(".env")
		log.Printf("%s (cwd: %s, .env найден: %v)\n", err.Error(), cwd, envErr == nil)
		return
	}

	b, err := bot.New(token, opts...)
	if err != nil {
		log.Println(err.Error())
		return
	}
	go BookWorker(ctx, b)

	fmt.Println("Starting bot...")
	_, err = b.SetMyCommands(ctx, &bot.SetMyCommandsParams{Commands: []models.BotCommand{{Command: "settings", Description: "Открыть настройки бота"}}})
	LogError(err)
	b.Start(ctx)
}

func handler(ctx context.Context, b *bot.Bot, update *models.Update) {
	if update.Message == nil {
		return
	}
	text := update.Message.Text
	isCommand := true
	switch {
	case isOneOf(text, "/start", "/help", "/помощь"):
		commandStartHandler(ctx, b, update)
	case strings.HasPrefix(text, "/settings"):
		commandSettingsHandler(ctx, b, update)
	case isOneOf(text, "/selectvoice", "/voice", "/выбратьголос", "/голос"):
		commandFindVoiceHandler(ctx, b, update)
	default:
		isCommand = false
		if update.Message.Document != nil {
			bookFileMessageHandler(ctx, b, update)
		} else if len(text) > 0 {
			voiceMessageHandler(ctx, b, update)
		}
	}
	if isCommand {
		_, err := b.DeleteMessage(ctx, &bot.DeleteMessageParams{
			ChatID:    update.Message.Chat.ID,
			MessageID: update.Message.ID,
		})
		LogError(err)
	}
}
