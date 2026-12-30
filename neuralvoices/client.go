// Простой Go-клиент для локального сервера neural-voices-http-api
// (GET /voices-list, POST /synthesize).
package neuralvoices

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultBaseURL = "http://127.0.0.1:8571"
	defaultTimeout = 150 * time.Second
	voiceCacheTTL  = 10 * time.Minute

	defaultVoice  = ""  // пусто — сервер сам выбирает голос по умолчанию
	defaultPitch  = 0.0 // проценты от октавы: -100..100
	defaultVolume = 1.0 // доля громкости: 0..1
	defaultRate   = 1.0 // множитель скорости: 0.1..10

	minPitch = -100.0
	maxPitch = 100.0
	minRate  = 0.1
	maxRate  = 10.0
)

var (
	ErrVoiceNotFound = errors.New("voice not found")
	// VoiceNotFound — псевдоним для удобства по тексту постановки.
	VoiceNotFound = ErrVoiceNotFound

	ErrInvalidVoice  = errors.New("invalid voice")
	ErrInvalidPitch  = errors.New("invalid pitch")
	ErrInvalidVolume = errors.New("invalid volume")
	ErrInvalidRate   = errors.New("invalid rate")
	ErrEmptyText     = errors.New("empty text")
	ErrEmptyFilename = errors.New("empty filename")
)

// Client — клиент Neural Voices HTTP API.
type Client struct {
	baseURL string
	http    *http.Client
	ctx     context.Context

	voice  string
	pitch  float64
	volume float64
	rate   float64

	mu           sync.Mutex
	voices       []string
	voicesExpiry time.Time
}

// Option настраивает параметры клиента при создании.
type Option func(*Client) error

// WithVoice задаёт голос. Существование голоса проверяется в New через
// VoicesList.
func WithVoice(name string) Option {
	return func(c *Client) error {
		name = strings.TrimSpace(name)
		if name == "" {
			return fmt.Errorf("%w: empty name", ErrInvalidVoice)
		}
		if strings.ContainsAny(name, "<>'\"&") {
			return fmt.Errorf("%w: %q", ErrInvalidVoice, name)
		}
		c.voice = name
		return nil
	}
}

// WithPitch задаёт высоту в процентах (-100..100). Сервер понимает
// проценты как процент от октавы и насыщается около ±50%.
func WithPitch(pitch float64) Option {
	return func(c *Client) error {
		if err := validatePitch(pitch); err != nil {
			return err
		}
		c.pitch = pitch
		return nil
	}
}

// WithVolume задаёт громкость долей 0..1 (1.0 — полная громкость).
func WithVolume(volume float64) Option {
	return func(c *Client) error {
		if err := validateVolume(volume); err != nil {
			return err
		}
		c.volume = volume
		return nil
	}
}

// WithRate задаёт скорость множителем (1.0 — обычная, 0.5 — вдвое медленнее,
// 1.5 — в полтора раза быстрее).
func WithRate(rate float64) Option {
	return func(c *Client) error {
		if err := validateRate(rate); err != nil {
			return err
		}
		c.rate = rate
		return nil
	}
}

// WithBaseURL меняет адрес сервера (для тестов и нестандартных установок).
func WithBaseURL(url string) Option {
	return func(c *Client) error {
		url = strings.TrimRight(strings.TrimSpace(url), "/")
		if url == "" {
			return errors.New("invalid base URL: empty")
		}
		c.baseURL = url
		return nil
	}
}

// WithHTTPClient подменяет HTTP-клиент.
func WithHTTPClient(hc *http.Client) Option {
	return func(c *Client) error {
		if hc == nil {
			return errors.New("invalid HTTP client: nil")
		}
		c.http = hc
		return nil
	}
}

