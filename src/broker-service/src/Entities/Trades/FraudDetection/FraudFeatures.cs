namespace EasyTrade.BrokerService.Entities.Trades.FraudDetection;

/// <summary>
/// The nine raw inputs of the fraud detection model, in the order it was trained on
/// (fraud-detection/training/trade_data.csv on the main branch).
/// </summary>
public record FraudFeatures(
    float AccountId,
    float InstrumentId,
    float Success,
    float Quantity,
    float Price,
    float TotalValue,
    float HourOfDay,
    float DayOfWeek,
    float IsBuy
)
{
    // The model was trained on integer account and instrument IDs from 1 to 9.
    private const int TrainedIdCount = 9;

    public static FraudFeatures ForQuickTrade(
        Guid accountId,
        Guid instrumentId,
        decimal quantity,
        decimal price,
        bool isBuy,
        DateTimeOffset timestamp
    )
    {
        var utc = timestamp.UtcDateTime;
        return new FraudFeatures(
            MapId(accountId),
            MapId(instrumentId),
            Success: 1f,
            (float)quantity,
            (float)price,
            (float)(quantity * price),
            utc.Hour,
            (float)utc.DayOfWeek,
            isBuy ? 1f : 0f
        );
    }

    public float[] ToArray() =>
        [
            AccountId, InstrumentId, Success, Quantity, Price,
            TotalValue, HourOfDay, DayOfWeek, IsBuy,
        ];

    /// <summary>
    /// EasyTrade 2.0 identifies accounts and instruments by GUID, but the model was trained
    /// on integer IDs from 1 to 9. Map each GUID to a stable number in that range, so the
    /// same account or instrument always gets the same input and stays within what the
    /// model saw in training.
    /// </summary>
    public static float MapId(Guid id)
    {
        var bytes = id.ToByteArray();
        var hash = 17;
        foreach (var b in bytes)
        {
            hash = unchecked((hash * 31) + b);
        }
        return (float)((uint)hash % TrainedIdCount) + 1;
    }
}
