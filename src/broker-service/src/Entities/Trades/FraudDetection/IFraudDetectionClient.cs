namespace EasyTrade.BrokerService.Entities.Trades.FraudDetection;

public interface IFraudDetectionClient
{
    /// <summary>
    /// Scores a trade with the fraud detection model on the Triton Inference Server.
    /// Returns a score from 0 (normal) to 1 (suspicious), or null when fraud detection is
    /// disabled or the server couldn't be reached. Scoring never blocks a trade.
    /// </summary>
    Task<float?> ScoreTradeAsync(FraudFeatures features);
}
