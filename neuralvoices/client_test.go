package neuralvoices

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeServer struct {
	mu          sync.Mutex
	voices      []string
	voiceCalls  int
	lastSSML    string
	lastCT      string
	audio       []byte
	synthStatus int
	synthErr    string
}

func newFakeServer(t *testing.T, voices []string) (*fakeServer, *httptest.Server) {
	t.Helper()
	f := &fakeServer{
		voices: voices,
		audio:  []byte("RIFF\x24\x00\x00\x00WAVEfmt "),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/voices-list", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		f.mu.Lock()
		f.voiceCalls++
		voices := append([]string(nil), f.voices...)
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		items := make([]map[string]string, 0, len(voices))
		for _, v := range voices {
			items = append(items, map[string]string{"name": v})
		}
		_ = json.NewEncoder(w).Encode(items)
	})
	mux.HandleFunc("/synthesize", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		body, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.lastSSML = string(body)
		f.lastCT = r.Header.Get("Content-Type")
		status := f.synthStatus
		errMsg := f.synthErr
		audio := append([]byte(nil), f.audio...)
		f.mu.Unlock()
		if status != 0 && status != http.StatusOK {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": errMsg})
			return
		}
		w.Header().Set("Content-Type", "audio/wav")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(audio)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return f, srv
}

func testVoices() []string {
	return []string{"ru-RU-DariyaNeural", "ru-RU-DmitryNeural", "ru-RU-SvetlanaNeural"}
}

func TestNewDefaultsNoServer(t *testing.T) {
	// Без голоса конструктор не обращается к сети и принимает значения по умолчанию.
	c, err := New(context.Background(), WithBaseURL("http://127.0.0.1:1"))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if c.voice != defaultVoice || c.pitch != defaultPitch || c.volume != defaultVolume || c.rate != defaultRate {
		t.Fatalf("неожиданные значения по умолчанию: %+v", c)
	}
}

func TestValidation(t *testing.T) {
	_, srv := newFakeServer(t, testVoices())

	tests := []struct {
		name    string
		opt     Option
		wantErr error
	}{
		{"pitch too low", WithPitch(-101), ErrInvalidPitch},
		{"pitch too high", WithPitch(101), ErrInvalidPitch},
		{"pitch NaN", WithPitch(math.NaN()), ErrInvalidPitch},
		{"pitch +Inf", WithPitch(math.Inf(1)), ErrInvalidPitch},
		{"volume negative", WithVolume(-0.01), ErrInvalidVolume},
		{"volume > 1", WithVolume(1.01), ErrInvalidVolume},
		{"volume NaN", WithVolume(math.NaN()), ErrInvalidVolume},
		{"rate zero", WithRate(0), ErrInvalidRate},
		{"rate negative", WithRate(-1), ErrInvalidRate},
		{"rate too high", WithRate(10.1), ErrInvalidRate},
		{"rate NaN", WithRate(math.NaN()), ErrInvalidRate},
		{"voice empty", WithVoice("  "), ErrInvalidVoice},
		{"voice with markup", WithVoice("ru-RU-<bad>"), ErrInvalidVoice},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := New(context.Background(), WithBaseURL(srv.URL), tc.opt)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("получили ошибку %v, ждали %v", err, tc.wantErr)
			}
		})
	}
}

func TestValidationBoundariesAndValidOptions(t *testing.T) {
	f, srv := newFakeServer(t, testVoices())

	_, err := New(context.Background(), WithBaseURL(srv.URL),
		WithVoice("ru-RU-DariyaNeural"),
		WithPitch(-100), WithVolume(0), WithRate(0.1),
	)
	if err != nil {
		t.Fatalf("граничные значения должны приниматься: %v", err)
	}
	c, err := New(context.Background(), WithBaseURL(srv.URL),
		WithVoice("ru-RU-DmitryNeural"),
		WithPitch(100), WithVolume(1), WithRate(10),
	)
	if err != nil {
		t.Fatalf("граничные значения должны приниматься: %v", err)
	}
	if c.voice != "ru-RU-DmitryNeural" {
		t.Fatalf("voice = %q", c.voice)
	}
	// Проверка голоса в New уже заполнила кеш этого клиента.
	if _, err := c.VoicesList(); err != nil {
		t.Fatalf("VoicesList: %v", err)
	}
	if f.voiceCalls != 2 {
		// Два клиента — два независимых кеша, по одному запросу на конструктор.
		t.Fatalf("ждали по одному запросу на клиента (2), было %d", f.voiceCalls)
	}
}

