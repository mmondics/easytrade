using EasyTrade.BrokerService.Entities.Trades;
using EasyTrade.BrokerService.Entities.Trades.Events;
using EasyTrade.BrokerService.Helpers;
using Microsoft.Extensions.Configuration;
using Microsoft.Extensions.Logging;
using Moq;

namespace EasyTrade.BrokerService.Test.UnitTests;

public class TradeEventTests
{
    private static readonly Guid AccountId = Guid.Parse("b2e7414c-4475-44c6-a509-2b65d2ac8619");
    private static readonly Guid InstrumentId = Guid.Parse("c0000000-0000-4000-8000-000000000001");

    [Fact]
    public void ToJson_ExecutedTrade_ShouldMatchPublishedSchema()
    {
        // Arrange
        var tradeId = Guid.Parse("d0000000-0000-4000-8000-000000000009");
        var opened = new DateTimeOffset(2026, 12, 15, 16, 57, 1, TimeSpan.Zero);
        var trade = new Trade(
            tradeId,
            AccountId,
            InstrumentId,
            "buy",
            2,
            149.99M,
            opened,
            opened,
            true,
            true,
            "Instant Buy done."
        );
        // Act
        var json = TradeEvent.Executed(trade).ToJson();
        // Assert
        Assert.Equal(
            """
            {"schemaVersion":1,"tradeId":"d0000000-0000-4000-8000-000000000009","accountId":"b2e7414c-4475-44c6-a509-2b65d2ac8619","instrumentId":"c0000000-0000-4000-8000-000000000001","direction":"buy","quantity":2,"price":149.99,"succeeded":true,"failureReason":null,"timestamp":"2026-12-15T16:57:01+00:00"}
            """,
            json
        );
    }

    [Fact]
    public void Failed_WithLocalTimestamp_ShouldConvertToUtc()
    {
        // Arrange
        var local = new DateTimeOffset(2026, 12, 15, 11, 0, 0, TimeSpan.FromHours(-5));
        // Act
        var tradeEvent = TradeEvent.Failed(AccountId, InstrumentId, "sell", 1, 10, "NotEnoughAssetsException", local);
        // Assert
        Assert.Equal(new DateTimeOffset(2026, 12, 15, 16, 0, 0, TimeSpan.Zero), tradeEvent.Timestamp);
    }

    [Fact]
    public void Key_ShouldBeAccountId()
    {
        // Arrange
        var tradeEvent = TradeEvent.Failed(AccountId, InstrumentId, "buy", 1, 10, "x", DateTimeOffset.UtcNow);
        // Act & Assert
        Assert.Equal(AccountId.ToString(), tradeEvent.Key);
    }

    [Theory]
    [InlineData(null)]
    [InlineData("")]
    [InlineData("  ")]
    public void Publisher_WithoutBootstrapServers_ShouldBeDisabledAndIgnoreEvents(string? bootstrap)
    {
        // Arrange
        var configuration = new ConfigurationBuilder()
            .AddInMemoryCollection(
                new Dictionary<string, string?> { [Constants.KafkaBootstrapServers] = bootstrap }
            )
            .Build();
        using var publisher = new KafkaTradeEventPublisher(
            configuration,
            new Mock<ILogger<KafkaTradeEventPublisher>>().Object
        );
        // Act
        publisher.Publish(
            TradeEvent.Failed(AccountId, InstrumentId, "buy", 1, 10, "x", DateTimeOffset.UtcNow)
        );
        // Assert
        Assert.False(publisher.Enabled);
    }
}
