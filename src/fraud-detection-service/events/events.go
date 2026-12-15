// Package events defines the JSON messages on EasyTrade's Kafka topics.
//
// TradeEvent is published by broker-service to the trades topic; ScoreEvent is published
// by this service to the fraud scores topic. Both carry a schemaVersion so consumers can
// detect changes. See the service README for the full schemas.
package events

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// TradeSchemaVersion is the trade event version this service understands.
const TradeSchemaVersion = 1

// ScoreSchemaVersion is the version of the score events this service publishes.
const ScoreSchemaVersion = 1

// TradeEvent is one quick buy or sell processed by broker-service, successful or not.
type TradeEvent struct {
	SchemaVersion int        `json:"schemaVersion"`
	TradeID       *uuid.UUID `json:"tradeId"`
	AccountID     uuid.UUID  `json:"accountId"`
	InstrumentID  uuid.UUID  `json:"instrumentId"`
	Direction     string     `json:"direction"`
	Quantity      float64    `json:"quantity"`
	Price         float64    `json:"price"`
	Succeeded     bool       `json:"succeeded"`
	FailureReason *string    `json:"failureReason"`
	Timestamp     time.Time  `json:"timestamp"`
}

// ParseTradeEvent decodes and validates a trade event.
func ParseTradeEvent(data []byte) (TradeEvent, error) {
	var e TradeEvent
	if err := json.Unmarshal(data, &e); err != nil {
		return TradeEvent{}, fmt.Errorf("decode trade event: %w", err)
	}
	if e.SchemaVersion != TradeSchemaVersion {
		return TradeEvent{}, fmt.Errorf("unsupported trade event schemaVersion %d", e.SchemaVersion)
	}
	if e.Direction != "buy" && e.Direction != "sell" {
		return TradeEvent{}, fmt.Errorf("unknown trade direction %q", e.Direction)
	}
	if e.AccountID == uuid.Nil || e.InstrumentID == uuid.Nil {
		return TradeEvent{}, fmt.Errorf("trade event is missing accountId or instrumentId")
	}
	if e.Timestamp.IsZero() {
		return TradeEvent{}, fmt.Errorf("trade event is missing timestamp")
	}
	return e, nil
}

// ScoreEvent is the fraud score for one trade event.
type ScoreEvent struct {
	SchemaVersion  int        `json:"schemaVersion"`
	TradeID        *uuid.UUID `json:"tradeId"`
	AccountID      uuid.UUID  `json:"accountId"`
	InstrumentID   uuid.UUID  `json:"instrumentId"`
	Direction      string     `json:"direction"`
	Succeeded      bool       `json:"succeeded"`
	Score          float32    `json:"score"`
	Model          string     `json:"model"`
	Features       []float32  `json:"features"`
	TradeTimestamp time.Time  `json:"tradeTimestamp"`
	ScoredAt       time.Time  `json:"scoredAt"`
}

// Key is the Kafka message key for both topics: the account ID, so each account's
// events stay in order on one partition.
func Key(accountID uuid.UUID) []byte {
	return []byte(accountID.String())
}
