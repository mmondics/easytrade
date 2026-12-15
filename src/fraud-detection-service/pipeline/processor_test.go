package pipeline

import (
	"context"
	"errors"
	"testing"
	"time"

	"dynatrace.com/easytrade/fraud-detection-service/fraud"
)

type fakeScorer struct {
	score float32
	err   error
	got   []fraud.Features
}

func (s *fakeScorer) Score(_ context.Context, f fraud.Features) (float32, error) {
	s.got = append(s.got, f)
	return s.score, s.err
}

func (s *fakeScorer) Model() string { return "fraud_ensemble" }

type message struct{ key, value string }

type fakePublisher struct{ sent []message }

func (p *fakePublisher) Publish(_ context.Context, key, value []byte) error {
	p.sent = append(p.sent, message{string(key), string(value)})
	return nil
}

// The event broker-service publishes, byte for byte (see TradeEventTests in broker-service).
const buyEvent = `{"schemaVersion":1,"tradeId":"d0000000-0000-4000-8000-000000000009","accountId":"b2e7414c-4475-44c6-a509-2b65d2ac8619","instrumentId":"c0000000-0000-4000-8000-000000000001","direction":"buy","quantity":2,"price":149.99232,"succeeded":true,"failureReason":null,"timestamp":"2026-12-15T16:57:01+00:00"}`

func newTestProcessor(scorer *fakeScorer, publisher *fakePublisher) *Processor {
	p := NewProcessor(scorer, publisher)
	p.now = func() time.Time { return time.Date(2026, 12, 15, 16, 57, 2, 0, time.UTC) }
	return p
}

func TestProcess_BrokerServiceBuyEvent_PublishesScoreEvent(t *testing.T) {
	scorer := &fakeScorer{score: 0.28076172}
	publisher := &fakePublisher{}

	if _, err := newTestProcessor(scorer, publisher).Process(context.Background(), []byte(buyEvent)); err != nil {
		t.Fatal(err)
	}

	want := message{
		key:   "b2e7414c-4475-44c6-a509-2b65d2ac8619",
		value: `{"schemaVersion":1,"tradeId":"d0000000-0000-4000-8000-000000000009","accountId":"b2e7414c-4475-44c6-a509-2b65d2ac8619","instrumentId":"c0000000-0000-4000-8000-000000000001","direction":"buy","succeeded":true,"score":0.28076172,"model":"fraud_ensemble","features":[7,1,1,2,149.99232,299.98465,16,2,1],"tradeTimestamp":"2026-12-15T16:57:01Z","scoredAt":"2026-12-15T16:57:02Z"}`,
	}
	if len(publisher.sent) != 1 || publisher.sent[0] != want {
		t.Errorf("published %+v\nwant %+v", publisher.sent, want)
	}
}

func TestProcess_FailedTradeEvent_ScoresAsUnsuccessful(t *testing.T) {
	failed := `{"schemaVersion":1,"tradeId":null,"accountId":"b2e7414c-4475-44c6-a509-2b65d2ac8619","instrumentId":"c0000000-0000-4000-8000-000000000001","direction":"sell","quantity":100,"price":10,"succeeded":false,"failureReason":"NotEnoughAssetsException","timestamp":"2026-12-15T16:57:01+00:00"}`
	scorer := &fakeScorer{score: 0.9}

	result, err := newTestProcessor(scorer, &fakePublisher{}).Process(context.Background(), []byte(failed))

	if err != nil || result.TradeID != nil || scorer.got[0][fraud.Succeeded] != 0 || scorer.got[0][fraud.IsBuy] != 0 {
		t.Errorf("result %+v, features %v, err %v: want no trade ID, succeeded 0, isBuy 0", result, scorer.got, err)
	}
}

func TestProcess_MalformedEvent_ReturnsBadEventErrorWithoutScoring(t *testing.T) {
	scorer := &fakeScorer{}
	publisher := &fakePublisher{}

	_, err := newTestProcessor(scorer, publisher).Process(context.Background(), []byte(`{"schemaVersion":2}`))

	var bad *BadEventError
	if !errors.As(err, &bad) || len(scorer.got) != 0 || len(publisher.sent) != 0 {
		t.Errorf("err %v, scored %d, published %d: want BadEventError and nothing scored or published", err, len(scorer.got), len(publisher.sent))
	}
}

func TestProcess_ScorerFails_PublishesNothing(t *testing.T) {
	publisher := &fakePublisher{}

	_, err := newTestProcessor(&fakeScorer{err: errors.New("triton down")}, publisher).Process(context.Background(), []byte(buyEvent))

	var bad *BadEventError
	if err == nil || errors.As(err, &bad) || len(publisher.sent) != 0 {
		t.Errorf("err %v, published %d: want a retryable error and nothing published", err, len(publisher.sent))
	}
}
