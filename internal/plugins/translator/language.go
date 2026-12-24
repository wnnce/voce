package translator

import (
	"strings"
)

// Standard BCP 47 language codes commonly used.
const (
	LangZhCN = "zh-CN"
	LangZhTW = "zh-TW"
	LangEnUS = "en-US"
	LangEnGB = "en-GB"
	LangJaJP = "ja-JP"
	LangKoKR = "ko-KR"
	LangDeDE = "de-DE"
	LangFrFR = "fr-FR"
	LangEsES = "es-ES"
	LangRuRU = "ru-RU"
)

// NormalizeLang normalizes various input formats into standard BCP 47 (e.g. zh -> zh-CN, en -> en-US).
func NormalizeLang(lang string) string {
	cleaned := strings.TrimSpace(lang)
	if cleaned == "" || strings.EqualFold(cleaned, "auto") {
		return "auto"
	}

	// Replace underscores with hyphens (e.g. zh_CN -> zh-CN)
	cleaned = strings.ReplaceAll(cleaned, "_", "-")
	rawPrimary, rest, hasRegion := strings.Cut(cleaned, "-")
	primary := strings.ToLower(rawPrimary)

	if !hasRegion {
		switch primary {
		case "zh":
			return LangZhCN
		case "en":
			return LangEnUS
		case "ja":
			return LangJaJP
		case "ko":
			return LangKoKR
		case "de":
			return LangDeDE
		case "fr":
			return LangFrFR
		case "es":
			return LangEsES
		case "ru":
			return LangRuRU
		default:
			return primary
		}
	}

	// Reconstruct with lowercase language and uppercase region (e.g. zh-CN, en-US)
	rawRegion, _, _ := strings.Cut(rest, "-")
	return primary + "-" + strings.ToUpper(rawRegion)
}

// ToDeepLTargetLang maps a BCP 47 language code to DeepL API target_lang requirements.
func ToDeepLTargetLang(lang string) string {
	norm := NormalizeLang(lang)
	switch norm {
	case LangZhCN, "zh":
		return "ZH"
	case LangZhTW, "zh-HK", "zh-Hant":
		return "ZH-HANT"
	case LangEnUS, "en":
		return "EN-US"
	case LangEnGB:
		return "EN-GB"
	case "pt-BR":
		return "PT-BR"
	case "pt-PT", "pt":
		return "PT-PT"
	default:
		// DeepL expects 2-letter uppercase for other supported languages (e.g. JA, DE, FR, ES, RU, IT, KO)
		primary, _, _ := strings.Cut(norm, "-")
		return strings.ToUpper(primary)
	}
}

// ToDeepLSourceLang maps a BCP 47 language code to DeepL API source_lang requirements (2-letter uppercase).
func ToDeepLSourceLang(lang string) string {
	norm := NormalizeLang(lang)
	if norm == "auto" || norm == "" {
		return ""
	}
	primary, _, _ := strings.Cut(norm, "-")
	return strings.ToUpper(primary)
}

// ToVolcengineLang maps a BCP 47 language code to Volcengine Translate language code requirements.
func ToVolcengineLang(lang string) string {
	norm := NormalizeLang(lang)
	if norm == "" || norm == "auto" {
		return ""
	}
	switch norm {
	case LangZhTW, "zh-HK", "zh-Hant":
		return "zh-Hant"
	default:
		primary, _, _ := strings.Cut(norm, "-")
		return strings.ToLower(primary)
	}
}

// ToOpenAILangDesc maps a BCP 47 language code to an explicit, unambiguous natural language description for LLM prompts.
func ToOpenAILangDesc(lang string) string {
	norm := NormalizeLang(lang)
	switch norm {
	case LangZhCN, "zh":
		return "Simplified Chinese (简体中文, zh-CN)"
	case LangZhTW, "zh-HK", "zh-Hant":
		return "Traditional Chinese (繁體中文, zh-TW)"
	case LangEnUS:
		return "American English (en-US)"
	case LangEnGB:
		return "British English (en-GB)"
	case "en":
		return "English (en-US)"
	case LangJaJP, "ja":
		return "Japanese (日本語, ja-JP)"
	case LangKoKR, "ko":
		return "Korean (한국어, ko-KR)"
	case LangDeDE, "de":
		return "German (Deutsch, de-DE)"
	case LangFrFR, "fr":
		return "French (Français, fr-FR)"
	case LangEsES, "es":
		return "Spanish (Español, es-ES)"
	case LangRuRU, "ru":
		return "Russian (Русский, ru-RU)"
	default:
		return norm
	}
}
