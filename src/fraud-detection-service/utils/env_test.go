package utils

import (
	"reflect"
	"testing"
)

func env(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func TestLoadConfig_RequiredOnly_UsesDefaults(t *testing.T) {
	cfg, err := LoadConfig(env(map[string]string{
		KafkaBootstrapServers: "kafka.confluent.svc.cluster.local:9071",
		TritonFraudURL:        "http://svc-triton-accelerated:8000/v2/models/fraud_ensemble/infer",
	}))
	if err != nil {
		t.Fatal(err)
	}
	want := Config{
		BootstrapServers: []string{"kafka.confluent.svc.cluster.local:9071"},
		TradesTopic:      "easytrade.trades",
		ScoresTopic:      "easytrade.fraud-scores",
		ConsumerGroup:    "fraud-detection-service",
		TritonURL:        "http://svc-triton-accelerated:8000/v2/models/fraud_ensemble/infer",
		Preprocessing:    "triton",
	}
	if !reflect.DeepEqual(cfg, want) {
		t.Errorf("LoadConfig = %+v\nwant %+v", cfg, want)
	}
}

func TestLoadConfig_SeveralBootstrapServers_SplitsAndTrims(t *testing.T) {
	cfg, err := LoadConfig(env(map[string]string{
		KafkaBootstrapServers: " a:9092, b:9092 ,",
		TritonFraudURL:        "http://triton",
		KafkaStartOffset:      "EARLIEST",
	}))
	if err != nil || !reflect.DeepEqual(cfg.BootstrapServers, []string{"a:9092", "b:9092"}) || !cfg.StartFromEarliest {
		t.Errorf("LoadConfig = %+v, %v", cfg, err)
	}
}

func TestLoadConfig_MissingOrInvalid_ReturnsError(t *testing.T) {
	cases := map[string]map[string]string{
		"no bootstrap": {TritonFraudURL: "http://triton"},
		"no triton":    {KafkaBootstrapServers: "a:9092"},
		"bad offset":   {KafkaBootstrapServers: "a:9092", TritonFraudURL: "http://triton", KafkaStartOffset: "middle"},
	}
	for name, values := range cases {
		if _, err := LoadConfig(env(values)); err == nil {
			t.Errorf("%s: LoadConfig returned no error", name)
		}
	}
}
