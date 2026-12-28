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

    [Theory]
    [InlineData("0", 0)]
    [InlineData("0.5", 0.5)]
    [InlineData("20", 20)]
    [InlineData("900000", 900_000)]
    public void Publisher_WithValidLinger_ShouldUseIt(string value, double expected)
    {
        // Arrange & Act
        using var publisher = PublisherWithLinger(value, new Mock<ILogger<KafkaTradeEventPublisher>>());
        // Assert
        Assert.Equal(expected, publisher.LingerMs);
    }

    [Theory]
    [InlineData(null)]
    [InlineData("")]
    [InlineData("-1")]
    [InlineData("900001")]
    [InlineData("NaN")]
    [InlineData("fast")]
    public void Publisher_WithMissingOrInvalidLinger_ShouldUseDefault(string? value)
    {
        // Arrange & Act
        using var publisher = PublisherWithLinger(value, new Mock<ILogger<KafkaTradeEventPublisher>>());
        // Assert
        Assert.Equal(KafkaTradeEventPublisher.DefaultLingerMs, publisher.LingerMs);
    }

    [Fact]
    public void Publisher_WithInvalidLinger_ShouldLogWarning()
    {
        // Arrange
        var logger = new Mock<ILogger<KafkaTradeEventPublisher>>();
        // Act
        using var publisher = PublisherWithLinger("fast", logger);
        // Assert
        Assert.Contains(logger.Invocations, i => i.Arguments.Contains(LogLevel.Warning));
    }

    private static KafkaTradeEventPublisher PublisherWithLinger(
        string? lingerMs,
        Mock<ILogger<KafkaTradeEventPublisher>> logger
    ) =>
        new(
            new ConfigurationBuilder()
                .AddInMemoryCollection(
                    new Dictionary<string, string?> { [Constants.KafkaLingerMs] = lingerMs }
                )
                .Build(),
            logger.Object
        );
}