// New создаёт клиент со значениями по умолчанию и применяет опции.
// Адрес по умолчанию можно переопределить переменной окружения
// NEURALVOICES_URL. Если задан голос, проверяется его наличие через
// VoicesList.
func New(ctx context.Context, opts ...Option) (*Client, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	base := defaultBaseURL
	if env := strings.TrimSpace(os.Getenv("NEURALVOICES_URL")); env != "" {
		base = env
	}
	c := &Client{
		baseURL: strings.TrimRight(base, "/"),
		http:    &http.Client{Timeout: defaultTimeout},
		ctx:     ctx,
		voice:   defaultVoice,
		pitch:   defaultPitch,
		volume:  defaultVolume,
		rate:    defaultRate,
	}
	for _, opt := range opts {
		if opt == nil {
			continue
		}
		if err := opt(c); err != nil {
			return nil, err
		}
	}
	if err := c.validate(); err != nil {
		return nil, err
	}
	return c, nil
}

func validatePitch(pitch float64) error {
	if math.IsNaN(pitch) || math.IsInf(pitch, 0) || pitch < minPitch || pitch > maxPitch {
		return fmt.Errorf("%w: %v (допустимо %g..%g)", ErrInvalidPitch, pitch, minPitch, maxPitch)
	}
	return nil
}

func validateVolume(volume float64) error {
	if math.IsNaN(volume) || math.IsInf(volume, 0) || volume < 0 || volume > 1 {
		return fmt.Errorf("%w: %v (допустимо 0..1)", ErrInvalidVolume, volume)
	}
	return nil
}

func validateRate(rate float64) error {
	if math.IsNaN(rate) || math.IsInf(rate, 0) || rate < minRate || rate > maxRate {
		return fmt.Errorf("%w: %v (допустимо %g..%g)", ErrInvalidRate, rate, minRate, maxRate)
	}
	return nil
}

func (c *Client) validate() error {
	if err := validatePitch(c.pitch); err != nil {
		return err
	}
	if err := validateVolume(c.volume); err != nil {
		return err
	}
	if err := validateRate(c.rate); err != nil {
		return err
	}
	if c.voice != "" {
		voices, err := c.VoicesList()
		if err != nil {
			return fmt.Errorf("check voice %q: %w", c.voice, err)
		}
		if !containsVoice(voices, c.voice) {
			return fmt.Errorf("%w: %q", ErrVoiceNotFound, c.voice)
		}
	}
	return nil
}

func containsVoice(voices []string, name string) bool {
	for _, v := range voices {
		if v == name {
			return true
		}
	}
	return false
}

// VoicesList возвращает список голосов сервера. Список кешируется в памяти
// на 10 минут; кеш не пишется на диск и обнуляется при перезапуске процесса.
// Mutex удерживается на время запроса, поэтому при одновременном промахе
// десятков горутин запрос к серверу уходит ровно один.
func (c *Client) VoicesList() ([]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.voices != nil && time.Now().Before(c.voicesExpiry) {
		return append([]string(nil), c.voices...), nil
	}

	voices, err := c.fetchVoices()
	if err != nil {
		return nil, err
	}
	c.voices = voices
	c.voicesExpiry = time.Now().Add(voiceCacheTTL)
	return append([]string(nil), voices...), nil
}

func (c *Client) fetchVoices() ([]string, error) {
	req, err := http.NewRequestWithContext(c.ctx, http.MethodGet, c.baseURL+"/voices-list", nil)
	if err != nil {
		return nil, fmt.Errorf("build voices-list request: %w", err)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("voices-list request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("read voices-list response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("voices-list: %s", describeHTTPError(resp.StatusCode, body))
	}

	var payload []struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("decode voices-list: %w", err)
	}
	voices := make([]string, 0, len(payload))
	for _, item := range payload {
		name := strings.TrimSpace(item.Name)
		if name != "" {
			voices = append(voices, name)
		}
	}
	return voices, nil
}

