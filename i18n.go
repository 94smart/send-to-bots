package main

import (
	"os"
	"strings"
)

// 界面语言: --lang zh|en 优先，其次 SEND_TO_BOTS_LANG，
// 再看 LC_ALL/LANG（zh 开头中文，其余英文；都没设默认中文）。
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

// tr 按界面语言二选一。
func tr(zh, en string) string {
	if uiLang == "en" {
		return en
	}
	return zh
}
