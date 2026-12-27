package models

import (
	"database/sql/driver"
	"errors"
	"time"

	"github.com/go-json-experiment/json"
)

// StoreStatus 用户收藏门店状态常量。
const (
	StoreStatusWant   = "want"
	StoreStatusCooked = "cooked"
)

// StoreDish 门店下的特色/想吃菜品项（存放在 t_store.dishes JSONB）。
type StoreDish struct {
	Name     string  `json:"name"`
	RecipeID *string `json:"recipe_id,omitempty"`
}

// StoreDishSlice JSONB 存储的菜品切片。
type StoreDishSlice []StoreDish

func (s StoreDishSlice) Value() (driver.Value, error) {
	if s == nil {
		return "[]", nil
	}
	b, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	return string(b), nil
}

func (s *StoreDishSlice) Scan(value interface{}) error {
	if value == nil {
		*s = []StoreDish{}
		return nil
	}

	var bytes []byte
	switch v := value.(type) {
	case []byte:
		bytes = v
	case string:
		bytes = []byte(v)
	default:
		return errors.New("无法将值转换为 StoreDishSlice")
	}

	return json.Unmarshal(bytes, s)
}

// Store 门店公共信息表（高德 POI v5 打底或用户手动录入）。
type Store struct {
	ID        uint           `gorm:"primaryKey;autoIncrement;column:_id" json:"-"`
	StoreID   string         `gorm:"uniqueIndex;not null;column:store_id;size:32" json:"id"`
	AmapPOIID *string        `gorm:"column:amap_poi_id;size:64" json:"amap_poi_id,omitempty"`
	Name      string         `gorm:"not null;column:name;size:128" json:"name"`
	City      string         `gorm:"column:city;size:64" json:"city"`
	Address   string         `gorm:"column:address;size:255" json:"address"`
	Cuisine   string         `gorm:"column:cuisine;size:64" json:"cuisine"`
	Rating    string         `gorm:"column:rating;size:16" json:"rating,omitempty"`
	Cost      string         `gorm:"column:cost;size:32" json:"cost,omitempty"`
	Latitude  *float64       `gorm:"column:latitude" json:"latitude,omitempty"`
	Longitude *float64       `gorm:"column:longitude" json:"longitude,omitempty"`
	Dishes    StoreDishSlice `gorm:"type:jsonb;default:'[]';column:dishes" json:"dishes"`
	CreatedAt time.Time      `gorm:"not null;column:created_at" json:"created_at"`
	UpdatedAt time.Time      `gorm:"not null;column:updated_at" json:"updated_at"`
}

func (Store) TableName() string {
	return "t_store"
}

// UserStore 用户想吃/收藏门店（与 t_favorite 同构）。
type UserStore struct {
	ID        uint      `gorm:"primaryKey;autoIncrement;column:_id" json:"-"`
	UserID    string    `gorm:"not null;index;column:user_id;size:64" json:"-"`
	StoreID   string    `gorm:"not null;index;column:store_id;size:32" json:"store_id"`
	Status    string    `gorm:"not null;default:'want';column:status;size:20" json:"status"`
	Notes     string    `gorm:"type:text;column:notes" json:"notes,omitempty"`
	CreatedAt time.Time `gorm:"not null;column:created_at" json:"created_at"`
	UpdatedAt time.Time `gorm:"not null;column:updated_at" json:"updated_at"`

	Store *Store `gorm:"foreignKey:StoreID;references:StoreID" json:"store,omitempty"`
}

func (UserStore) TableName() string {
	return "t_user_store"
}
