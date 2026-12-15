package feed

import (
	"testing"
	"time"
)

var now = time.Date(2026, 12, 15, 17, 0, 0, 0, time.UTC)

const (
	account    = "b2e7414c-4475-44c6-a509-2b65d2ac8619"
	instrument = "c0000000-0000-4000-8000-000000000001"
)

// Messages as broker-service and fraud-detection-service write them. broker-service
// (.NET) writes 7 fractional digits and an offset; fraud-detection-service (Go) writes
// the same instant as RFC 3339 in UTC.
const (
	tradeJSON = `{"schemaVersion":1,"tradeId":"d0000000-0000-4000-8000-000000000009","accountId":"` + account + `","instrumentId":"` + instrument + `","direction":"buy","quantity":2,"price":149.99,"succeeded":true,"failureReason":null,"timestamp":"2026-12-15T16:57:01.1234567+00:00"}`
	scoreJSON = `{"schemaVersion":1,"tradeId":"d0000000-0000-4000-8000-000000000009","accountId":"` + account + `","instrumentId":"` + instrument + `","direction":"buy","succeeded":true,"score":0.26464844,"model":"fraud_ensemble","features":[7,1,1,2,149.99,299.98,16,2,1],"tradeTimestamp":"2026-12-15T16:57:01.1234567Z","scoredAt":"2026-12-15T16:57:01.25Z"}`

	failedTradeJSON = `{"schemaVersion":1,"tradeId":null,"accountId":"` + account + `","instrumentId":"` + instrument + `","direction":"buy","quantity":999999,"price":145.79,"succeeded":false,"failureReason":"InvalidOperationException","timestamp":"2026-12-15T16:58:00+00:00"}`
	failedScoreJSON = `{"schemaVersion":1,"tradeId":null,"accountId":"` + account + `","instrumentId":"` + instrument + `","direction":"buy","succeeded":false,"score":1,"model":"fraud_ensemble","features":[],"tradeTimestamp":"2026-12-15T16:58:00Z","scoredAt":"2026-12-15T16:58:00.2Z"}`
)

func newTestStore() *Store {
	s := NewStore(Settings{History: time.Hour, FlagThreshold: 0.7, TradesTopic: "easytrade.trades", ScoresTopic: "easytrade.fraud-scores"})
	s.now = func() time.Time { return now }
	return s
}

