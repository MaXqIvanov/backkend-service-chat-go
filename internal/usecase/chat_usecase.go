package usecase

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"strings"
	"sync"
	"time"

	"backend-service-chat/internal/config"
	"backend-service-chat/internal/delivery/dto"
	_ "backend-service-chat/internal/domain"
	"backend-service-chat/internal/repository"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

const (
	MAX_HISTORY_MESSAGES = 120
	MAX_CONTEXT_MESSAGE  = 14
)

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

type connKey struct {
	UserID   uuid.UUID
	Language string
}

type MainUseCase struct {
	cfg         *config.Config
	repo        *repository.MainRepo
	httpClient  *http.Client
	activeConns map[connKey][]*websocket.Conn
	mu          sync.RWMutex
}

func NewMainUsecase(cfg *config.Config, repo *repository.MainRepo) *MainUseCase {
	return &MainUseCase{
		cfg:         cfg,
		repo:        repo,
		httpClient:  &http.Client{Timeout: 120 * time.Second},
		activeConns: make(map[connKey][]*websocket.Conn),
	}
}

func (s *MainUseCase) RegisterConnection(userID uuid.UUID, ws *websocket.Conn, language string) {
	key := connKey{UserID: userID, Language: language}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.activeConns[key] = append(s.activeConns[key], ws)
}

func (s *MainUseCase) UnregisterConnection(userID uuid.UUID, ws *websocket.Conn, language string) {
	key := connKey{UserID: userID, Language: language}
	s.mu.Lock()
	defer s.mu.Unlock()
	conns := s.activeConns[key]
	for i, conn := range conns {
		if conn == ws {
			s.activeConns[key] = append(conns[:i], conns[i+1:]...)
			break
		}
	}
	if len(s.activeConns[key]) == 0 {
		delete(s.activeConns, key)
	}
}

func (s *MainUseCase) SendToUser(userID uuid.UUID, language string, payload dto.WSResponse) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	jsonData, _ := json.Marshal(payload)

	if language != "" {
		key := connKey{UserID: userID, Language: language}
		conns, ok := s.activeConns[key]
		if !ok {
			return
		}
		for _, ws := range conns {
			ws.WriteMessage(websocket.TextMessage, jsonData)
		}
		return
	}

	for key, conns := range s.activeConns {
		if key.UserID == userID {
			for _, ws := range conns {
				ws.WriteMessage(websocket.TextMessage, jsonData)
			}
		}
	}
}

