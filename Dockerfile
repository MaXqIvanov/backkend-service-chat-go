# Stage 1: Build
FROM golang:1.26-alpine AS builder

WORKDIR /app

# Устанавливаем swag для генерации документации в бинарник
RUN go install github.com/swaggo/swag/cmd/swag@latest

COPY go.mod go.sum ./
RUN go mod download

COPY . .

# Ищем, в каком именно файле затаилась эта строка
RUN grep -r "domain.Message" internal/ || echo "Строка не найдена вообще нигде"

# Генерируем swagger перед сборкой
RUN swag init -g cmd/main.go -o ./docs --parseDependency --parseInternal

# Собираем оптимизированный бинарник без отладочной информации (-s -w)
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o main ./cmd/main.go

# Stage 2: Final
FROM alpine:latest

# Добавляем сертификаты для работы HTTPS (если сервис будет ходить во внешние API)
RUN apk --no-cache add ca-certificates

WORKDIR /app/

# Копируем только исполняемый файл и папку с докой (если нужна в рантайме)
COPY --from=builder /app/main .
COPY --from=builder /app/docs ./docs

# Указываем Gin работать в режиме release
ENV GIN_MODE=release

EXPOSE 8010

CMD ["./main"]
