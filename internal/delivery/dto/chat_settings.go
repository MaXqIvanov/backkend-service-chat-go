package dto

import (
	_ "time"

	_ "github.com/google/uuid"
)

type UpdateSettingsRequest struct {
	LangAI        *string `json:"lang_ai,omitempty"`
	UserHelpLang  *string `json:"user_help_lang,omitempty"`
	UserLevel     *string `json:"user_level,omitempty" binding:"omitempty,oneof=A1 A2 B1 B2 C1 C2"`
	UserSpeakLang *string `json:"user_speak_lang,omitempty"`
}
