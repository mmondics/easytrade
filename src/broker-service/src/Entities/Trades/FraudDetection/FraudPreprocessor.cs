namespace EasyTrade.BrokerService.Entities.Trades.FraudDetection;

/// <summary>
/// Standard-scales the raw features the way the model's training pipeline did, for when
/// broker-service calls the fraud_model directly instead of the fraud_ensemble (which does
/// this scaling on the Triton server).
/// </summary>
public static class FraudPreprocessor
{
    // StandardScaler parameters from training (trade_input_scaler.pkl), in feature order.
    private static readonly float[] Means =
    [
        5.0575f, 5.0436f, 0.9005f, 20.144885f, 251.337038f,
        5059.21595584f, 11.5631f, 2.9841f, 0.5069f,
    ];

    private static readonly float[] Scales =
    [
        2.5848778984702547f, 2.5933567128337742f, 0.29933217334593354f,
        20.391909516932813f, 144.15715308588247f, 6712.66162419428f,
        6.9133362705715395f, 1.9932504082528115f, 0.49995238773307205f,
    ];

    public static float[] Transform(FraudFeatures features)
    {
        var raw = features.ToArray();
        var scaled = new float[raw.Length];
        for (var i = 0; i < raw.Length; i++)
        {
            scaled[i] = (raw[i] - Means[i]) / Scales[i];
        }
        return scaled;
    }
}