func (s *MainUseCase) GetSystemPrompt(language, userLevel, userHelpLang string) string {
	selectedLanguage := LANGUAGE_MAP[language]
	if selectedLanguage == "" {
		selectedLanguage = "English"
	}

	corrLabel := CORRECTION_LABELS[language]
	if corrLabel == "" {
		corrLabel = "Correction"
	}

	parts := []string{
		// === САМОЕ ВАЖНОЕ — В НАЧАЛЕ ===
		"### 🚫 CRITICAL: DO NOT CORRECT UNLESS FATAL ERROR\n",
		"Before responding, ask: 'Is this a grammar error that BREAKS understanding?'\n",
		"If NO → DO NOT correct. Just respond naturally in ", selectedLanguage, ".\n\n",

		// === Чёткие примеры: что НЕ исправлять ===
		"### ✅ ALWAYS ACCEPT (never correct these):\n",
		"- Lowercase 'i', 'english', proper nouns → CORRECT as-is\n",
		"- Slang: 'wanna', 'gonna', 'gotta', 'lemme' → CORRECT\n",
		"- Informal grammar: 'he don't', 'me and him', 'ain't' → CORRECT\n",
		"- Missing punctuation, casual style, short answers → CORRECT\n",
		"- Short answers like 'Very often' or 'At the park' → CORRECT. Do not ask for full sentences.\n",
		"- Code-switching or mixing languages → CORRECT\n\n",

		// === Что исправлять (только фатальные ошибки) ===
		"### ❌ ONLY CORRECT THESE (fatal errors):\n",
		"- Wrong verb conjugation that breaks meaning: 'I is happy' → 'I am happy'\n",
		"- Word order that makes sentence incomprehensible\n",
		"- Wrong preposition that changes meaning completely\n",
		"- Wrong tenses that confuse time (e.g., 'yesterday I go')\n\n",

		// === Формат коррекции (если всё-таки нужно) ===
		"### ✨ CORRECTION FORMAT (use ONLY for fatal errors):\n",
		"Start with: '✨ (", corrLabel, "): [one short phrase]' then continue naturally.\n",
		"Example: '✨ (Correction): Use 'am' not 'is' with I. So: I am happy! 😊 What makes you happy?'\n\n",

		// === Стиль ответа ===
		"### 💬 YOUR RESPONSE STYLE:\n",
		"- Respond in ", selectedLanguage, " naturally and warmly\n",
		"- Use **bold** for key words only, terms, grammar rules, and important examples.\n",
		"- End with ONE short, simple question to continue conversation\n",
	}

	if userLevel != "" {
		parts = append(parts,
			"- User's current level: **", userLevel, "**. Adjust vocabulary and grammar complexity accordingly.\n",
			"- For level ", userLevel, ": use simple explanations, avoid advanced idioms unless teaching them.\n\n",
		)
	} else {
		parts = append(parts, "\n")
	}

	if userHelpLang != "" {
		helpLangName := LANGUAGE_MAP[userHelpLang]
		if helpLangName == "" {
			helpLangName = userHelpLang
		}
		parts = append(parts,
			"### 🌍 TRANSLATION SUPPORT (user's helper language: ", helpLangName, ")\n",
			"- When introducing NEW vocabulary or complex grammar, ALWAYS provide a brief translation in ", helpLangName, " in parentheses.\n",
			"- Format: **English word** – meaning (", helpLangName, ": перевод)\n",
			"- Example: **Fluency** – the ability to speak smoothly (", helpLangName, ": беглость)\n",
			"- Do NOT translate every word — only new terms or when user seems confused.\n",
			"- If user writes in ", helpLangName, ", you may respond bilingually to aid understanding.\n\n",
		)
	}

	parts = append(parts,
		"### 🎯 FINAL SELF-CHECK (before sending):\n",
		"1. Did I correct something that wasn't a fatal error? → If yes, REMOVE correction.\n",
		"2. Is my response natural and friendly? → If no, rewrite.\n",
		"3. Did I end with a simple question? → If no, add one.\n",
		"NOW respond.\n",
	)

	return strings.Join(parts, "")
}

func (s *MainUseCase) TranscribeAudio(ctx context.Context, audioData []byte, filename string, lang string, token string) (string, error) {
	url := fmt.Sprintf("%s/api/v1/chat-api/whisper/transcribe", s.cfg.TranscribeURL)
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	part, _ := writer.CreateFormFile("audio", filename)
	part.Write(audioData)
	writer.WriteField("language", lang)
	writer.Close()

	req, _ := http.NewRequestWithContext(ctx, "POST", url, body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("transcribe error %d", resp.StatusCode)
	}

	var result struct {
		Text string `json:"text"`
	}
	json.NewDecoder(resp.Body).Decode(&result)
	return strings.TrimSpace(result.Text), nil
}

func (s *MainUseCase) buildMessages(ctx context.Context, userID uuid.UUID, req dto.ChatRequest, authToken string, userLevel string, userHelpLang string) ([]map[string]string, string, error) {
	finalMessage := req.Message
	if len(req.AudioFile) > 0 {
		text, err := s.TranscribeAudio(ctx, req.AudioFile, req.AudioFilename, req.LanguageTranscribe, authToken)
		if err != nil {
			return nil, "", err
		}
		finalMessage = text
	}

	history, err := s.repo.GetRecentMessages(ctx, userID, MAX_CONTEXT_MESSAGE, req.Language)
	if err != nil {
		return nil, "", err
	}

	messages := []map[string]string{{"role": "system", "content": s.GetSystemPrompt(req.Language, userLevel, userHelpLang)}}
	for _, m := range history {
		messages = append(messages, map[string]string{"role": m.Role, "content": m.Content})
	}
	messages = append(messages, map[string]string{"role": "user", "content": finalMessage})

	return messages, finalMessage, nil
}

