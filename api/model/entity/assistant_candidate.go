package entity

import (
	"encoding/json"
)

// AssistantCandidate 固定候选图，应用结果与草稿一同提交。
type AssistantCandidate struct {
	Project string          `gorm:"column:project;primaryKey"`
	ID      string          `gorm:"column:id;primaryKey"`
	TurnID  string          `gorm:"column:turn_id;not null"`
	State   string          `gorm:"column:state;not null"`
	Graph   json.RawMessage `gorm:"column:graph;type:jsonb;not null"`
	Result  json.RawMessage `gorm:"column:result;type:jsonb"`
	Turn    *AssistantTurn  `gorm:"belongsTo:1;foreignKey:Project,TurnID;references:Project,ID;constraint:pilas_assistant_turn_fk"`
}

// TableName 返回 pilas_assistant_candidates 表名。
func (AssistantCandidate) TableName() string {
	return "pilas_assistant_candidates"
}
