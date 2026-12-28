namespace EasyTrade.BrokerService.Helpers
{
    public static class Constants
    {
        public const string PricingServiceAddress = "PRICING_SERVICE_ADDRESS";
        public const string DbAdapterAddress = "DB_ADAPTER_ADDRESS";
        public const string FeatureFlagServiceAddress = "FEATURE_FLAG_SERVICE_ADDRESS";
        public const string HighCpuUsageRequestDelayMs = "HIGH_CPU_USAGE_REQUEST_DELAY_MS";
        public const string HighCpuUsageConcurrency = "HIGH_CPU_USAGE_CONCURRENCY";
        public const string FeatureFlagCacheDurationS = "FEATURE_FLAG_CACHE_DURATION_S";
        public static readonly Guid OwnerId = Guid.Parse("a0000000-0000-4000-8000-000000000000");

        public const string InvalidAccountId = "-1";
        public const string DbNotResponding = "db_not_responding";
        public const string HighCpuUsage = "high_cpu_usage";
        public const string CreditCardValidation = "credit_card_validation";
        public const string MainframeServiceAddress = "MAINFRAME_SERVICE_ADDRESS";
        public const string EnableFraudDetection = "ENABLE_FRAUD_DETECTION";
        public const string TritonFraudUrl = "TRITON_FRAUD_URL";
        public const string FraudPreprocessing = "FRAUD_PREPROCESSING";
        public const string KafkaBootstrapServers = "KAFKA_BOOTSTRAP_SERVERS";
        public const string KafkaTradesTopic = "KAFKA_TRADES_TOPIC";
        public const string KafkaLingerMs = "KAFKA_LINGER_MS";
        public const string BuildVersion = "BuildVersion";
        public const string BuildDate = "BuildDate";
        public const string BuildCommit = "BuildCommit";
    }
}