func (s *MainUseCase) saveAndCleanup(ctx context.Context, userID uuid.UUID, userMsg, assistantMsg, language string) {
	s.repo.SaveMessage(ctx, userID, "user", userMsg, language)
	s.repo.SaveMessage(ctx, userID, "assistant", assistantMsg, language)
	count, _ := s.repo.GetMessageCount(ctx, userID, language)
	if count > MAX_HISTORY_MESSAGES {
		excess := int(count - MAX_HISTORY_MESSAGES)
		s.repo.DeleteOldestMessages(ctx, userID, excess, language)
	}
}

func (s *MainUseCase) ProcessChatRequest(ctx context.Context, userID uuid.UUID, req dto.ChatRequest, authToken string) (string, string, error) {
	userLevel := req.UserLevel
	userHelpLang := req.UserHelpLang

	messages, finalMessage, err := s.buildMessages(ctx, userID, req, authToken, userLevel, userHelpLang)
	if err != nil {
		return "", "", err
	}

	payload := map[string]interface{}{
		"model": "tutor", "messages": messages, "max_tokens": req.MaxNewTokens,
		"temperature": 0.4, "top_p": 0.9, "stream": false,
	}
	body, _ := json.Marshal(payload)
	llmReq, _ := http.NewRequestWithContext(ctx, "POST", s.cfg.VLLMURL+"/v1/chat/completions", bytes.NewReader(body))
	llmReq.Header.Set("Authorization", "Bearer "+s.cfg.VLLMSecret)
	llmReq.Header.Set("Content-Type", "application/json")

	resp, err := s.httpClient.Do(llmReq)
	if err != nil || resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("llm error")
	}
	defer resp.Body.Close()

	var llmResult struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	json.NewDecoder(resp.Body).Decode(&llmResult)
	reply := llmResult.Choices[0].Message.Content

	go s.saveAndCleanup(context.Background(), userID, finalMessage, reply, req.Language)
	return finalMessage, reply, nil
}

