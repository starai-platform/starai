package handler

import (
	"testing"

	"github.com/starai/api/internal/runtime"
)

func TestChatMessagesWithImages_lastUser_includesImageURL(t *testing.T) {
	messages := []runtime.ChatMessage{
		{Role: "system", Content: "规则"},
		{Role: "user", Content: "看这张图"},
	}
	got, ok := chatMessagesWithImages(messages, []string{"data:image/png;base64,abc"}).([]map[string]interface{})
	if !ok || len(got) != 2 {
		t.Fatalf("messages = %#v", chatMessagesWithImages(messages, []string{"data:image/png;base64,abc"}))
	}
	parts, ok := got[1]["content"].([]map[string]interface{})
	if !ok || len(parts) != 2 {
		t.Fatalf("user content = %#v", got[1]["content"])
	}
	if parts[0]["text"] != "看这张图" {
		t.Fatalf("text = %#v", parts[0])
	}
	image, ok := parts[1]["image_url"].(map[string]string)
	if !ok || image["url"] != "data:image/png;base64,abc" {
		t.Fatalf("image = %#v", parts[1])
	}
}

func TestChatMessagesWithImages_noImage_keepsTextMessages(t *testing.T) {
	messages := []runtime.ChatMessage{{Role: "user", Content: "只要文字"}}
	got, ok := chatMessagesWithImages(messages, nil).([]runtime.ChatMessage)
	if !ok || len(got) != 1 || got[0].Content != "只要文字" {
		t.Fatal("text-only messages were rewritten")
	}
}
