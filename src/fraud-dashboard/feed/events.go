// Package feed reads EasyTrade's trade and fraud score topics and keeps the recent trades,
// each joined to its score, for the dashboard.
package feed

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// schemaVersion is the version of both topics' messages that the dashboard understands.
const schemaVersion = 1

// TradeEvent is a message on the trades topic, published by broker-service for every
// quick buy or sell, successful or not.
type TradeEvent struct {
	SchemaVersion int       `json:"schemaVersion"`
	TradeID       *string   `json:"tradeId"`
	AccountID     string    `json:"accountId"`
	InstrumentID  string    `json:"instrumentId"`
	Direction     string    `json:"direction"`
	Quantity      float64   `json:"quantity"`
	Price         float64   `json:"price"`
	Succeeded     bool      `json:"succeeded"`
	FailureReason *string   `json:"failureReason"`
	Timestamp     time.Time `json:"timestamp"`
}

// ScoreEvent is a message on the fraud scores topic, published by fraud-detection-service
// for every trade event it scores.
type ScoreEvent struct {
	SchemaVersion  int       `json:"schemaVersion"`
	TradeID        *string   `json:"tradeId"`
	AccountID      string    `json:"accountId"`
	InstrumentID   string    `json:"instrumentId"`
	Direction      string    `json:"direction"`
	Succeeded      bool      `json:"succeeded"`
	Score          float64   `json:"score"`
	Model          string    `json:"model"`
	TradeTimestamp time.Time `json:"tradeTimestamp"`
	ScoredAt       time.Time `json:"scoredAt"`
}

// ParseTrade decodes and checks a trades topic message.
func ParseTrade(data []byte) (TradeEvent, error) {
	var e TradeEvent
	if err := json.Unmarshal(data, &e); err != nil {
		return TradeEvent{}, fmt.Errorf("decode trade event: %w", err)
	}
	if err := check(e.SchemaVersion, e.AccountID, e.InstrumentID, e.Direction, e.Timestamp); err != nil {
		return TradeEvent{}, fmt.Errorf("trade event: %w", err)
	}
	return e, nil
}

// ParseScore decodes and checks a fraud scores topic message.
func ParseScore(data []byte) (ScoreEvent, error) {
	var e ScoreEvent
	if err := json.Unmarshal(data, &e); err != nil {
		return ScoreEvent{}, fmt.Errorf("decode score event: %w", err)
	}
	if err := check(e.SchemaVersion, e.AccountID, e.InstrumentID, e.Direction, e.TradeTimestamp); err != nil {
		return ScoreEvent{}, fmt.Errorf("score event: %w", err)
	}
	if e.Score < 0 || e.Score > 1 {
		return ScoreEvent{}, fmt.Errorf("score event: score %v is outside 0..1", e.Score)
	}
	return e, nil
}

func check(version int, accountID, instrumentID, direction string, at time.Time) error {
	switch {
	case version != schemaVersion:
		return fmt.Errorf("unsupported schemaVersion %d", version)
	case strings.TrimSpace(accountID) == "" || strings.TrimSpace(instrumentID) == "":
		return fmt.Errorf("missing accountId or instrumentId")
	case direction != "buy" && direction != "sell":
		return fmt.Errorf("unknown direction %q", direction)
	case at.IsZero():
		return fmt.Errorf("missing timestamp")
	}
	return nil
}

// tradeKey identifies one trade attempt in both topics. A score event repeats its trade's
// account, instrument, direction and timestamp, so this joins the two even for failed
// trades, which have no tradeId.
func tradeKey(accountID, instrumentID, direction string, at time.Time) string {
	return fmt.Sprintf("%s|%s|%s|%d", strings.ToLower(accountID), strings.ToLower(instrumentID), direction, at.UnixNano())
}
