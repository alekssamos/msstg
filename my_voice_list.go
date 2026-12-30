package main

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/alekssamos/msstg/neuralvoices"
)

type Voice struct {
	ShortName    string
	Locale       string
	FriendlyName string
}

// returns only voice name without locale and "Neural" word. E.G: Adri, Willem
func (v Voice) OnlyName() string {
	parts := strings.Split(v.ShortName, "-")
	if len(parts) >= 3 {
		name := strings.Join(parts[2:], "-")
		return strings.TrimSuffix(name, "Neural")
	}
	return strings.TrimSuffix(v.ShortName, "Neural")
}

func (v Voice) Country() string {
	parts := strings.SplitN(v.FriendlyName, " - ", 2)
	if len(parts) < 2 {
		return v.Locale
	}
	return strings.Split(parts[1], " ")[0]
}

var (
	voicesClientMu sync.Mutex
	voicesClient   *neuralvoices.Client
)

func getVoicesClient() (*neuralvoices.Client, error) {
	voicesClientMu.Lock()
	defer voicesClientMu.Unlock()
	if voicesClient != nil {
		return voicesClient, nil
	}
	c, err := neuralvoices.New(context.Background())
	if err != nil {
		return nil, err
	}
	voicesClient = c
	return c, nil
}

var localeCountries = map[string]string{
	"ru-RU": "Russia",
	"uk-UA": "Ukraine",
	"en-US": "United States",
	"en-GB": "United Kingdom",
	"de-DE": "Germany",
	"fr-FR": "France",
	"es-ES": "Spain",
	"it-IT": "Italy",
	"pt-BR": "Brazil",
	"pt-PT": "Portugal",
	"pl-PL": "Poland",
	"tr-TR": "Turkey",
	"kk-KZ": "Kazakhstan",
	"zh-CN": "China",
	"ja-JP": "Japan",
	"ko-KR": "South Korea",
	"nl-NL": "Netherlands",
	"sv-SE": "Sweden",
	"nb-NO": "Norway",
	"da-DK": "Denmark",
	"fi-FI": "Finland",
	"cs-CZ": "Czechia",
}

func voiceFromShortName(shortName string) Voice {
	parts := strings.Split(shortName, "-")
	locale := ""
	if len(parts) >= 3 {
		locale = parts[0] + "-" + parts[1]
	}
	v := Voice{ShortName: shortName, Locale: locale}
	country, ok := localeCountries[locale]
	if !ok {
		country = locale
	}
	if country == "" {
		v.FriendlyName = fmt.Sprintf("Microsoft %s Online (Natural)", v.OnlyName())
	} else {
		v.FriendlyName = fmt.Sprintf("Microsoft %s Online (Natural) - %s (%s)", v.OnlyName(), country, locale)
	}
	return v
}

// ListVoices возвращает список голосов, доступных на сервере NeuralVoicesLocal.
func ListVoices() ([]Voice, error) {
	c, err := getVoicesClient()
	if err != nil {
		LogError(err)
		return nil, err
	}
	names, err := c.VoicesList()
	LogError(err)
	if err != nil {
		return nil, err
	}
	voices := make([]Voice, 0, len(names))
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name != "" {
			voices = append(voices, voiceFromShortName(name))
		}
	}
	return voices, nil
}

func FindVoices(query string) ([]Voice, error) {
	voices, err := ListVoices()
	var foundVoices []Voice
	LogError(err)
	if err != nil {
		return foundVoices, err
	}
	for _, v := range voices {
		if strings.Contains(strings.ToLower(fmt.Sprintf("%s %s", v.ShortName, v.FriendlyName)), strings.ToLower(query)) {
			foundVoices = append(foundVoices, v)
		}
	}
	if len(foundVoices) > 0 {
		return foundVoices, nil
	}
	return foundVoices, fmt.Errorf("the query %q yielded no results", query)
}

func AllLocales() []string {
	sLocales := " "
	voices, _ := ListVoices()
	for _, v := range voices {
		if strings.Contains(sLocales, v.Locale) {
			continue
		}
		sLocales = sLocales + " " + v.Locale
	}
	return strings.Fields(sLocales)
}

func AllCountries() []string {
	sCountries := " "
	voices, _ := ListVoices()
	for _, v := range voices {
		country := v.Country()
		if strings.Contains(sCountries, country) {
			continue
		}
		sCountries = sCountries + " " + country
	}
	return strings.Fields(sCountries)
}
