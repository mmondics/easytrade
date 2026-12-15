using Confluent.Kafka;
using EasyTrade.BrokerService.Helpers;

namespace EasyTrade.BrokerService.Entities.Trades.Events;

/// <summary>
/// Publishes trade events to Kafka.
///
/// Settings (environment variables):
///   KAFKA_BOOTSTRAP_SERVERS  Kafka bootstrap address, e.g.
///                            kafka.confluent.svc.cluster.local:9071. Empty or unset turns
///                            publishing off.
///   KAFKA_TRADES_TOPIC       Topic to publish to. Default: easytrade.trades.
///
/// Confluent.Kafka wraps the native librdkafka library. Its NuGet package has none for
/// s390x, so the s390x image compiles one and puts it in the app directory as
/// librdkafka.so, where .NET finds it.
///
/// Delivery happens in the background. If Kafka is unreachable, librdkafka retries until
/// the message times out, then the failure is logged. Trades are never affected.
/// </summary>
public sealed class KafkaTradeEventPublisher : ITradeEventPublisher, IDisposable
{
    public const string DefaultTopic = "easytrade.trades";
    private static readonly TimeSpan FlushTimeout = TimeSpan.FromSeconds(5);

    private readonly ILogger _logger;
    private readonly string _topic;
    private readonly IProducer<string, string>? _producer;

    public KafkaTradeEventPublisher(
        IConfiguration configuration,
        ILogger<KafkaTradeEventPublisher> logger
    )
    {
        _logger = logger;
        _topic = configuration[Constants.KafkaTradesTopic] is { Length: > 0 } topic
            ? topic
            : DefaultTopic;

        var bootstrapServers = configuration[Constants.KafkaBootstrapServers];
        if (string.IsNullOrWhiteSpace(bootstrapServers))
        {
            _logger.LogInformation(
                "{setting} is not set; trade events will not be published",
                Constants.KafkaBootstrapServers
            );
            return;
        }

        try
        {
            _producer = new ProducerBuilder<string, string>(
                new ProducerConfig
                {
                    BootstrapServers = bootstrapServers,
                    ClientId = "broker-service",
                    // Give up on a message after 30 s instead of librdkafka's 5 min default,
                    // and cap the local queue, so an outage can't pile up memory.
                    MessageTimeoutMs = 30_000,
                    QueueBufferingMaxMessages = 100_000,
                    LingerMs = 5,
                }
            )
                .SetErrorHandler(
                    (_, error) =>
                        _logger.LogWarning("Kafka producer error: {reason}", error.Reason)
                )
                .Build();

            _logger.LogInformation(
                "Publishing trade events to Kafka topic {topic} at {bootstrapServers}",
                _topic,
                bootstrapServers
            );
        }
        catch (Exception ex)
            when (ex is DllNotFoundException or KafkaException or ArgumentException or InvalidOperationException)
        {
            // The message goes in the text too: this app's log format doesn't print exceptions.
            _logger.LogError(
                ex,
                "Could not create the Kafka producer; trade events will not be published: {error}",
                $"{ex.GetType().Name}: {ex.Message}"
            );
            _producer = null;
        }
    }

    public bool Enabled => _producer is not null;

    public void Publish(TradeEvent tradeEvent)
    {
        if (_producer is null)
        {
            return;
        }

        var message = new Message<string, string>
        {
            Key = tradeEvent.Key,
            Value = tradeEvent.ToJson(),
        };

        try
        {
            _producer.Produce(_topic, message, report => OnDelivery(report, tradeEvent));
        }
        catch (Exception ex) when (ex is ProduceException<string, string> or KafkaException)
        {
            // Thrown synchronously when the local queue is full.
            _logger.LogWarning(
                ex,
                "Could not queue trade event for account {accountId}: {error}",
                tradeEvent.AccountId,
                ex.Message
            );
        }
    }

    private void OnDelivery(DeliveryReport<string, string> report, TradeEvent tradeEvent)
    {
        if (report.Error.IsError)
        {
            _logger.LogWarning(
                "Trade event for account {accountId} was not delivered: {reason}",
                tradeEvent.AccountId,
                report.Error.Reason
            );
            return;
        }

        _logger.LogInformation(
            "📨 Published {direction} trade event {tradeId} to {topicPartitionOffset}",
            tradeEvent.Direction,
            tradeEvent.TradeId?.ToString() ?? "(failed trade)",
            report.TopicPartitionOffset
        );
    }

    public void Dispose()
    {
        if (_producer is null)
        {
            return;
        }

        try
        {
            _producer.Flush(FlushTimeout);
        }
        catch (KafkaException ex)
        {
            _logger.LogWarning(ex, "Could not flush trade events on shutdown: {error}", ex.Message);
        }
        _producer.Dispose();
    }
}
