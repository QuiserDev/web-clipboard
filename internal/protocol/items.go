// Package protocol defines the JSON shared by the terminal and HTTP server.
package protocol

import (
	"errors"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

type Item struct {
	ID           int64  `json:"id"`
	Kind         string `json:"kind"`
	CreatedAt    string `json:"createdAt"`
	Content      string `json:"content,omitempty"`
	Filename     string `json:"filename,omitempty"`
	OriginalName string `json:"originalName,omitempty"`
	Size         int64  `json:"size"`
	MimeType     string `json:"mimeType,omitempty"`
	URL          string `json:"url,omitempty"`
}

type Selection struct {
	Kind      string `json:"kind"`
	Positions []int  `json:"positions"`
}

type Items struct {
	Items []Item `json:"items"`
}
type Limits struct {
	MaxFileBytes *int64 `json:"maxFileBytes"`
}

func ValidateText(text string) error {
	if !utf8.ValidString(text) {
		return errors.New("请输入 UTF-8 文字")
	}
	if strings.TrimSpace(text) == "" {
		return errors.New("文字内容不能为空")
	}
	// Match JavaScript's .length and the browser's maxlength exactly.
	n := 0
	for _, r := range text {
		n += utf16.RuneLen(r)
		if n > 10000 {
			return errors.New("文字内容不能超过10000个字符")
		}
	}
	return nil
}
