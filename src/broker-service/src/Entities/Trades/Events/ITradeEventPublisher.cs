namespace EasyTrade.BrokerService.Entities.Trades.Events;

public interface ITradeEventPublisher
{
    /// <summary>
    /// Queues the event for delivery and returns at once. Never throws: a trade must
    /// not fail or slow down because the event pipeline is unavailable.
    /// </summary>
    void Publish(TradeEvent tradeEvent);
}
