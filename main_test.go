package main

import (
	"strings"
	"testing"
)

func TestParseTemplateDropsEmptyAndComments(t *testing.T) {
	in := "# 说明行\n\n结果：写一篇博客\n依据：\n边界：不要删文件\n交付：\n验收：逐项核对\n第二行验收\n"
	got := parseTemplate(in)
	want := "结果：写一篇博客\n边界：不要删文件\n验收：逐项核对\n第二行验收"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestParseTemplateAllEmpty(t *testing.T) {
	if got := parseTemplate(taskTemplate); got != "" {
		t.Errorf("empty template should parse to empty, got %q", got)
	}
}

func TestParseTemplatePreambleAndHalfColon(t *testing.T) {
	got := parseTemplate("自由发挥一句\n结果: 做完\n")
	want := "自由发挥一句\n结果：做完"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestMakeSubjectTopic(t *testing.T) {
	body := "路由：博客（请在对应主题的旁聊里处理和汇报；没有就新建一个）\n\n想 5 个选题"
	if got := makeSubject("muse", "", body, "博客"); got != "[派活][博客] 想 5 个选题" {
		t.Errorf("got %q", got)
	}
	if got := makeSubject("muse", "博客选题", body, "博客"); got != "[派活][博客] 博客选题" {
		t.Errorf("got %q", got)
	}
	if got := makeSubject("muse", "", "查天气", ""); got != "[派活] 查天气" {
		t.Errorf("got %q", got)
	}
}

func TestDispatchDryRunTopic(t *testing.T) {
	c := config{From: "me@example.com", To: "x@muse.ai", Host: "smtp.example.com", Port: "587", User: "me@example.com"}
	// dry-run only prints; here we just verify no error and correct subject generation
	if err := dispatch(c, botProfile{Name: "muse", Email: c.To, Kind: "muse", Confirmed: true}, "", "想 5 个选题", "博客", true, true, botBook{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(makeSubject("muse", "", "路由：博客\n\n想 5 个选题", "博客"), "[博客]") {
		t.Error("topic prefix missing")
	}
}
