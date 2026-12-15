using EasyTrade.BrokerService.Entities.Trades.Events;

namespace EasyTrade.BrokerService.Test.Fakes;

/// <summary>Records the trade events it is asked to publish.</summary>
public class FakeTradeEventPublisher : ITradeEventPublisher
{
    public List<TradeEvent> Published { get; } = [];

    public void Publish(TradeEvent tradeEvent) => Published.Add(tradeEvent);
}
