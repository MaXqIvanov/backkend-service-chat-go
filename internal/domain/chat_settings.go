// backend-service-chat/domain/chat_settings.go
package domain

import (
	"time"

	"github.com/google/uuid"
)

type ChatSettings struct {
	ID            int       `gorm:"primaryKey;autoIncrement" json:"id"`
	UserID        uuid.UUID `gorm:"type:uuid;not null;uniqueIndex:idx_user_ai_lang_settings"`
	AIID          string    `gorm:"type:varchar(50);not null;uniqueIndex:idx_user_ai_lang_settings"`
	LangAI        string    `gorm:"type:varchar(10);not null;default:'en';uniqueIndex:idx_user_ai_lang_settings"`
	UserHelpLang  *string   `gorm:"type:varchar(10);default:null" json:"user_help_lang,omitempty"`
	UserSpeakLang string    `gorm:"type:varchar(10);default:null" json:"user_speak_lang,omitempty"`
	UserLevel     string    `gorm:"type:varchar(2);not null;default:'A1'" json:"user_level"`
	CreatedAt     time.Time `gorm:"type:timestamp;default:now()" json:"created_at"`
	UpdatedAt     time.Time `gorm:"type:timestamp;default:now()" json:"updated_at"`
}

func (ChatSettings) TableName() string {
	return "chat_settings"
}

const (
	DefaultAIID          = "ai-tutor"
	DefaultLangAI        = "en"
	DefaultUserLevel     = "A1"
	DefaultUserSpeakLang = "auto"
)
