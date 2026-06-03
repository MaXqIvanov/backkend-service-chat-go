// backend-service-chat/repository/chat_settings.go
package repository

import (
	"backend-service-chat/internal/domain"
	"context"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func (r *MainRepo) GetOrCreateSettings(
	ctx context.Context,
	userID uuid.UUID,
	aiID string,
	langAI string,
	userHelpLang *string,
) (*domain.ChatSettings, bool, error) {

	if aiID == "" {
		aiID = domain.DefaultAIID
	}
	if langAI == "" {
		langAI = domain.DefaultLangAI
	}

	var settings domain.ChatSettings
	isNew := false

	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {

		err := tx.
			Where("user_id = ? AND ai_id = ? AND lang_ai = ?", userID, aiID, langAI).
			First(&settings).Error

		if err == nil {
			return nil
		}

		if err != gorm.ErrRecordNotFound {
			return err
		}

		err = tx.
			Where("user_id = ? AND ai_id = ? AND lang_ai = ?", userID, aiID, langAI).
			First(&settings).Error

		if err == nil {
			return nil
		}

		settings = domain.ChatSettings{
			UserID:        userID,
			AIID:          aiID,
			LangAI:        langAI,
			UserHelpLang:  userHelpLang,
			UserLevel:     domain.DefaultUserLevel,
			UserSpeakLang: domain.DefaultUserSpeakLang,
		}

		return tx.Create(&settings).Error
	})

	if err != nil {
		return nil, false, err
	}

	_ = isNew // заглушка

	return &settings, false, nil
}

func (r *MainRepo) GetSettings(
	ctx context.Context,
	userID uuid.UUID,
	aiID string,
	langAI string,
) (*domain.ChatSettings, error) {

	if aiID == "" {
		aiID = domain.DefaultAIID
	}
	if langAI == "" {
		langAI = domain.DefaultLangAI
	}

	var settings domain.ChatSettings
	err := r.db.WithContext(ctx).
		Where("user_id = ? AND ai_id = ? AND lang_ai = ?", userID, aiID, langAI). // 🔥 Три поля
		First(&settings).Error

	if err != nil {
		return nil, err
	}

	return &settings, nil
}

func (r *MainRepo) UpdateSettings(
	ctx context.Context,
	userID uuid.UUID,
	aiID string,
	langAI string,
	updates map[string]interface{},
) (*domain.ChatSettings, error) {

	// Дефолты
	if aiID == "" {
		aiID = domain.DefaultAIID
	}
	if langAI == "" {
		langAI = domain.DefaultLangAI
	}

	updates["updated_at"] = time.Now()

	err := r.db.WithContext(ctx).
		Model(&domain.ChatSettings{}).
		Where("user_id = ? AND ai_id = ? AND lang_ai = ?", userID, aiID, langAI).
		Updates(updates).Error

	if err != nil {
		return nil, err
	}

	var settings domain.ChatSettings
	err = r.db.WithContext(ctx).
		Where("user_id = ? AND ai_id = ? AND lang_ai = ?", userID, aiID, langAI).
		First(&settings).Error

	return &settings, err
}
