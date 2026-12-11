package console_setting

import (
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"
)

// Translations only contain display fields. URLs, dates, status and identity
// remain shared across languages. Limits match the original fields (UTF-16).
func validateContentTranslations(raw interface{}, limits map[string]int, plainText bool) error {
	if raw == nil {
		return nil
	}
	translations, ok := raw.(map[string]interface{})
	if !ok {
		return fmt.Errorf("translations must be a locale map")
	}
	for locale, value := range translations {
		switch locale {
		case "en", "tr", "zh", "zh-TW", "fr", "ru", "ja", "vi":
		default:
			return fmt.Errorf("unsupported translation locale")
		}
		fields, ok := value.(map[string]interface{})
		if !ok {
			return fmt.Errorf("translation must be a field map")
		}
		for field, value := range fields {
			limit, allowed := limits[field]
			text, isString := value.(string)
			if !allowed || !isString {
				return fmt.Errorf("invalid translated field")
			}
			if exceedsMaxCharacters(text, limit) {
				return fmt.Errorf("translation %s.%s exceeds %d characters", locale, field, limit)
			}
			if plainText {
				if err := checkDangerousContent(text, 1, "translation"); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func ParseNoticeTranslations(value string) (map[string]map[string]string, error) {
	translations := map[string]map[string]string{}
	if strings.TrimSpace(value) == "" {
		return translations, nil
	}
	var raw map[string]interface{}
	if err := common.UnmarshalJsonStr(value, &raw); err != nil {
		return nil, fmt.Errorf("invalid notice translations")
	}
	if err := validateContentTranslations(raw, map[string]int{"content": 65536}, false); err != nil {
		return nil, err
	}
	for locale, value := range raw {
		fields := value.(map[string]interface{})
		translations[locale] = map[string]string{}
		if content, ok := fields["content"].(string); ok {
			translations[locale]["content"] = content
		}
	}
	return translations, nil
}
