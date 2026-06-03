package domain

import (
	"time"

	"github.com/google/uuid"
)

type Message struct {
	ID        int       `gorm:"primaryKey;autoIncrement" json:"-"`
	UserID    uuid.UUID `gorm:"type:uuid;not null;index:idx_messages_user_created"`
	Role      string    `gorm:"type:varchar(10)"`
	Content   string    `gorm:"type:text"`
	Language  string    `gorm:"type:varchar(10);default:'en'"`
	CreatedAt time.Time `gorm:"default:now();index:idx_messages_user_created"`
}

func (Message) TableName() string {
	return "messages"
}
