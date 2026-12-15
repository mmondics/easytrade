using EasyTrade.BrokerService.Entities.Trades.FraudDetection;

namespace EasyTrade.BrokerService.Test.Fakes;

/// <summary>Records the features it is asked to score and returns a fixed score.</summary>
public class FakeFraudDetectionClient(float? score = null) : IFraudDetectionClient
{
    private readonly float? _score = score;

    public List<FraudFeatures> ScoredFeatures { get; } = [];

    public Task<float?> ScoreTradeAsync(FraudFeatures features)
    {
        ScoredFeatures.Add(features);
        return Task.FromResult(_score);
    }
}