func TestVoiceNotFound(t *testing.T) {
	_, srv := newFakeServer(t, testVoices())
	_, err := New(context.Background(), WithBaseURL(srv.URL), WithVoice("ru-RU-UnknownNeural"))
	if !errors.Is(err, ErrVoiceNotFound) {
		t.Fatalf("ждали ErrVoiceNotFound, получили %v", err)
	}
	if !errors.Is(err, VoiceNotFound) {
		t.Fatalf("псевдоним VoiceNotFound должен совпадать")
	}
	// Регистр в имени голоса важен: сервер отдаёт точные имена.
	_, err = New(context.Background(), WithBaseURL(srv.URL), WithVoice("ru-ru-dariyaneural"))
	if !errors.Is(err, ErrVoiceNotFound) {
		t.Fatalf("ждали ErrVoiceNotFound для неверного регистра, получили %v", err)
	}
}

func TestVoicesListCacheConcurrency(t *testing.T) {
	f, srv := newFakeServer(t, testVoices())
	c, err := New(context.Background(), WithBaseURL(srv.URL))
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	const workers = 50
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	start := make(chan struct{})
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			voices, err := c.VoicesList()
			if err != nil {
				errs <- err
				return
			}
			if len(voices) != 3 {
				errs <- errors.New("неверное число голосов")
			}
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}

	f.mu.Lock()
	calls := f.voiceCalls
	f.mu.Unlock()
	if calls != 1 {
		t.Fatalf("при параллельном промахе кеша ждали 1 запрос, было %d", calls)
	}

	// Возвращённый срез — копия, его изменение не портит кеш.
	voices, err := c.VoicesList()
	if err != nil {
		t.Fatal(err)
	}
	voices[0] = "hacked"
	again, err := c.VoicesList()
	if err != nil {
		t.Fatal(err)
	}
	if again[0] != "ru-RU-DariyaNeural" {
		t.Fatalf("кеш испорчен: %v", again)
	}

	// После истечения TTL список запрашивается заново.
	c.mu.Lock()
	c.voicesExpiry = time.Now().Add(-time.Second)
	c.mu.Unlock()
	if _, err := c.VoicesList(); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	calls = f.voiceCalls
	f.mu.Unlock()
	if calls != 2 {
		t.Fatalf("после истечения кеша ждали 2 запроса, было %d", calls)
	}
}

func TestFindVoice(t *testing.T) {
	_, srv := newFakeServer(t, testVoices())
	c, err := New(context.Background(), WithBaseURL(srv.URL))
	if err != nil {
		t.Fatal(err)
	}

	matches, err := c.FindVoice("dariya")
	if err != nil {
		t.Fatalf("FindVoice: %v", err)
	}
	if len(matches) != 1 || matches[0] != "ru-RU-DariyaNeural" {
		t.Fatalf("одно совпадение должно возвращаться срезом: %v", matches)
	}

	matches, err = c.FindVoice("DMITRY")
	if err != nil {
		t.Fatalf("FindVoice без учёта регистра: %v", err)
	}
	if len(matches) != 1 || matches[0] != "ru-RU-DmitryNeural" {
		t.Fatalf("неожиданный результат: %v", matches)
	}

	matches, err = c.FindVoice("ru-ru-")
	if err != nil {
		t.Fatalf("FindVoice: %v", err)
	}
	if len(matches) != 3 {
		t.Fatalf("ждали 3 совпадения, получили %v", matches)
	}

	if _, err := c.FindVoice("nobody"); !errors.Is(err, ErrVoiceNotFound) {
		t.Fatalf("ждали ErrVoiceNotFound, получили %v", err)
	}
	if _, err := c.FindVoice(""); !errors.Is(err, ErrInvalidVoice) {
		t.Fatalf("пустая подстрока должна отклоняться, получили %v", err)
	}
}

func TestSpeak(t *testing.T) {
	f, srv := newFakeServer(t, testVoices())
	c, err := New(context.Background(), WithBaseURL(srv.URL),
		WithVoice("ru-RU-DariyaNeural"),
		WithPitch(20),
		WithVolume(0.5),
		WithRate(1.5),
	)
	if err != nil {
		t.Fatal(err)
	}

	out := filepath.Join(t.TempDir(), "speech.wav")
	text := `Привет, <мир> & "друзья"!`
	if err := c.Speak(text, out); err != nil {
		t.Fatalf("Speak: %v", err)
	}

	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(f.audio) {
		t.Fatalf("файл содержит %q, ждали %q", got, f.audio)
	}

	f.mu.Lock()
	ssml, ct := f.lastSSML, f.lastCT
	f.mu.Unlock()
	if ct != "text/ssml" {
		t.Fatalf("Content-Type = %q", ct)
	}
	for _, want := range []string{
		"<voice name='ru-RU-DariyaNeural'>",
		"pitch='+20%'",
		"rate='+50%'",
		"volume='50'",
		"xml:lang='ru-RU'",
		"&lt;мир&gt; &amp; &#34;друзья&#34;",
	} {
		if !strings.Contains(ssml, want) {
			t.Errorf("в SSML нет %q: %s", want, ssml)
		}
	}
}

