// backend-service-chat/usecase/chat_settings.go
package usecase

import (
	_ "backend-service-chat/internal/delivery/dto"
	"backend-service-chat/internal/domain"
	"context"
	"time"

	"github.com/google/uuid"
)

func (s *MainUseCase) GetOrCreateSettings(
	ctx context.Context,
	userID uuid.UUID,
	aiID string,
	langAI string,
	userHelpLang *string,
) (*domain.ChatSettings, error) {

	settings, _, err := s.repo.GetOrCreateSettings(ctx, userID, aiID, langAI, userHelpLang)
	return settings, err
}

func (s *MainUseCase) GetSettings(
	ctx context.Context,
	userID uuid.UUID,
	aiID string,
	langAI string,
) (*domain.ChatSettings, error) {

	if langAI == "" {
		langAI = domain.DefaultLangAI
	}
	return s.repo.GetSettings(ctx, userID, aiID, langAI)
}

func (s *MainUseCase) UpdateSettings(
	ctx context.Context,
	userID uuid.UUID,
	aiID string,
	langAI string,
	reqLangAI *string,
	userHelpLang *string,
	userLevel *string,
	userSpeakLang *string,
) (*domain.ChatSettings, error) {

	// Дефолты для поиска
	if aiID == "" {
		aiID = domain.DefaultAIID
	}
	if langAI == "" {
		langAI = domain.DefaultLangAI
	}

	updates := make(map[string]interface{})

	if reqLangAI != nil {
		updates["lang_ai"] = *reqLangAI
	}
	if userHelpLang != nil {
		updates["user_help_lang"] = *userHelpLang
	}
	if userLevel != nil {
		updates["user_level"] = *userLevel
	}
	if userSpeakLang != nil {
		updates["user_speak_lang"] = *userSpeakLang
	}

	if len(updates) == 0 {
		return s.repo.GetSettings(ctx, userID, aiID, langAI)
	}

	updates["updated_at"] = time.Now()

	return s.repo.UpdateSettings(ctx, userID, aiID, langAI, updates)
}