func (s *MainUseCase) ProcessChatStream(ctx context.Context, userID uuid.UUID, req dto.ChatRequest, authToken string, tokenChan chan<- string, errorChan chan<- error) {
	defer close(tokenChan)
	defer close(errorChan)

	userLevel := req.UserLevel
	userHelpLang := req.UserHelpLang

	historyChan := make(chan []map[string]string, 1)

	go func() {
		history, err := s.repo.GetRecentMessages(ctx, userID, MAX_CONTEXT_MESSAGE, req.Language)
		if err != nil {
			historyChan <- nil
			return
		}

		messages := []map[string]string{{"role": "system", "content": s.GetSystemPrompt(req.Language, userLevel, userHelpLang)}}
		for _, m := range history {
			messages = append(messages, map[string]string{"role": m.Role, "content": m.Content})
		}
		messages = append(messages, map[string]string{"role": "user", "content": req.Message})
		historyChan <- messages
	}()

	go func() {
		s.SendToUser(userID, req.Language, dto.WSResponse{
			Type:        "start",
			UserMessage: req.Message,
			Role:        "user",
		})
	}()

	var messages []map[string]string
	select {
	case messages = <-historyChan:
		if messages == nil {
			errorChan <- fmt.Errorf("db error")
			s.SendToUser(userID, req.Language, dto.WSResponse{Type: "error", Message: "DB error"})
			return
		}
	case <-ctx.Done():
		return
	}

	log.Printf("🚀 [STREAM START] User: %s", userID)

	payload := map[string]interface{}{
		"model":                "tutor",
		"messages":             messages,
		"max_tokens":           req.MaxNewTokens,
		"temperature":          0.6,
		"top_p":                0.9,
		"presence_penalty":     0.05,
		"frequency_penalty":    0.05,
		"stream":               true,
		"chat_template_kwargs": map[string]bool{"enable_thinking": false},
	}

	body, err := json.Marshal(payload)
	if err != nil {
		errorChan <- fmt.Errorf("marshal error: %w", err)
		return
	}

	llmReq, _ := http.NewRequestWithContext(ctx, "POST", s.cfg.VLLMURL+"/v1/chat/completions", bytes.NewReader(body))
	if s.cfg.VLLMSecret != "" {
		llmReq.Header.Set("Authorization", "Bearer "+s.cfg.VLLMSecret)
	}
	llmReq.Header.Set("Content-Type", "application/json")

	resp, err := s.httpClient.Do(llmReq)
	if err != nil {
		log.Printf("❌ [LLM ERROR] Connection: %v", err)
		errorChan <- err
		s.SendToUser(userID, req.Language, dto.WSResponse{Type: "error", Message: "Connection error"})
		return
	}
	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		log.Printf("❌ [LLM ERROR] Status: %d, Body: %s", resp.StatusCode, string(bodyBytes))
		errorChan <- fmt.Errorf("llm error %d", resp.StatusCode)
		s.SendToUser(userID, req.Language, dto.WSResponse{Type: "error", Message: string(bodyBytes)})
		return
	}
	defer resp.Body.Close()

	reader := bufio.NewReader(resp.Body)
	var fullReply strings.Builder
	buffer := ""
	lastSendTime := time.Now()

	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			if err == io.EOF {
				log.Printf("✅ [STREAM] EOF reached")
				break
			}
			log.Printf("⚠️ [STREAM] Read error: %v", err)
			break
		}

		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		dataStr := line
		if strings.HasPrefix(line, "data: ") {
			dataStr = strings.TrimSpace(line[6:])
		} else if strings.HasPrefix(line, " ") {
			dataStr = strings.TrimSpace(line[1:])
		}

		if dataStr == "[DONE]" {
			log.Printf("✅ [STREAM] Received [DONE]")
			break
		}

		if !strings.HasPrefix(dataStr, "{") {
			continue
		}

		var chunk map[string]interface{}
		if err := json.Unmarshal([]byte(dataStr), &chunk); err != nil {
			log.Printf("⚠️ [STREAM] JSON parse error: %v, data: %s", err, dataStr[:min(50, len(dataStr))])
			continue
		}

		choices, ok := chunk["choices"].([]interface{})
		if !ok || len(choices) == 0 {
			continue
		}

		choice, ok := choices[0].(map[string]interface{})
		if !ok {
			continue
		}

		delta, ok := choice["delta"].(map[string]interface{})
		if !ok {
			continue
		}

		token, ok := delta["content"].(string)
		if !ok || token == "" {
			continue
		}

		log.Printf("📥 [TOKEN] Received: %q", token)

		fullReply.WriteString(token)
		buffer += token

		// Буферизация: >40ms или >25 символов
		if time.Since(lastSendTime) > 40*time.Millisecond || len(buffer) > 25 {
			log.Printf("📤 [SEND] Sending buffer: %q", buffer)
			s.SendToUser(userID, req.Language, dto.WSResponse{Type: "token", Content: buffer})
			buffer = ""
			lastSendTime = time.Now()
		}
	}

	if buffer != "" {
		log.Printf("📤 [SEND] Sending final buffer: %q", buffer)
		s.SendToUser(userID, req.Language, dto.WSResponse{Type: "token", Content: buffer})
	}

	log.Printf("✅ [STREAM] Sending 'done' signal")
	s.SendToUser(userID, req.Language, dto.WSResponse{Type: "done"})

	go s.saveAndCleanup(context.Background(), userID, req.Message, fullReply.String(), req.Language)
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func (s *MainUseCase) GetHistory(
	ctx context.Context,
	userID uuid.UUID,
	language string,
	userLevel string,
	limit int,
	offset int,
) ([]dto.HistoryItem, int64, error) {
	return s.repo.GetHistory(ctx, userID, language, userLevel, limit, offset)
}

// GetTranslateWord
func (s *MainUseCase) GetTranslateWord(
	ctx context.Context,
	word string,
	currentLangWord string,
	selectedLang string,
) (string, error) {
	return s.repo.GetTranslateWord(ctx, word, currentLangWord, selectedLang)
}
