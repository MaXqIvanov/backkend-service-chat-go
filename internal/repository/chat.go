package repository

import (
	"backend-service-chat/internal/config"
	"backend-service-chat/internal/constants"
	"backend-service-chat/internal/delivery/dto"
	"backend-service-chat/internal/domain"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	_ "sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type MainRepo struct {
	db         *gorm.DB
	httpClient *http.Client
	cfg        *config.Config
}

func NewMainRepo(db *gorm.DB, cfg *config.Config) *MainRepo {
	return &MainRepo{db: db, httpClient: &http.Client{Timeout: 120 * time.Second}, cfg: cfg}
}

type ChatRepository interface {
	GetTranslateWord(ctx context.Context, word string, currentLangWord string, selectedLang string) (string, error)
	SaveMessage(ctx context.Context, userID uuid.UUID, role, content, language string) error
	GetRecentMessages(ctx context.Context, userID uuid.UUID, limit int, language string) ([]domain.Message, error)
	GetHistory(ctx context.Context, userID uuid.UUID, language string, userLevel string, limit int, offset int) ([]dto.HistoryItem, int64, error)
	GetMessageCount(ctx context.Context, userID uuid.UUID, language string) (int64, error)
	DeleteOldestMessages(ctx context.Context, userID uuid.UUID, count int, language string) error
}

var (
	LANGUAGE_MAP = map[string]string{
		"ru": "Russian", "en": "English", "de": "German",
		"fr": "French", "es": "Spanish", "zh": "Chinese",
		"pt": "Portuguese", "ar": "Arabic", "it": "Italian", "ja": "Japanese",
	}
	CORRECTION_LABELS = map[string]string{
		"en": "Correction", "ru": "Поправка", "de": "Korrektur",
		"fr": "Correction", "es": "Corrección", "zh": "批改",
		"pt": "Correção", "ar": "تصحيح", "it": "Correzione", "ja": "添削",
	}
)

func (r *MainRepo) SaveMessage(ctx context.Context, userID uuid.UUID, role, content, language string) error {
	if language == "" {
		language = "en"
	}
	msg := domain.Message{
		UserID:   userID,
		Role:     role,
		Content:  content,
		Language: language,
	}
	return r.db.WithContext(ctx).Create(&msg).Error
}

func (r *MainRepo) GetRecentMessages(ctx context.Context, userID uuid.UUID, limit int, language string) ([]domain.Message, error) {
	if language == "" {
		language = "en"
	}
	var messages []domain.Message
	err := r.db.WithContext(ctx).
		Where("user_id = ? AND language = ?", userID, language).
		Order("created_at DESC").
		Limit(limit).
		Find(&messages).Error

	slices.Reverse(messages)
	return messages, err
}

func (r *MainRepo) GetHistory(ctx context.Context, userID uuid.UUID, language string, userLevel string, limit int, offset int) ([]dto.HistoryItem, int64, error) {
	if language == "" {
		language = "en"
	}
	if userLevel == "" {
		userLevel = constants.DefaultLevel
	}
	if limit <= 0 {
		limit = 30
	}
	if offset < 0 {
		offset = 0
	}

	var total int64
	if err := r.db.WithContext(ctx).
		Model(&domain.Message{}).
		Where("user_id = ? AND language = ?", userID, language).
		Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var messages []domain.Message
	err := r.db.WithContext(ctx).
		Where("user_id = ? AND language = ?", userID, language).
		Order("created_at DESC").
		Limit(limit).
		Offset(offset).
		Find(&messages).Error
	if err != nil {
		return nil, 0, err
	}

	for i, j := 0, len(messages)-1; i < j; i, j = i+1, j-1 {
		messages[i], messages[j] = messages[j], messages[i]
	}

	if len(messages) == 0 && offset == 0 {
		welcomeContent := constants.GetWelcomeMessage(language, userLevel)

		err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			var count int64
			if err := tx.Model(&domain.Message{}).
				Where("user_id = ? AND language = ?", userID, language).
				Count(&count).Error; err != nil {
				return err
			}

			if count > 0 {
				return nil
			}

			welcomeMsg := domain.Message{
				UserID:    userID,
				Role:      "assistant",
				Content:   welcomeContent,
				Language:  language,
				CreatedAt: time.Now(),
			}

			return tx.Create(&welcomeMsg).Error
		})

		if err != nil {
		}

		if err == nil {
			err = r.db.WithContext(ctx).
				Where("user_id = ? AND language = ?", userID, language).
				Order("created_at ASC").
				Limit(limit).
				Offset(offset).
				Find(&messages).Error
			if err != nil {
				return nil, 0, err
			}
		} else {
			messages = []domain.Message{{
				ID: -1, UserID: userID, Role: "assistant", Content: welcomeContent,
				Language: language, CreatedAt: time.Now(),
			}}
			total = 1 // Для корректного has_more
		}
	}

	items := make([]dto.HistoryItem, len(messages))
	for i, m := range messages {
		items[i] = dto.HistoryItem{
			ID:        m.ID,
			Role:      m.Role,
			Content:   m.Content,
			Timestamp: m.CreatedAt,
			IsWelcome: m.ID <= 0,
		}
	}

	return items, total, nil
}

