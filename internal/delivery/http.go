package delivery

import (
	"context"
	_ "encoding/json"
	"fmt"
	"io"
	_ "io"
	"log"
	"net/http"
	"strconv"
	"strings"

	"backend-service-chat/internal/delivery/dto"
	"backend-service-chat/internal/domain"
	"backend-service-chat/internal/usecase"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool { return true },
}

type Handler struct {
	uc *usecase.MainUseCase
}

func NewHandler(uc *usecase.MainUseCase) *Handler {
	return &Handler{uc: uc}
}

func getUserAndToken(c *gin.Context) (uuid.UUID, string, error) {
	userIDRaw, exists := c.Get("user_id")
	if !exists {
		return uuid.Nil, "", fmt.Errorf("user_id missing from context")
	}
	userID, ok := userIDRaw.(uuid.UUID)
	if !ok {
		return uuid.Nil, "", fmt.Errorf("invalid user_id type in context")
	}

	var token string

	authHeader := c.GetHeader("Authorization")
	if strings.HasPrefix(authHeader, "Bearer ") {
		token = strings.TrimPrefix(authHeader, "Bearer ")
	}

	// Если в заголовке нет, берем из той же куки, что и middleware
	if token == "" {
		if cookie, err := c.Cookie("access_token"); err == nil {
			token = cookie
		}
	}

	return userID, token, nil
}

// bindChatRequest — внутренняя функция для парсинга FormData
func (h *Handler) bindChatRequest(c *gin.Context) (dto.ChatRequest, error) {
	req := dto.ChatRequest{
		Language:           c.DefaultPostForm("language", "en"),
		LanguageTranscribe: c.DefaultPostForm("language_transcribe", "auto"),
	}
	maxTokens, _ := strconv.Atoi(c.DefaultPostForm("max_new_tokens", "512"))
	req.MaxNewTokens = maxTokens
	req.Message = c.PostForm("message")

	file, header, err := c.Request.FormFile("audio")
	if err == nil {
		defer file.Close()
		req.AudioFilename = header.Filename
		req.AudioFile, _ = io.ReadAll(file)
	}
	return req, nil
}

// ChatSync godoc
// @Summary      Синхронный чат (Текст/Аудио)
// @Description  Отправляет сообщение или аудиофайл и возвращает полный ответ от ИИ.
// @Tags         chat
// @Accept       multipart/form-data
// @Produce      json
// @Param        message            formData  string  false  "Текст сообщения пользователя"
// @Param        language           formData  string  false  "Язык ответа (ru, en, de, fr, es, zh, pt, ar, it, ja)"
// @Param        max_new_tokens     formData  int     false  "Максимальное количество токенов"
// @Param        audio              formData  file    false  "Аудио файл для распознавания (transcribe)"
// @Param        language_transcribe formData string  false  "Язык аудио (по умолчанию auto)"
// @Success      200  {object}  map[string]interface{} "Пример: {"request_message": "hello", "reply": "Hi there!"}"
// @Failure      401  {object}  dto.ErrorResponse
// @Failure      500  {object}  dto.ErrorResponse
// @Router       /chat [post]
// @Security     BearerAuth
func (h *Handler) ChatSync(c *gin.Context) {
	userID, token, err := getUserAndToken(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, dto.ErrorResponse{Error: err.Error()})
		return
	}
	req, _ := h.bindChatRequest(c)
	_, reply, err := h.uc.ProcessChatRequest(c.Request.Context(), userID, req, token)
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"request_message": req.Message, "reply": reply})
}

// ChatStream godoc
// @Summary      Отправить сообщение в чат
// @Description  Принимает текст/аудио, запускает генерацию. Ответ придёт по WebSocket.
// @Tags         chat
// @Accept       multipart/form-data
// @Produce      json
// @Param        message            formData  string  false  "Текст сообщения"
// @Param        language           formData  string  false  "Язык ответа"
// @Param        user_level       formData  string  false  "Уровень пользователя (A1, A2, B1, B2, C1, C2)"
// @Param        user_help_lang   formData  string  false  "Вспомогательный язык для переводов (ru, es, fr...)"
// @Param        max_new_tokens     formData  int     false  "Лимит токенов"
// @Param        audio              formData  file    false  "Аудио файл"
// @Success      200  {object}  map[string]string  "Status: processing"
// @Router       /chat/stream [post]
// @Security     BearerAuth
func (h *Handler) ChatStream(c *gin.Context) {
	userID, token, err := getUserAndToken(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, dto.ErrorResponse{Error: err.Error()})
		return
	}
	req, _ := h.bindChatRequest(c)

	// 1. Обработка аудио (если есть)
	finalMessage := req.Message
	if len(req.AudioFile) > 0 {
		text, err := h.uc.TranscribeAudio(c.Request.Context(), req.AudioFile, req.AudioFilename, req.LanguageTranscribe, token)
		if err != nil {
			c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Audio transcription failed"})
			return
		}
		if text == "" {
			c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Transcribed text is empty"})
			return
		}
		finalMessage = text
	}

	if finalMessage == "" {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Message is required"})
		return
	}

	cleanReq := dto.ChatRequest{
		Message:      finalMessage,
		Language:     req.Language,
		MaxNewTokens: req.MaxNewTokens,
	}

	tokenChan := make(chan string, 100)
	errorChan := make(chan error, 1)
	go h.uc.ProcessChatStream(context.Background(), userID, cleanReq, token, tokenChan, errorChan)

	c.JSON(http.StatusOK, gin.H{
		"status":  "processing",
		"user_id": userID.String(),
	})
}

