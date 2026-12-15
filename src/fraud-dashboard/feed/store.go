package feed

import (
	"sort"
	"sync"
	"time"
)

// maxRows caps how many trades the store keeps, whatever the history window.
const maxRows = 20000

// subscriberBuffer is how many updates a dashboard page can fall behind before the store
// drops it. The page then reconnects and starts again from a fresh snapshot.
const subscriberBuffer = 512

// Row is one trade attempt as the dashboard shows it: the trade from the trades topic,
// joined to its score from the fraud scores topic. Either half can arrive first, so the
// fields of the half not seen yet are empty.
type Row struct {
	Key           string     `json:"key"`
	TradeID       *string    `json:"tradeId"`
	AccountID     string     `json:"accountId"`
	InstrumentID  string     `json:"instrumentId"`
	Direction     string     `json:"direction"`
	Succeeded     bool       `json:"succeeded"`
	TradeTime     time.Time  `json:"tradeTime"`
	Traded        bool       `json:"traded"` // the trade event has been seen
	Quantity      float64    `json:"quantity"`
	Price         float64    `json:"price"`
	FailureReason *string    `json:"failureReason"`
	TradeSource   *Source    `json:"tradeSource"`
	Score         *float64   `json:"score"` // nil until the score event is seen
	Model         string     `json:"model"`
	ScoredAt      *time.Time `json:"scoredAt"`
	ScoreSource   *Source    `json:"scoreSource"`
}

// Source is where on Kafka a message came from.
type Source struct {
	Topic     string `json:"topic"`
	Partition int32  `json:"partition"`
	Offset    int64  `json:"offset"`
}

// Snapshot is everything a new dashboard page needs to draw itself.
type Snapshot struct {
	Rows          []Row     `json:"rows"`
	Since         time.Time `json:"since"`
	FlagThreshold float64   `json:"flagThreshold"`
	TradesTopic   string    `json:"tradesTopic"`
	ScoresTopic   string    `json:"scoresTopic"`
	Bootstrap     []string  `json:"bootstrap"`
}

// Settings describe the store and are passed through to the page.
type Settings struct {
	History       time.Duration
	FlagThreshold float64
	TradesTopic   string
	ScoresTopic   string
	Bootstrap     []string
}

// Store keeps the trades of the last History, joined to their scores, and sends each
// change to the dashboard pages that are open.
type Store struct {
	settings Settings
	now      func() time.Time

	mu          sync.Mutex
	rows        map[string]*Row
	subscribers map[chan Row]struct{}
	lastPrune   time.Time
}

// NewStore returns an empty store.
func NewStore(settings Settings) *Store {
	return &Store{
		settings:    settings,
		now:         time.Now,
		rows:        map[string]*Row{},
		subscribers: map[chan Row]struct{}{},
	}
}

// ApplyTrade records a trade event. It reports false if the trade is older than the
// history window and was ignored.
func (s *Store) ApplyTrade(e TradeEvent, src Source) bool {
	return s.apply(e.AccountID, e.InstrumentID, e.Direction, e.Timestamp, func(r *Row) {
		r.TradeID = e.TradeID
		r.Succeeded = e.Succeeded
		r.Traded = true
		r.Quantity = e.Quantity
		r.Price = e.Price
		r.FailureReason = e.FailureReason
		r.TradeSource = &src
	})
}

// ApplyScore records a score event. It reports false if its trade is older than the
// history window and was ignored.
func (s *Store) ApplyScore(e ScoreEvent, src Source) bool {
	return s.apply(e.AccountID, e.InstrumentID, e.Direction, e.TradeTimestamp, func(r *Row) {
		if r.TradeID == nil {
			r.TradeID = e.TradeID
		}
		if !r.Traded {
			r.Succeeded = e.Succeeded
		}
		score, scoredAt := e.Score, e.ScoredAt
		r.Score = &score
		r.Model = e.Model
		r.ScoredAt = &scoredAt
		r.ScoreSource = &src
	})
}

func (s *Store) apply(accountID, instrumentID, direction string, at time.Time, update func(*Row)) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now()
	if at.Before(now.Add(-s.settings.History)) {
		return false
	}

	key := tradeKey(accountID, instrumentID, direction, at)
	row, ok := s.rows[key]
	if !ok {
		row = &Row{Key: key, AccountID: accountID, InstrumentID: instrumentID, Direction: direction, TradeTime: at.UTC()}
		s.rows[key] = row
	}
	update(row)
	s.prune(now)

	for ch := range s.subscribers {
		select {
		case ch <- *row:
		default:
			// The page has fallen behind. Drop it; it reconnects with a fresh snapshot.
			delete(s.subscribers, ch)
			close(ch)
		}
	}
	return true
}

// prune drops trades older than the history window, at most every 10 seconds, and the
// oldest trades beyond maxRows. Called with mu held.
func (s *Store) prune(now time.Time) {
	if len(s.rows) <= maxRows && now.Sub(s.lastPrune) < 10*time.Second {
		return
	}
	s.lastPrune = now
	cutoff := now.Add(-s.settings.History)
	for k, r := range s.rows {
		if r.TradeTime.Before(cutoff) {
			delete(s.rows, k)
		}
	}
	if extra := len(s.rows) - maxRows; extra > 0 {
		for _, r := range s.sortedRows()[:extra] {
			delete(s.rows, r.Key)
		}
	}
}

// sortedRows returns copies of the rows, oldest trade first. Called with mu held.
func (s *Store) sortedRows() []Row {
	rows := make([]Row, 0, len(s.rows))
	for _, r := range s.rows {
		rows = append(rows, *r)
	}
	sort.Slice(rows, func(i, j int) bool {
		if !rows[i].TradeTime.Equal(rows[j].TradeTime) {
			return rows[i].TradeTime.Before(rows[j].TradeTime)
		}
		return rows[i].Key < rows[j].Key
	})
	return rows
}

// Subscribe returns a snapshot of the store and a channel that receives every row that
// changes after it. The channel is closed if the subscriber falls behind. Call the
// returned function to unsubscribe.
func (s *Store) Subscribe() (Snapshot, <-chan Row, func()) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now()
	cutoff := now.Add(-s.settings.History)
	rows := s.sortedRows()
	first := sort.Search(len(rows), func(i int) bool { return !rows[i].TradeTime.Before(cutoff) })

	ch := make(chan Row, subscriberBuffer)
	s.subscribers[ch] = struct{}{}
	unsubscribe := func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if _, ok := s.subscribers[ch]; ok {
			delete(s.subscribers, ch)
			close(ch)
		}
	}

	return Snapshot{
		Rows:          rows[first:],
		Since:         cutoff.UTC(),
		FlagThreshold: s.settings.FlagThreshold,
		TradesTopic:   s.settings.TradesTopic,
		ScoresTopic:   s.settings.ScoresTopic,
		Bootstrap:     s.settings.Bootstrap,
	}, ch, unsubscribe
}
