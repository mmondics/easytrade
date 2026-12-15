using System.Net;
using System.Text;
using System.Text.Json;
using EasyTrade.BrokerService.Entities.Trades.FraudDetection;
using EasyTrade.BrokerService.Helpers;
using Microsoft.Extensions.Configuration;
using Microsoft.Extensions.Logging;

namespace EasyTrade.BrokerService.Test.UnitTests;

public class FraudDetectionTests
{
    private const string TritonUrl = "http://triton:8000/v2/models/fraud_ensemble/infer";

    [Fact]
    public void MapId_SameGuid_ShouldReturnSameValue()
    {
        var id = Guid.NewGuid();

        Assert.Equal(FraudFeatures.MapId(id), FraudFeatures.MapId(id));
    }

    [Fact]
    public void MapId_AnyGuid_ShouldStayWithinTrainedIdRange()
    {
        var mapped = Enumerable.Range(0, 1000).Select(_ => FraudFeatures.MapId(Guid.NewGuid()));

        Assert.All(mapped, value => Assert.InRange(value, 1f, 9f));
    }

    [Fact]
    public void ForQuickTrade_WithBuy_ShouldSetFeaturesInTrainingOrder()
    {
        var accountId = Guid.NewGuid();
        var instrumentId = Guid.NewGuid();
        // Wednesday 15:30 UTC
        var timestamp = new DateTimeOffset(2026, 12, 16, 15, 30, 0, TimeSpan.Zero);

        var features = FraudFeatures.ForQuickTrade(
            accountId,
            instrumentId,
            quantity: 4,
            price: 25.5M,
            isBuy: true,
            timestamp
        );

        float[] expected =
        [
            FraudFeatures.MapId(accountId), FraudFeatures.MapId(instrumentId),
            1f, 4f, 25.5f, 102f, 15f, 3f, 1f,
        ];
        Assert.Equal(expected, features.ToArray());
    }

    [Fact]
    public void Transform_WithTrainingMeans_ShouldReturnZeros()
    {
        var means = new FraudFeatures(
            5.0575f, 5.0436f, 0.9005f, 20.144885f, 251.337038f,
            5059.21595584f, 11.5631f, 2.9841f, 0.5069f
        );

        var scaled = FraudPreprocessor.Transform(means);

        Assert.All(scaled, value => Assert.Equal(0f, value, 0.0001f));
    }

    [Fact]
    public void BuildPayload_WithTritonPreprocessing_ShouldSendRawFeatures()
    {
        var features = SampleFeatures();

        var input = PayloadInput(FraudDetectionClient.BuildPayload(features, false));

        Assert.Equal("raw_input", input.GetProperty("name").GetString());
        Assert.Equal(features.ToArray(), ReadData(input));
    }

    [Fact]
    public void BuildPayload_WithBrokerPreprocessing_ShouldSendScaledFeatures()
    {
        var features = SampleFeatures();

        var input = PayloadInput(FraudDetectionClient.BuildPayload(features, true));

        Assert.Equal("input", input.GetProperty("name").GetString());
        Assert.Equal(FraudPreprocessor.Transform(features), ReadData(input));
    }

    [Fact]
    public async Task ScoreTradeAsync_WhenDisabled_ShouldNotCallServer()
    {
        var handler = new StubHandler(HttpStatusCode.OK, ScoreResponse(0.5f));
        var client = BuildClient(handler, enabled: "false");

        var score = await client.ScoreTradeAsync(SampleFeatures());

        Assert.Null(score);
        Assert.Equal(0, handler.Calls);
    }

    [Fact]
    public async Task ScoreTradeAsync_WhenServerResponds_ShouldReturnScore()
    {
        var handler = new StubHandler(HttpStatusCode.OK, ScoreResponse(0.7734375f));
        var client = BuildClient(handler, enabled: "true");

        var score = await client.ScoreTradeAsync(SampleFeatures());

        Assert.Equal(0.7734375f, score);
    }

    [Fact]
    public async Task ScoreTradeAsync_WhenServerFails_ShouldReturnNull()
    {
        var handler = new StubHandler(HttpStatusCode.ServiceUnavailable, "unavailable");
        var client = BuildClient(handler, enabled: "true");

        var score = await client.ScoreTradeAsync(SampleFeatures());

        Assert.Null(score);
    }

    [Fact]
    public async Task ScoreTradeAsync_WhenUrlMissing_ShouldReturnNull()
    {
        var handler = new StubHandler(HttpStatusCode.OK, ScoreResponse(0.5f));
        var client = BuildClient(handler, enabled: "true", url: null);

        var score = await client.ScoreTradeAsync(SampleFeatures());

        Assert.Null(score);
        Assert.Equal(0, handler.Calls);
    }

    private static FraudFeatures SampleFeatures() =>
        new(6f, 1f, 1f, 1f, 159.33f, 159.33f, 3f, 3f, 1f);

    private static string ScoreResponse(float score) =>
        $$"""{"model_name":"fraud_ensemble","outputs":[{"name":"output","datatype":"FP32","shape":[1,1],"data":[{{score}}]}]}""";

    private static JsonElement PayloadInput(object payload) =>
        JsonSerializer.SerializeToElement(payload).GetProperty("inputs")[0];

    private static float[] ReadData(JsonElement input) =>
        [.. input.GetProperty("data").EnumerateArray().Select(e => e.GetSingle())];

    private static FraudDetectionClient BuildClient(
        StubHandler handler,
        string enabled,
        string? url = TritonUrl
    )
    {
        var settings = new Dictionary<string, string?>
        {
            [Constants.EnableFraudDetection] = enabled,
            [Constants.TritonFraudUrl] = url,
        };
        var configuration = new ConfigurationBuilder().AddInMemoryCollection(settings).Build();
        var factory = new Mock<IHttpClientFactory>();
        factory
            .Setup(f => f.CreateClient(FraudDetectionClient.HttpClientName))
            .Returns(() => new HttpClient(handler, disposeHandler: false));
        var logger = new Mock<ILogger<FraudDetectionClient>>().Object;
        return new FraudDetectionClient(configuration, factory.Object, logger);
    }

    private sealed class StubHandler(HttpStatusCode status, string body) : HttpMessageHandler
    {
        public int Calls { get; private set; }

        protected override Task<HttpResponseMessage> SendAsync(
            HttpRequestMessage request,
            CancellationToken cancellationToken
        )
        {
            Calls++;
            return Task.FromResult(
                new HttpResponseMessage(status)
                {
                    Content = new StringContent(body, Encoding.UTF8, "application/json"),
                }
            );
        }
    }
}
