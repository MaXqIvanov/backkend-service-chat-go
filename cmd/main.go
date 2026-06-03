package main

import (
	"log"
	"os"
	"time"

	_ "backend-service-chat/docs"
	"backend-service-chat/internal/config"
	"backend-service-chat/internal/delivery"
	"backend-service-chat/internal/domain"
	"backend-service-chat/internal/repository"
	"backend-service-chat/internal/usecase"
	"backend-service-chat/middleware"

	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/gin-contrib/cors"

	swaggerFiles "github.com/swaggo/files"

	ginSwagger "github.com/swaggo/gin-swagger"
)

// @title           Chat Service API
// @version         1.0
// @description     AI Tutor Chat Service with WebSocket streaming
// @termsOfService  http://swagger.io/terms/

// @contact.name   API Support
// @contact.email  support.flytalkai@gmail.com

// @license.name  Apache 2.0
// @license.url   http://www.apache.org/licenses/LICENSE-2.0.html

// @host      localhost:8010
// @BasePath  /api/v1/chat-api
// @schemes   http ws

// @securityDefinitions.apikey  BearerAuth
// @in                          header
// @name                        Authorization
// @description                 Введите токен в формате: "Bearer <token>"

func main() {
	log.Println("🚀 Chat Service starting....")

	// Загрузка переменных окружения из .env
	if err := godotenv.Load(); err != nil {
		log.Println("Warning: .env file not found, using system environment variables")
	}

	// Получение DSN для подключения к БД
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		log.Fatal("DATABASE_URL environment variable is not set")
	}

	// Подключение к PostgreSQL через GORM
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		PrepareStmt: true,
	})
	if err != nil {
		log.Fatalf("DB connection failed: %v", err)
	}

	// Настройка пула соединений
	sqlDB, err := db.DB()
	if err == nil {
		sqlDB.SetMaxIdleConns(10)
		sqlDB.SetMaxOpenConns(100)
		sqlDB.SetConnMaxLifetime(time.Hour)
	}

	// Авто-миграция схемы таблицы messages
	if err := db.AutoMigrate(&domain.Message{}, &domain.ChatSettings{}); err != nil {
		log.Fatalf("Migration failed: %v", err)
	}

	cfg := config.Load()

	repo := repository.NewMainRepo(db, cfg)
	uc := usecase.NewMainUsecase(cfg, repo)
	handler := delivery.NewHandler(uc)

	r := gin.Default()

	configCors := cors.DefaultConfig()
	configCors.AllowOrigins = []string{
		"https://localhost",
		"http://localhost",
		"http://localhost:8100",
		"https://localhost:8100",
		"http://10.0.2.2",
		"https://flytalkai.com",
		"https://api.flytalkai.com",
		"http://192.168.31.35:8100",
	}
	configCors.AllowCredentials = true
	configCors.AllowMethods = []string{"GET", "POST", "PUT", "DELETE", "OPTIONS", "PATCH"}
	configCors.AllowHeaders = []string{"Origin", "Content-Type", "Accept", "Authorization", "X-Requested-With"}
	configCors.ExposeHeaders = []string{"Content-Length"}

	r.Use(cors.New(configCors))

	r.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler, ginSwagger.PersistAuthorization(true)))

	api := r.Group("/api/v1/chat-api")
	{
		api.Use(middleware.AuthMiddleware())
		api.POST("/chat", handler.ChatSync)
		api.POST("/chat/stream", handler.ChatStream)
		api.GET("/ws/chat/:user_id", handler.WebSocketChat)
		api.GET("/history", handler.GetHistory)
		api.GET("/chat/settings", handler.GetChatSettings)
		api.PUT("/chat/settings", handler.UpdateChatSettings)
		api.GET("/translate/word", handler.GetTranslateWord)
	}

	port := ":" + cfg.Port
	log.Printf("Server starting on port %s", port)
	if err := r.Run(port); err != nil {
		log.Fatalf("Server failed to start: %v", err)
	}
}
