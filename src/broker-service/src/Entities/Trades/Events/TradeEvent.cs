using System.Text.Encodings.Web;
using System.Text.Json;
using System.Text.Json.Serialization;

namespace EasyTrade.BrokerService.Entities.Trades.Events;

/// <summary>
/// One quick buy or sell, published to the trades Kafka topic after broker-service has
/// processed it. Consumers (fraud-detection-service, and any future service) read it as
/// JSON; see src/fraud-detection-service/README.md for the schema.
/// </summary>
public record TradeEvent(
    int SchemaVersion,
    Guid? TradeId,
    Guid AccountId,
    Guid InstrumentId,
    string Direction,
    decimal Quantity,
    decimal Price,
    bool Succeeded,
    string? FailureReason,
    DateTimeOffset Timestamp
)
{
    public const int CurrentSchemaVersion = 1;

    private static readonly JsonSerializerOptions JsonOptions = new()
    {
        PropertyNamingPolicy = JsonNamingPolicy.CamelCase,
        DefaultIgnoreCondition = JsonIgnoreCondition.Never,
        // The payload goes to Kafka, not into HTML: keep '+' in timestamps as is.
        Encoder = JavaScriptEncoder.UnsafeRelaxedJsonEscaping,
    };

    public static TradeEvent Executed(Trade trade) =>
        new(
            CurrentSchemaVersion,
            trade.Id,
            trade.AccountId,
            trade.InstrumentId,
            trade.Direction,
            trade.Quantity,
            trade.EntryPrice,
            Succeeded: true,
            FailureReason: null,
            trade.TimestampOpen.ToUniversalTime()
        );

    public static TradeEvent Failed(
        Guid accountId,
        Guid instrumentId,
        string direction,
        decimal quantity,
        decimal price,
        string failureReason,
        DateTimeOffset timestamp
    ) =>
        new(
            CurrentSchemaVersion,
            TradeId: null,
            accountId,
            instrumentId,
            direction,
            quantity,
            price,
            Succeeded: false,
            failureReason,
            timestamp.ToUniversalTime()
        );

    /// <summary>Kafka message key: keeps each account's trades in order on one partition.</summary>
    [JsonIgnore]
    public string Key => AccountId.ToString();

    public string ToJson() => JsonSerializer.Serialize(this, JsonOptions);
}