// WebSocketChat godoc
// @Summary      Подключение к WebSocket
// @Description  Устанавливает соединение и регистрирует клиента. Ожидает отключения.
// @Tags         chat
// @Param        user_id path string true "UUID пользователя"
// @Success      101 "Switching Protocols"
// @Router       /ws/chat/{user_id} [get]
// @Security     BearerAuth (или через куки, см. middleware)
func (h *Handler) WebSocketChat(c *gin.Context) {
	userIDStr := c.Param("user_id")
	userID, err := uuid.Parse(userIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user_id"})
		return
	}

	lang := c.DefaultQuery("language", "")

	ws, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		log.Printf("WS upgrade error: %v", err)
		return
	}
	defer ws.Close()

	h.uc.RegisterConnection(userID, ws, lang)
	defer h.uc.UnregisterConnection(userID, ws, lang)

	log.Printf("✅ WS Connected: %s (language: %q)", userID, lang)

	for {
		_, _, err := ws.ReadMessage()
		if err != nil {
			break
		}
	}

	log.Printf("❌ WS Disconnected: %s", userID)
}

// --- HTTP Handler (Запуск генерации) ---

// ChatMessage godoc
// @Summary      Отправить сообщение в чат
// @Description  Принимает текст или аудио, генерирует ответ и шлет его в активные WebSocket сессии пользователя.
// @Tags         chat
// @Accept       multipart/form-data
// @Produce      json
// @Param        message formData string false "Текст сообщения"
// @Param        language formData string false "Язык"
// @Param        audio formData file false "Аудио файл"
// @Success      200 {object} map[string]string "Status: processing"
// @Failure      400 {object} dto.ErrorResponse
// @Router       /chat/message [post]
// @Security     BearerAuth
func (h *Handler) ChatMessage(c *gin.Context) {
	userID, token, err := getUserAndToken(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, dto.ErrorResponse{Error: err.Error()})
		return
	}

	req, err := h.bindChatRequest(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: err.Error()})
		return
	}

	tokenChan := make(chan string, 100)
	errorChan := make(chan error, 1)

	go h.uc.ProcessChatStream(c.Request.Context(), userID, req, token, tokenChan, errorChan)

	c.JSON(http.StatusOK, gin.H{
		"status":  "processing",
		"user_id": userID.String(),
	})
}

// GetHistory godoc
// @Summary      История сообщений
// @Description  Возвращает историю переписки текущего пользователя.
// @Tags         chat
// @Produce      json
// @Param        language  query  string  false  "Язык сообщений (en, ru, de, fr, es, zh, pt, ar, it, ja). По умолчанию: en"
// @Param        user_level query  string  false  "Уровень пользователя (A1, A2, B1, B2, C1, C2). По умолчанию: A1"
// @Param        limit      query  int     false  "Количество сообщений на странице. По умолчанию: 30, максимум: 100"
// @Param        offset     query  int     false  "Смещение для пагинации. По умолчанию: 0"
// @Success      200  {array}   dto.HistoryItem
// @Failure      401  {object}  dto.ErrorResponse
// @Failure      500  {object}  dto.ErrorResponse
// @Router       /history [get]
// @Security     BearerAuth
func (h *Handler) GetHistory(c *gin.Context) {
	userID, _, err := getUserAndToken(c)

	if err != nil {
		c.JSON(http.StatusUnauthorized, dto.ErrorResponse{Error: err.Error()})
		return
	}

	lang := c.DefaultQuery("language", "en")
	userLevel := c.Query("user_level")

	limit := 30
	if l := c.Query("limit"); l != "" {
		if parsed, err := strconv.Atoi(l); err == nil && parsed > 0 {
			limit = parsed
			if limit > 100 {
				limit = 100 // Защита от слишком больших запросов
			}
		}
	}

	offset := 0
	if o := c.Query("offset"); o != "" {
		if parsed, err := strconv.Atoi(o); err == nil && parsed >= 0 {
			offset = parsed
		}
	}

	items, total, err := h.uc.GetHistory(c.Request.Context(), userID, lang, userLevel, limit, offset)
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: err.Error()})
		return
	}

	response := dto.HistoryResponse{
		Items:   items,
		Total:   total,
		Limit:   limit,
		Offset:  offset,
		HasMore: offset+len(items) < int(total),
	}

	c.JSON(http.StatusOK, response)
}

