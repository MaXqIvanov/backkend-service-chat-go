package dto

import (
	"time"

	_ "github.com/google/uuid"
)

type ChatRequest struct {
	Message            string `json:"message" binding:"required_if=AudioFile nil"`
	Language           string `json:"language" default:"en"`
	UserLevel          string `json:"user_level" default:"" binding:"omitempty,oneof=A1 A2 B1 B2 C1 C2"`
	UserHelpLang       string `json:"user_help_lang" default:""`
	MaxNewTokens       int    `json:"max_new_tokens" default:"1024"`
	LanguageTranscribe string `json:"language_transcribe" default:"auto"`

	AudioFile     []byte `json:"-"`
	AudioFilename string `json:"-"`
}

type WSResponse struct {
	Type        string `json:"type"` // "start", "token", "done", "error"
	Content     string `json:"content,omitempty"`
	UserMessage string `json:"user_message,omitempty"`
	Message     string `json:"message,omitempty"`
	Role        string `json:"role,omitempty"`
}

type HistoryItem struct {
	ID        int       `json:"id"`
	Role      string    `json:"role"`
	Content   string    `json:"content"`
	Timestamp time.Time `json:"timestamp"`
	IsWelcome bool      `json:"is_welcome,omitempty"`
}

type HistoryResponse struct {
	Items   []HistoryItem `json:"items"`
	Total   int64         `json:"total"`
	Limit   int           `json:"limit"`
	Offset  int           `json:"offset"`
	HasMore bool          `json:"has_more"`
}

type SuccessResponse struct {
	Message   string `json:"message"`
	IsSuccess bool   `json:"isSuccess"`
}

type ErrorResponse struct {
	Error string `json:"error"`
}

type TranslateResponse struct {
	Word        string `json:"word"`
	Translation string `json:"translation"`
}
