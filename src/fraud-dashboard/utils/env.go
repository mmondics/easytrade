package utils

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Environment variables.
const (
	KafkaBootstrapServers = "KAFKA_BOOTSTRAP_SERVERS"
	KafkaTradesTopic      = "KAFKA_TRADES_TOPIC"
	KafkaFraudScoresTopic = "KAFKA_FRAUD_SCORES_TOPIC"
	DashboardHistory      = "DASHBOARD_HISTORY"
	FlagThreshold         = "FLAG_THRESHOLD"
)

// Config is the service's configuration, read from the environment.
type Config struct {
	BootstrapServers []string
	TradesTopic      string
	ScoresTopic      string
	// History is how far back the dashboard reads when it starts, and how long it keeps
	// a trade in memory.
	History time.Duration
	// FlagThreshold is the score at or above which the dashboard flags a trade.
	FlagThreshold float64
}

// LoadConfig reads the configuration. KAFKA_BOOTSTRAP_SERVERS is required; everything
// else has a default.
func LoadConfig(getenv func(string) string) (Config, error) {
	cfg := Config{
		TradesTopic: withDefault(getenv(KafkaTradesTopic), "easytrade.trades"),
		ScoresTopic: withDefault(getenv(KafkaFraudScoresTopic), "easytrade.fraud-scores"),
	}

	for _, s := range strings.Split(getenv(KafkaBootstrapServers), ",") {
		if s = strings.TrimSpace(s); s != "" {
			cfg.BootstrapServers = append(cfg.BootstrapServers, s)
		}
	}
	if len(cfg.BootstrapServers) == 0 {
		return Config{}, fmt.Errorf("%s is not set", KafkaBootstrapServers)
	}

	history, err := time.ParseDuration(withDefault(getenv(DashboardHistory), "1h"))
	if err != nil || history < time.Minute || history > 7*24*time.Hour {
		return Config{}, fmt.Errorf("%s must be a duration from 1m to 168h, such as 1h", DashboardHistory)
	}
	cfg.History = history

	threshold, err := strconv.ParseFloat(withDefault(getenv(FlagThreshold), "0.7"), 64)
	if err != nil || threshold <= 0 || threshold > 1 {
		return Config{}, fmt.Errorf("%s must be a number above 0 and at most 1", FlagThreshold)
	}
	cfg.FlagThreshold = threshold
	return cfg, nil
}

// Getenv is os.Getenv, for LoadConfig.
func Getenv(key string) string { return os.Getenv(key) }

func withDefault(v, def string) string {
	if v = strings.TrimSpace(v); v != "" {
		return v
	}
	return def
}