// GetTranslateWord godoc
// @Summary      Получить настройки чата
// @Description  Возвращает настройки чата для пользователя и AI. Если не найдено — создаёт с дефолтами.
// @Tags         chat
// @Produce      json
// @Param        word             query  string  true  "Слово для перевода"
// @Param        currentLangWord  query  string  true  "Язык исходного слова (en, ru, es, fr, de)"
// @Param        selectedLang     query  string  true  "Язык, на который перевести"
// @Success      200  {object}  dto.TranslateResponse
// @Failure      401  {object}  dto.ErrorResponse
// @Failure      500  {object}  dto.ErrorResponse
// @Router       /translate/word [get]
// @Security     BearerAuth
func (h *Handler) GetTranslateWord(c *gin.Context) {
	_, _, err := getUserAndToken(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, dto.ErrorResponse{Error: err.Error()})
		return
	}

	word := c.DefaultQuery("word", "")
	currentLangWord := c.DefaultQuery("currentLangWord", "")
	selectedLang := c.DefaultQuery("selectedLang", "")

	response, err := h.uc.GetTranslateWord(c.Request.Context(), word, currentLangWord, selectedLang)
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: err.Error()})
		return
	}

	c.JSON(http.StatusOK, response)
}

// GetChatSettings godoc
// @Summary      Получить настройки чата
// @Description  Возвращает настройки чата для пользователя и AI. Если не найдено — создаёт с дефолтами.
// @Tags         chat-settings
// @Produce      json
// @Param        ai_id        query  string  false  "ID AI-модели (по умолчанию: ai-tutor)"
// @Param        lang_ai      query  string  false  "Язык ответов AI (по умолчанию: en)"
// @Param        user_help_lang query string false "Язык, который учит пользователь (nullable)"
// @Success      200  {object}  domain.ChatSettings
// @Failure      401  {object}  dto.ErrorResponse
// @Failure      500  {object}  dto.ErrorResponse
// @Router       /chat/settings [get]
// @Security     BearerAuth
func (h *Handler) GetChatSettings(c *gin.Context) {
	userID, _, err := getUserAndToken(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, dto.ErrorResponse{Error: err.Error()})
		return
	}

	aiID := c.DefaultQuery("ai_id", domain.DefaultAIID)
	langAI := c.DefaultQuery("lang_ai", domain.DefaultLangAI)

	// user_help_lang может быть пустым → передаём nil
	var userHelpLang *string
	if uhl := c.Query("user_help_lang"); uhl != "" {
		userHelpLang = &uhl
	}

	settings, err := h.uc.GetOrCreateSettings(c.Request.Context(), userID, aiID, langAI, userHelpLang)
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: err.Error()})
		return
	}

	c.JSON(http.StatusOK, settings)
}

// UpdateChatSettings godoc
// @Summary      Обновить настройки чата
// @Description  Обновляет настройки чата для пользователя и AI. Поиск записи: user_id + ai_id + lang_ai.
// @Tags         chat-settings
// @Accept       json
// @Produce      json
// @Param        ai_id        query  string  false  "ID AI-модели для поиска (по умолчанию: ai-tutor)"
// @Param        lang_ai      query  string  false  "Язык AI для поиска записи (по умолчанию: en)"
// @Param        body         body   dto.UpdateSettingsRequest true "Поля для обновления"
// @Success      200  {object}  domain.ChatSettings
// @Failure      400  {object}  dto.ErrorResponse
// @Failure      401  {object}  dto.ErrorResponse
// @Failure      500  {object}  dto.ErrorResponse
// @Router       /chat/settings [put]
// @Security     BearerAuth
func (h *Handler) UpdateChatSettings(c *gin.Context) {
	userID, _, err := getUserAndToken(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, dto.ErrorResponse{Error: err.Error()})
		return
	}

	aiID := c.DefaultQuery("ai_id", domain.DefaultAIID)
	langAI := c.DefaultQuery("lang_ai", domain.DefaultLangAI)

	var req dto.UpdateSettingsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "invalid request body"})
		return
	}

	settings, err := h.uc.UpdateSettings(
		c.Request.Context(),
		userID,
		aiID,
		langAI,
		req.LangAI,
		req.UserHelpLang,
		req.UserLevel,
		req.UserSpeakLang,
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: err.Error()})
		return
	}

	c.JSON(http.StatusOK, settings)
}