func mustTrade(t *testing.T, data string) TradeEvent {
	t.Helper()
	e, err := ParseTrade([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func mustScore(t *testing.T, data string) ScoreEvent {
	t.Helper()
	e, err := ParseScore([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func snapshotRows(s *Store) []Row {
	snap, _, unsubscribe := s.Subscribe()
	unsubscribe()
	return snap.Rows
}

func TestStore_TradeThenScore_JoinsIntoOneRow(t *testing.T) {
	s := newTestStore()
	s.ApplyTrade(mustTrade(t, tradeJSON), Source{Topic: "easytrade.trades", Partition: 2, Offset: 3})
	s.ApplyScore(mustScore(t, scoreJSON), Source{Topic: "easytrade.fraud-scores", Partition: 2, Offset: 3})

	rows := snapshotRows(s)
	if len(rows) != 1 || !rows[0].Traded || rows[0].Score == nil || *rows[0].Score != 0.26464844 || rows[0].Quantity != 2 {
		t.Fatalf("want one joined row, got %+v", rows)
	}
}

func TestStore_ScoreBeforeTrade_JoinsIntoOneRow(t *testing.T) {
	s := newTestStore()
	s.ApplyScore(mustScore(t, scoreJSON), Source{})
	s.ApplyTrade(mustTrade(t, tradeJSON), Source{})

	rows := snapshotRows(s)
	if len(rows) != 1 || !rows[0].Traded || rows[0].Score == nil || rows[0].Price != 149.99 {
		t.Fatalf("want one joined row, got %+v", rows)
	}
}

func TestStore_FailedTradeWithoutTradeID_JoinsOnAccountInstrumentAndTime(t *testing.T) {
	s := newTestStore()
	s.ApplyTrade(mustTrade(t, failedTradeJSON), Source{})
	s.ApplyScore(mustScore(t, failedScoreJSON), Source{})

	rows := snapshotRows(s)
	if len(rows) != 1 || rows[0].Succeeded || rows[0].Score == nil || *rows[0].Score != 1 ||
		rows[0].FailureReason == nil || *rows[0].FailureReason != "InvalidOperationException" {
		t.Fatalf("want one failed, scored row, got %+v", rows)
	}
}

func TestStore_TradeOlderThanHistory_IsIgnored(t *testing.T) {
	s := newTestStore()
	old := mustTrade(t, tradeJSON)
	old.Timestamp = now.Add(-2 * time.Hour)

	if s.ApplyTrade(old, Source{}) || len(snapshotRows(s)) != 0 {
		t.Fatal("want the old trade ignored")
	}
}

func TestStore_Snapshot_SortsOldestFirst(t *testing.T) {
	s := newTestStore()
	s.ApplyTrade(mustTrade(t, failedTradeJSON), Source{})
	s.ApplyTrade(mustTrade(t, tradeJSON), Source{})

	rows := snapshotRows(s)
	if len(rows) != 2 || !rows[0].TradeTime.Before(rows[1].TradeTime) {
		t.Fatalf("want two rows, oldest first, got %+v", rows)
	}
}

func TestStore_Subscriber_ReceivesEachChange(t *testing.T) {
	s := newTestStore()
	_, updates, unsubscribe := s.Subscribe()
	defer unsubscribe()

	s.ApplyTrade(mustTrade(t, tradeJSON), Source{})
	s.ApplyScore(mustScore(t, scoreJSON), Source{})

	first, second := <-updates, <-updates
	if first.Key != second.Key || first.Score != nil || second.Score == nil {
		t.Fatalf("want the trade, then the same row with its score; got %+v then %+v", first, second)
	}
}

func TestStore_SlowSubscriber_IsDropped(t *testing.T) {
	s := newTestStore()
	_, updates, unsubscribe := s.Subscribe()
	defer unsubscribe()

	trade := mustTrade(t, tradeJSON)
	for i := 0; i <= subscriberBuffer; i++ {
		trade.Timestamp = now.Add(-time.Duration(i) * time.Second)
		s.ApplyTrade(trade, Source{})
	}

	received := 0
	for range updates {
		received++
	}
	if received != subscriberBuffer {
		t.Fatalf("want the channel closed after %d updates, got %d", subscriberBuffer, received)
	}
}

func TestParse_InvalidMessages_Fail(t *testing.T) {
	for name, data := range map[string]string{
		"not JSON":          `not json`,
		"wrong version":     `{"schemaVersion":2,"accountId":"a","instrumentId":"i","direction":"buy","timestamp":"2026-12-15T16:57:01Z"}`,
		"no account":        `{"schemaVersion":1,"instrumentId":"i","direction":"buy","timestamp":"2026-12-15T16:57:01Z"}`,
		"unknown direction": `{"schemaVersion":1,"accountId":"a","instrumentId":"i","direction":"hold","timestamp":"2026-12-15T16:57:01Z"}`,
		"no timestamp":      `{"schemaVersion":1,"accountId":"a","instrumentId":"i","direction":"buy"}`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseTrade([]byte(data)); err == nil {
				t.Fatal("want an error")
			}
		})
	}
}

func TestParseScore_ScoreOutsideRange_Fails(t *testing.T) {
	data := `{"schemaVersion":1,"accountId":"a","instrumentId":"i","direction":"sell","score":1.5,"tradeTimestamp":"2026-12-15T16:57:01Z"}`
	if _, err := ParseScore([]byte(data)); err == nil {
		t.Fatal("want an error")
	}
}
