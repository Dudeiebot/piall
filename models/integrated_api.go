package models

import (
	"time"

	"gorm.io/gorm"
)

type IntegratedApi struct {
	gorm.Model
	Id           string `gorm:"primaryKey; default:uuid_generate_v4()"`
	Name         string
	Url          string
	Status       string
	LastCheckAt  time.Time
	ResponseTime int
	HealthChecks []HealthCheck `gorm:"foreignKey:ApiId;constraint:OnUpdate:CASCADE,OnDelete:SET NULL;"`
	Incidents    []Incident    `gorm:"foreignKey:ApiId;constraint:OnUpdate:CASCADE,OnDelete:SET NULL;"`
}

type HealthCheck struct {
	gorm.Model
	Id           string `gorm:"primaryKey; default:uuid_generate_v4()"`
	ApiId        string
	Api          IntegratedApi `gorm:"foreignKey:ApiId;references:Id"`
	Status       string
	ResponseTime int
	CheckedAt    time.Time
	ErrorMessage string
}

type Incident struct {
	gorm.Model
	Id         string `gorm:"primaryKey; default:uuid_generate_v4()"`
	ApiId      string
	Api        IntegratedApi `gorm:"foreignKey:ApiId;references:Id"` // i can pick up all the datas from APi from incident response without joining
	CreatedAt  time.Time
	ResolvedAt *time.Time
	Duration   *int
}

func (i *Incident) Resolved() bool {
	if i.ResolvedAt != nil {
		return !i.ResolvedAt.IsZero()
	}
	return false
}
