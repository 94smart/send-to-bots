package main

import (
	"os"
	"strings"
)

// Interface language: --lang zh|en first, then SEND_TO_BOTS_LANG,
// then LC_ALL/LANG (zh prefix = Chinese, otherwise English; unset defaults to Chinese).
var uiLang = detectLang()

func detectLang() string {
	if v := os.Getenv("SEND_TO_BOTS_LANG"); v != "" {
		return normalizeLang(v)
	}
	for _, name := range []string{"LC_ALL", "LANG"} {
		if v := os.Getenv(name); v != "" {
			if strings.HasPrefix(strings.ToLower(v), "zh") {
				return "zh"
			}
			return "en"
		}
	}
	return "zh"
}

func normalizeLang(v string) string {
	if strings.HasPrefix(strings.ToLower(v), "en") {
		return "en"
	}
	return "zh"
}

// tr picks by interface language.
func tr(zh, en string) string {
	if uiLang == "en" {
		return en
	}
	return zh
}
