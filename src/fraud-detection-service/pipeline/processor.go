// Package pipeline scores trade events from Kafka and publishes the scores back to Kafka.
package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"dynatrace.com/easytrade/fraud-detection-service/events"
	"dynatrace.com/easytrade/fraud-detection-service/fraud"
)

// Scorer scores one trade's model inputs.
type Scorer interface {
	Score(ctx context.Context, f fraud.Features) (float32, error)
	Model() string
}

// Publisher sends a message to the fraud scores topic.
type Publisher interface {
	Publish(ctx context.Context, key, value []byte) error
}

// Processor turns one trade event into one score event.
type Processor struct {
	scorer    Scorer
	publisher Publisher
	now       func() time.Time
}

// NewProcessor returns a Processor that scores with scorer and publishes with publisher.
func NewProcessor(scorer Scorer, publisher Publisher) *Processor {
	return &Processor{scorer: scorer, publisher: publisher, now: time.Now}
}

// Process scores the trade event in value and publishes the result. It returns the
// published score event. A malformed event returns a *BadEventError: retrying it can't
// help, so the caller should skip it.
func (p *Processor) Process(ctx context.Context, value []byte) (events.ScoreEvent, error) {
	trade, err := events.ParseTradeEvent(value)
	if err != nil {
		return events.ScoreEvent{}, &BadEventError{err}
	}

	features := fraud.ForTrade(
		trade.AccountID, trade.InstrumentID,
		trade.Quantity, trade.Price,
		trade.Direction == "buy", trade.Succeeded,
		trade.Timestamp,
	)

	score, err := p.scorer.Score(ctx, features)
	if err != nil {
		return events.ScoreEvent{}, fmt.Errorf("score trade: %w", err)
	}

	result := events.ScoreEvent{
		SchemaVersion:  events.ScoreSchemaVersion,
		TradeID:        trade.TradeID,
		AccountID:      trade.AccountID,
		InstrumentID:   trade.InstrumentID,
		Direction:      trade.Direction,
		Succeeded:      trade.Succeeded,
		Score:          score,
		Model:          p.scorer.Model(),
		Features:       features[:],
		TradeTimestamp: trade.Timestamp,
		ScoredAt:       p.now().UTC(),
	}

	payload, err := json.Marshal(result)
	if err != nil {
		return events.ScoreEvent{}, fmt.Errorf("encode score event: %w", err)
	}
	if err := p.publisher.Publish(ctx, events.Key(trade.AccountID), payload); err != nil {
		return events.ScoreEvent{}, fmt.Errorf("publish score event: %w", err)
	}
	return result, nil
}

// BadEventError means a message on the trades topic isn't a valid trade event.
type BadEventError struct{ Err error }

func (e *BadEventError) Error() string { return e.Err.Error() }
func (e *BadEventError) Unwrap() error { return e.Err }