// FindVoice ищет голоса по подстроке без учёта регистра и возвращает все
// совпадения (даже если оно одно). Если совпадений нет — возвращает ошибку,
// оборачивающую ErrVoiceNotFound (VoiceNotFound).
func (c *Client) FindVoice(substr string) ([]string, error) {
	needle := strings.ToLower(strings.TrimSpace(substr))
	if needle == "" {
		return nil, fmt.Errorf("%w: empty substring", ErrInvalidVoice)
	}
	voices, err := c.VoicesList()
	if err != nil {
		return nil, err
	}
	matches := make([]string, 0, 1)
	for _, voice := range voices {
		if strings.Contains(strings.ToLower(voice), needle) {
			matches = append(matches, voice)
		}
	}
	if len(matches) == 0 {
		return nil, fmt.Errorf("%w: %q", ErrVoiceNotFound, substr)
	}
	return matches, nil
}

// Speak синтезирует text и записывает полученные аудиобайты в filename.
func (c *Client) Speak(text, filename string) error {
	if strings.TrimSpace(text) == "" {
		return fmt.Errorf("%w", ErrEmptyText)
	}
	if strings.TrimSpace(filename) == "" {
		return fmt.Errorf("%w", ErrEmptyFilename)
	}

	ssml := c.buildSSML(text)
	req, err := http.NewRequestWithContext(c.ctx, http.MethodPost, c.baseURL+"/synthesize", strings.NewReader(ssml))
	if err != nil {
		return fmt.Errorf("build synthesize request: %w", err)
	}
	req.Header.Set("Content-Type", "text/ssml")

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("synthesize request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	audio, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("read synthesize response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("synthesize: %s", describeHTTPError(resp.StatusCode, audio))
	}

	mediaType := strings.ToLower(strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0]))
	if mediaType != "" && !strings.HasPrefix(mediaType, "audio/") {
		return fmt.Errorf("synthesize: unexpected Content-Type %q", mediaType)
	}
	if len(audio) == 0 {
		return errors.New("synthesize: empty audio response")
	}
	if err := os.WriteFile(filename, audio, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", filename, err)
	}
	return nil
}

func (c *Client) buildSSML(text string) string {
	lang := "ru-RU"
	if c.voice != "" {
		if parts := strings.Split(c.voice, "-"); len(parts) >= 2 && parts[0] != "" && parts[1] != "" {
			lang = parts[0] + "-" + parts[1]
		}
	}

	var b strings.Builder
	b.WriteString("<speak version='1.0' xmlns='http://www.w3.org/2001/10/synthesis' xml:lang='")
	if err := xml.EscapeText(&b, []byte(lang)); err != nil {
		return ""
	}
	b.WriteString("'>")
	if c.voice != "" {
		b.WriteString("<voice name='")
		if err := xml.EscapeText(&b, []byte(c.voice)); err != nil {
			return ""
		}
		b.WriteString("'>")
	}
	b.WriteString("<prosody pitch='")
	b.WriteString(formatPitch(c.pitch))
	b.WriteString("' rate='")
	b.WriteString(formatRate(c.rate))
	b.WriteString("' volume='")
	b.WriteString(formatVolume(c.volume))
	b.WriteString("'>")
	if err := xml.EscapeText(&b, []byte(text)); err != nil {
		return ""
	}
	b.WriteString("</prosody>")
	if c.voice != "" {
		b.WriteString("</voice>")
	}
	b.WriteString("</speak>")
	return b.String()
}

func formatPitch(pitch float64) string {
	return fmt.Sprintf("%+d%%", int(math.Round(pitch)))
}

func formatRate(rate float64) string {
	return fmt.Sprintf("%+d%%", int(math.Round((rate-1)*100)))
}

func formatVolume(volume float64) string {
	pct := int(math.Round(volume * 100))
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	return strconv.Itoa(pct)
}

func describeHTTPError(status int, body []byte) string {
	var payload struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(body, &payload) == nil && strings.TrimSpace(payload.Error) != "" {
		return fmt.Sprintf("HTTP %d: %s", status, payload.Error)
	}
	msg := strings.TrimSpace(string(body))
	if len(msg) > 300 {
		msg = msg[:300] + "..."
	}
	if msg == "" {
		return fmt.Sprintf("HTTP %d", status)
	}
	return fmt.Sprintf("HTTP %d: %s", status, msg)
}
