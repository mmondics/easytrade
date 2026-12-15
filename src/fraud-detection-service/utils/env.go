package utils

import (
	"fmt"
	"os"
	"strings"
)

// Environment variables.
const (
	KafkaBootstrapServers = "KAFKA_BOOTSTRAP_SERVERS"
	KafkaTradesTopic      = "KAFKA_TRADES_TOPIC"
	KafkaFraudScoresTopic = "KAFKA_FRAUD_SCORES_TOPIC"
	KafkaConsumerGroup    = "KAFKA_CONSUMER_GROUP"
	KafkaStartOffset      = "KAFKA_START_OFFSET"
	TritonFraudURL        = "TRITON_FRAUD_URL"
	FraudPreprocessing    = "FRAUD_PREPROCESSING"
)

// Config is the service's configuration, read from the environment.
type Config struct {
	BootstrapServers []string
	TradesTopic      string
	ScoresTopic      string
	ConsumerGroup    string
	// StartFromEarliest: where a new consumer group starts reading. false (the default,
	// "latest") scores only trades made after the service first starts; true ("earliest")
	// also scores everything already on the topic.
	StartFromEarliest bool
	TritonURL         string
	Preprocessing     string
}

// LoadConfig reads the configuration. KAFKA_BOOTSTRAP_SERVERS and TRITON_FRAUD_URL are
// required; everything else has a default.
func LoadConfig(getenv func(string) string) (Config, error) {
	cfg := Config{
		TradesTopic:   withDefault(getenv(KafkaTradesTopic), "easytrade.trades"),
		ScoresTopic:   withDefault(getenv(KafkaFraudScoresTopic), "easytrade.fraud-scores"),
		ConsumerGroup: withDefault(getenv(KafkaConsumerGroup), "fraud-detection-service"),
		TritonURL:     strings.TrimSpace(getenv(TritonFraudURL)),
		Preprocessing: withDefault(getenv(FraudPreprocessing), "triton"),
	}

	for _, s := range strings.Split(getenv(KafkaBootstrapServers), ",") {
		if s = strings.TrimSpace(s); s != "" {
			cfg.BootstrapServers = append(cfg.BootstrapServers, s)
		}
	}
	if len(cfg.BootstrapServers) == 0 {
		return Config{}, fmt.Errorf("%s is not set", KafkaBootstrapServers)
	}
	if cfg.TritonURL == "" {
		return Config{}, fmt.Errorf("%s is not set", TritonFraudURL)
	}

	switch strings.ToLower(withDefault(getenv(KafkaStartOffset), "latest")) {
	case "latest":
	case "earliest":
		cfg.StartFromEarliest = true
	default:
		return Config{}, fmt.Errorf("%s must be \"latest\" or \"earliest\"", KafkaStartOffset)
	}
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