func (r *MainRepo) GetMessageCount(ctx context.Context, userID uuid.UUID, language string) (int64, error) {
	if language == "" {
		language = "en"
	}
	var count int64
	err := r.db.WithContext(ctx).
		Model(&domain.Message{}).
		Where("user_id = ? AND language = ?", userID, language).
		Count(&count).Error
	return count, err
}

func (r *MainRepo) DeleteOldestMessages(ctx context.Context, userID uuid.UUID, excess int, language string) error {
	if language == "" {
		language = "en"
	}
	var ids []int
	r.db.WithContext(ctx).
		Model(&domain.Message{}).
		Where("user_id = ? AND language = ?", userID, language).
		Order("created_at ASC").
		Limit(excess).
		Pluck("id", &ids)

	if len(ids) > 0 {
		return r.db.WithContext(ctx).Delete(&domain.Message{}, ids).Error
	}
	return nil
}

func (r *MainRepo) GetTranslateWord(ctx context.Context, word string, currentLangWord string, selectedLang string) (string, error) {

	sourceLang := LANGUAGE_MAP[currentLangWord]
	if sourceLang == "" {
		sourceLang = currentLangWord
	}

	targetLang := LANGUAGE_MAP[selectedLang]
	if targetLang == "" {
		targetLang = selectedLang
	}
	wordCount := len(strings.Fields(word))
	ruleLimit := "1-3 best translations separated by '; '"
	if wordCount > 3 {
		ruleLimit = "ONLY 1 most accurate translation"
	}

	parts := []string{
		"### INPUT\n",
		"Word: \"", word, "\"\n",
		"From: ", sourceLang, "\n",
		"To: ", targetLang, "\n\n",

		"### RULES\n",
		"- Output format: ", ruleLimit, ".\n",
		"- Output ONLY translations in ", targetLang, ".\n",
		"- NO original word, NO examples, NO other languages, NO extra text, don't make up words, avoid near-identical synonyms or prefix variations.\n",

		"### OUTPUT FORMAT\n",
		"translation\n",
	}

	prompt := strings.Join(parts, "")

	messages := []map[string]string{
		{"role": "user", "content": prompt},
	}

	payload := map[string]interface{}{
		"model":                "tutor",
		"messages":             messages,
		"max_tokens":           128,
		"temperature":          0.0,
		"chat_template_kwargs": map[string]bool{"enable_thinking": false},
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("marshal error: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", r.cfg.VLLMURL+"/v1/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("request error: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	if r.cfg.VLLMSecret != "" {
		req.Header.Set("Authorization", "Bearer "+r.cfg.VLLMSecret)
	}

	resp, err := r.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("llm connection error: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("llm error %d: %s", resp.StatusCode, string(bodyBytes))
	}

	var result struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", fmt.Errorf("decode error: %w", err)
	}

	if len(result.Choices) == 0 {
		return "", fmt.Errorf("empty response from LLM")
	}

	translation := strings.Trim(result.Choices[0].Message.Content, " \n\r\t.\"'")

	return translation, nil
}
