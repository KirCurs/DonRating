package poster

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strings"
)

var ErrConflict = errors.New("record changed or was deleted")
var ErrSlugTaken = errors.New("slideshow address is already in use")

type PageInput struct {
	Name               string           `json:"name"`
	Title              string           `json:"title"`
	BackgroundType     string           `json:"background_type"`
	BackgroundValue    string           `json:"background_value"`
	Elements           []map[string]any `json:"elements"`
	TransitionType     string           `json:"transition_type"`
	TransitionDuration int64            `json:"transition_duration"`
	DisplayDuration    int64            `json:"display_duration"`
	Version            int64            `json:"version"`
}

type SlideshowInput struct {
	Name               string  `json:"name"`
	Slug               string  `json:"slug"`
	PageIDs            []int64 `json:"page_ids"`
	TransitionType     string  `json:"transition_type"`
	TransitionDuration int64   `json:"transition_duration"`
	DisplayDuration    int64   `json:"display_duration"`
	Version            int64   `json:"version"`
}

type VersionedID struct {
	ID      int64 `json:"id"`
	Version int64 `json:"version"`
}

var slugPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,99}$`)
var colorPattern = regexp.MustCompile(`^#(?:[a-fA-F0-9]{3}|[a-fA-F0-9]{6}|[a-fA-F0-9]{8})$`)

var mediaFilename = regexp.MustCompile(`(?i)^[a-z0-9_-][a-z0-9_.-]{0,199}\.(jpg|jpeg|png|gif|webp|mp4|webm|ogg|mov)$`)

func ValidMediaFilename(name string) bool {
	return mediaFilename.MatchString(name) && !strings.Contains(name, "..")
}

func (input *PageInput) Validate() error {
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" || len([]rune(input.Name)) > 200 {
		return fmt.Errorf("Укажите название страницы до 200 символов")
	}
	if len([]rune(input.Title)) > 500 {
		return fmt.Errorf("Заголовок должен быть короче 500 символов")
	}
	switch input.BackgroundType {
	case "color":
		if !colorPattern.MatchString(input.BackgroundValue) {
			return fmt.Errorf("Укажите цвет фона в формате HEX")
		}
	case "image", "video":
		if !ValidMediaURL(input.BackgroundValue) {
			return fmt.Errorf("Укажите адрес изображения или видео")
		}
	default:
		return fmt.Errorf("Выберите тип фона")
	}
	if len(input.Elements) > 500 {
		return fmt.Errorf("На странице может быть до 500 элементов")
	}
	if input.Elements == nil {
		input.Elements = []map[string]any{}
	}
	for _, element := range input.Elements {
		kind, _ := element["type"].(string)
		switch kind {
		case "text":
			content, ok := element["content"].(string)
			if !ok {
				return fmt.Errorf("Содержание текстового элемента должно быть строкой")
			}
			if len([]rune(content)) > 20000 {
				return fmt.Errorf("Текст элемента слишком длинный")
			}
		case "image", "video":
			source, _ := element["src"].(string)
			if !ValidMediaURL(source) {
				return fmt.Errorf("Некорректный адрес материала")
			}
		default:
			return fmt.Errorf("Неизвестный тип элемента")
		}
		for _, field := range []string{"x", "y", "width", "height"} {
			value, ok := number(element[field])
			if !ok || value < 0 || value > 100 || ((field == "width" || field == "height") && value == 0) {
				return fmt.Errorf("Положение и размеры элементов должны быть от 0 до 100%%")
			}
		}
	}
	return validateTiming(input.TransitionType, input.TransitionDuration, input.DisplayDuration)
}

func (input *SlideshowInput) Validate() error {
	input.Name = strings.TrimSpace(input.Name)
	input.Slug = strings.TrimSpace(input.Slug)
	if input.Name == "" || len([]rune(input.Name)) > 200 {
		return fmt.Errorf("Укажите название подборки до 200 символов")
	}
	if input.Slug != "" && !slugPattern.MatchString(input.Slug) {
		return fmt.Errorf("В адресе допустимы латинские буквы, цифры, дефис и подчёркивание")
	}
	if len(input.PageIDs) > 1000 {
		return fmt.Errorf("В подборке может быть до 1000 страниц")
	}
	if input.PageIDs == nil {
		input.PageIDs = []int64{}
	}
	for _, id := range input.PageIDs {
		if id < 1 {
			return fmt.Errorf("Некорректный номер страницы")
		}
	}
	return validateTiming(input.TransitionType, input.TransitionDuration, input.DisplayDuration)
}

func validateTiming(kind string, transition, display int64) error {
	switch kind {
	case "fade", "slide", "zoom", "flip", "none":
	default:
		return fmt.Errorf("Выберите эффект перехода")
	}
	if transition < 0 || transition > 10000 || display < 1000 || display > 3600000 {
		return fmt.Errorf("Переход должен длиться до 10 секунд, показ — от 1 секунды до 1 часа")
	}
	return nil
}

func ValidMediaURL(value string) bool {
	if value == "" || len(value) > 4096 || strings.ContainsAny(value, "\r\n") {
		return false
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.User != nil {
		return false
	}
	if parsed.IsAbs() {
		return (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != ""
	}
	return parsed.Host == "" && strings.HasPrefix(parsed.Path, "/uploads/") && !strings.Contains(parsed.Path, "..")
}

func number(value any) (float64, bool) {
	var result float64
	switch typed := value.(type) {
	case json.Number:
		parsed, err := typed.Float64()
		if err != nil {
			return 0, false
		}
		result = parsed
	case float64:
		result = typed
	default:
		return 0, false
	}
	return result, !math.IsNaN(result) && !math.IsInf(result, 0)
}
