package mcode

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mcode/internal/agent/llm"
	"mcode/internal/harness"
)

func TestAcceptsImages(t *testing.T) {
	image := filepath.Join(t.TempDir(), "image.png")
	if err := os.WriteFile(image, []byte("image data"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name      string
		accepts   func(string) bool
		wantImage bool
	}{
		{"不支持", func(model string) bool { return model != "provider/model" }, false},
		{"未配置", nil, true},
		{"支持", func(string) bool { return true }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &fakeClient{responses: []*llm.Response{answer()}}
			h := harnessFor(client, Options{AcceptsImages: tc.accepts})
			var events []harness.Event
			imagePath := image
			if !tc.wantImage {
				imagePath = filepath.Join(t.TempDir(), "missing.png")
			}
			err := h.Run(context.Background(), harness.Turn{Model: "provider/model", Prompt: "看看", Images: []string{imagePath}}, func(event harness.Event) { events = append(events, event) })
			if err != nil {
				t.Fatal(err)
			}
			if len(client.requests) != 1 {
				t.Fatalf("请求数 = %d", len(client.requests))
			}
			var hasImage, hasNotice bool
			for _, message := range client.requests[0].Messages {
				for _, part := range message.Content {
					hasImage = hasImage || part.Type == "image"
					hasNotice = hasNotice || strings.Contains(part.Text, "The current model does not support images; 1 attached image(s) ignored.")
				}
			}
			if hasImage != tc.wantImage || hasNotice == tc.wantImage {
				t.Fatalf("图片 = %v，忽略说明 = %v", hasImage, hasNotice)
			}
			for _, event := range events {
				if event.Type == harness.EventError {
					t.Fatalf("意外错误：%s", event.Err)
				}
			}
		})
	}
}

func TestMcodeSkipsNonImageAttachments(t *testing.T) {
	dir := t.TempDir()
	pdfPath := filepath.Join(dir, "doc.pdf")
	if err := os.WriteFile(pdfPath, []byte("%PDF-1.4"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		accepts func(string) bool
	}{
		{name: "支持图片", accepts: nil},
		{name: "不支持图片", accepts: func(string) bool { return false }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &fakeClient{responses: []*llm.Response{answer()}}
			h := harnessFor(client, Options{AcceptsImages: tc.accepts})
			var events []harness.Event
			err := h.Run(context.Background(), harness.Turn{
				Model:  "provider/model",
				Prompt: "看看附件",
				Images: []string{dir, pdfPath},
			}, func(event harness.Event) { events = append(events, event) })
			if err != nil {
				t.Fatal(err)
			}
			for _, event := range events {
				if event.Type == harness.EventError {
					t.Fatalf("意外错误：%s", event.Err)
				}
			}
			if len(client.requests) != 1 {
				t.Fatalf("请求数 = %d", len(client.requests))
			}
			for _, message := range client.requests[0].Messages {
				for _, part := range message.Content {
					if part.Type == "image" {
						t.Fatalf("不应发送图片 part：%#v", part)
					}
					if strings.Contains(part.Text, "The current model does not support images;") {
						t.Fatalf("不应追加忽略图片提示：%s", part.Text)
					}
				}
			}
		})
	}
}
