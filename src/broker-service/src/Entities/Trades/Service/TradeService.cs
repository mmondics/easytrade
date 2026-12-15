using EasyTrade.BrokerService.Entities.Balances;
using EasyTrade.BrokerService.Entities.Balances.Repository;
using EasyTrade.BrokerService.Entities.Instruments.Repository;
using EasyTrade.BrokerService.Entities.Prices.ServiceConnector;
using EasyTrade.BrokerService.Entities.Products;
using EasyTrade.BrokerService.Entities.Products.Repository;
using EasyTrade.BrokerService.Entities.Trades.Events;
using EasyTrade.BrokerService.Entities.Trades.FraudDetection;
using EasyTrade.BrokerService.Entities.Trades.Repository;
using EasyTrade.BrokerService.ExceptionHandling.Exceptions;
using EasyTrade.BrokerService.Helpers;

namespace EasyTrade.BrokerService.Entities.Trades.Service;

public class TradeService(
    IBalanceRepository balanceRepository,
    IInstrumentRepository instrumentRepository,
    IPriceServiceConnector priceService,
    IProductRepository productRepository,
    ITradeRepository tradeRepository,
    IFraudDetectionClient fraudDetectionClient,
    ITradeEventPublisher tradeEventPublisher,
    ILogger<TradeService> logger
)
    : TradeServiceBase(
        balanceRepository,
        instrumentRepository,
        priceService,
        productRepository,
        tradeRepository,
        logger
    ),
        ITradeService
{
    private readonly IFraudDetectionClient _fraudDetectionClient = fraudDetectionClient;
    private readonly ITradeEventPublisher _tradeEventPublisher = tradeEventPublisher;

    public async Task<IEnumerable<Trade>> GetTradesOfAccount(
        Guid accountId,
        int count,
        int page,
        bool onlyOpen = false,
        bool onlyLong = false
    )
    {
        _logger.LogInformation(
            "Getting trades with account ID [{accountId}], count [{count}], page [{page}], open [{open}], long [{long}]",
            accountId,
            count,
            page,
            onlyOpen,
            onlyLong
        );

        var trades = await _tradeRepository.GetAccountTradesAsync(accountId, onlyOpen, onlyLong);
        return [.. trades
            .OrderByDescending(x => x.TimestampClose)
            .ThenByDescending(x => x.Id)
            .Skip(count * page)
            .Take(count)];
    }

    public Task<Trade> BuyAssets(Guid accountId, Guid instrumentId, decimal amount) =>
        ProcessQuickTrade(accountId, instrumentId, amount, "buy", ExecuteQuickBuy);

    public Task<Trade> SellAssets(Guid accountId, Guid instrumentId, decimal amount) =>
        ProcessQuickTrade(accountId, instrumentId, amount, "sell", ExecuteQuickSell);

    private async Task<Trade> ProcessQuickTrade(
        Guid accountId,
        Guid instrumentId,
        decimal amount,
        string action,
        Func<Guid, Guid, decimal, QuickTradeContext, Task<Trade>> execute
    )
    {
        _logger.LogInformation(
            "Quick {action} with account ID [{accountId}], instrument ID [{instrumentId}], amount [{amount}]",
            action,
            accountId,
            instrumentId,
            amount
        );
        ValidateInput(amount);
        var ctx = await FetchQuickTradeContext(accountId, instrumentId);

        // Fraud detection, direct mode: score the trade with Triton before placing it
        // (ENABLE_FRAUD_DETECTION). Logged only; never blocks or fails the trade.
        await ScoreForFraud(accountId, instrumentId, amount, action, ctx);

        // Fraud detection, Kafka mode: publish every attempt that got as far as a price, successful or not, to the trade
        // events topic (fraud-detection-service scores them). Publishing never blocks or
        // fails the trade.
        Trade trade;
        try
        {
            trade = await execute(accountId, instrumentId, amount, ctx);
        }
        catch (Exception ex) when (ex is not OperationCanceledException)
        {
            _tradeEventPublisher.Publish(
                TradeEvent.Failed(
                    accountId,
                    instrumentId,
                    action,
                    amount,
                    ctx.OpenPrice,
                    ex.GetType().Name,
                    DateTimeOffset.UtcNow
                )
            );
            throw;
        }

        _tradeEventPublisher.Publish(TradeEvent.Executed(trade));
        return trade;
    }

    // Scores the trade with the fraud detection model before it is placed. The score is
    // logged only; it never blocks or fails a trade.
    private async Task ScoreForFraud(
        Guid accountId,
        Guid instrumentId,
        decimal amount,
        string action,
        QuickTradeContext ctx
    )
    {
        var isBuy = action == "buy";
        var features = FraudFeatures.ForQuickTrade(
            accountId,
            instrumentId,
            amount,
            ctx.OpenPrice,
            isBuy,
            DateTimeOffset.UtcNow
        );
        var score = await _fraudDetectionClient.ScoreTradeAsync(features);
        if (score is not null)
        {
            _logger.LogInformation(
                "🧠 Fraud score for {operation}: {score}",
                isBuy ? "BuyAssets" : "SellAssets",
                score
            );
        }
    }

    private async Task<Trade> ExecuteQuickBuy(
        Guid accountId,
        Guid instrumentId,
        decimal amount,
        QuickTradeContext ctx
    )
    {
        var cost = amount * ctx.OpenPrice;
        if (cost + ctx.Product.Ppt > ctx.Balance.Value)
            throw new NotEnoughMoneyException(
                $"Not enough money to buy this asset (missing {cost + ctx.Product.Ppt - ctx.Balance.Value})"
            );

        var trade = await _tradeRepository.CreateTradeAsync(
            Trade.QuickTrade(accountId, instrumentId, ActionType.Buy, ctx.OpenPrice, amount)
        );
        await UpdateBalance(ctx.Balance, cost, ctx.Product.Ppt, ActionType.Buy);
        await UpdateOwnedInstrument(accountId, instrumentId, amount);
        return trade;
    }

    private async Task<Trade> ExecuteQuickSell(
        Guid accountId,
        Guid instrumentId,
        decimal amount,
        QuickTradeContext ctx
    )
    {
        var ownedInstrument = await GetOwnedInstrumentOrThrow(accountId, instrumentId);

        if (ownedInstrument.Quantity < amount)
            throw new NotEnoughAssetsException();

        var income = ctx.OpenPrice * amount;
        var trade = await _tradeRepository.CreateTradeAsync(
            Trade.QuickTrade(accountId, instrumentId, ActionType.Sell, ctx.OpenPrice, amount)
        );
        await UpdateBalance(ctx.Balance, income, ctx.Product.Ppt, ActionType.Sell);
        await UpdateOwnedInstrument(ownedInstrument, -amount);
        return trade;
    }

    private async Task<QuickTradeContext> FetchQuickTradeContext(Guid accountId, Guid instrumentId)
    {
        var balance = await GetBalanceOrThrow(accountId);
        var instrument = await GetInstrumentOrThrow(instrumentId);
        var openPrice = (await GetLastPriceOrThrow(instrumentId)).Open;
        var product = await GetProductOrThrow(instrument.ProductId);
        return new(balance, openPrice, product);
    }

    private static bool ValidateInput(decimal amount)
    {
        if (amount < 0)
        {
            throw new NegativeAmountException();
        }
        return true;
    }

    private record QuickTradeContext(Balance Balance, decimal OpenPrice, Product Product);
}