func TestSpeakDefaultVoiceAndValidation(t *testing.T) {
	f, srv := newFakeServer(t, testVoices())
	c, err := New(context.Background(), WithBaseURL(srv.URL), WithVolume(0), WithRate(0.5))
	if err != nil {
		t.Fatal(err)
	}

	out := filepath.Join(t.TempDir(), "a.wav")
	if err := c.Speak("Привет", out); err != nil {
		t.Fatalf("Speak: %v", err)
	}
	f.mu.Lock()
	ssml := f.lastSSML
	f.mu.Unlock()
	if strings.Contains(ssml, "<voice") {
		t.Fatalf("без голоса элемент <voice> не нужен: %s", ssml)
	}
	if !strings.Contains(ssml, "volume='0'") || !strings.Contains(ssml, "rate='-50%'") {
		t.Fatalf("неверные prosody-атрибуты: %s", ssml)
	}

	if err := c.Speak("   ", out); !errors.Is(err, ErrEmptyText) {
		t.Fatalf("пустой текст: %v", err)
	}
	if err := c.Speak("Привет", ""); !errors.Is(err, ErrEmptyFilename) {
		t.Fatalf("пустое имя файла: %v", err)
	}
}

func TestSpeakServerError(t *testing.T) {
	f, srv := newFakeServer(t, testVoices())
	f.synthStatus = http.StatusBadRequest
	f.synthErr = "unknown voice"
	c, err := New(context.Background(), WithBaseURL(srv.URL))
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "bad.wav")
	err = c.Speak("Привет", out)
	if err == nil || !strings.Contains(err.Error(), "unknown voice") {
		t.Fatalf("ждали ошибку сервера, получили %v", err)
	}
	if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
		t.Fatalf("файл не должен создаваться при ошибке")
	}
}

// TestLiveServer гоняет клиент против настоящего сервера на 127.0.0.1:8571.
// Запуск: NEURALVOICES_LIVE=1 go test -run TestLiveServer -v
func TestLiveServer(t *testing.T) {
	if os.Getenv("NEURALVOICES_LIVE") != "1" {
		t.Skip("живой тест: включи NEURALVOICES_LIVE=1")
	}
	ctx := context.Background()
	c, err := New(ctx)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	voices, err := c.VoicesList()
	if err != nil {
		t.Fatalf("VoicesList: %v", err)
	}
	t.Logf("голоса: %v", voices)
	if len(voices) == 0 {
		t.Fatal("сервер вернул пустой список голосов")
	}

	needle := strings.ToLower(voices[0][len("ru-RU-"):])
	found, err := c.FindVoice(needle)
	if err != nil {
		t.Fatalf("FindVoice(%q): %v", needle, err)
	}
	if len(found) == 0 || found[0] != voices[0] {
		t.Fatalf("FindVoice(%q) = %v, ждали %q", needle, found, voices[0])
	}
	if _, err := c.FindVoice("no-such-voice-xyz"); !errors.Is(err, ErrVoiceNotFound) {
		t.Fatalf("ждали ErrVoiceNotFound, получили %v", err)
	}

	_, err = New(ctx, WithVoice("ru-RU-UnknownNeural"))
	if !errors.Is(err, ErrVoiceNotFound) {
		t.Fatalf("New с неизвестным голосом: %v", err)
	}
	for _, bad := range []Option{WithPitch(999), WithVolume(2), WithRate(0)} {
		if _, err := New(ctx, bad); err == nil {
			t.Fatal("некорректная опция должна отклоняться")
		}
	}

	vc, err := New(ctx,
		WithVoice(voices[0]),
		WithPitch(10),
		WithVolume(0.8),
		WithRate(1.1),
	)
	if err != nil {
		t.Fatalf("New с опциями: %v", err)
	}
	out := filepath.Join(t.TempDir(), "live.wav")
	text := "Привет! Это живая проверка клиента NeuralVoicesLocal."
	if err := vc.Speak(text, out); err != nil {
		t.Fatalf("Speak: %v", err)
	}
	wav, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("WAV: %d байт", len(wav))
	if len(wav) < 44 || string(wav[:4]) != "RIFF" || string(wav[8:12]) != "WAVE" {
		t.Fatalf("ответ не похож на WAV: % x", wav[:min(len(wav), 16)])
	}
	// Один и тот же текст с разными настройками должен давать разный звук,
	// а не ошибку.
	vc2, err := New(ctx, WithVoice(voices[0]), WithPitch(-10), WithVolume(0.4), WithRate(0.9))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	out2 := filepath.Join(t.TempDir(), "live2.wav")
	if err := vc2.Speak(text, out2); err != nil {
		t.Fatalf("Speak (вторые настройки): %v", err)
	}
}
