using System.Net.Http.Json;
using System.Text.Json;
using EasyTrade.BrokerService.Helpers;

namespace EasyTrade.BrokerService.Entities.Trades.FraudDetection;

/// <summary>
/// Calls the fraud detection model on an NVIDIA Triton Inference Server (KServe v2 REST API).
///
/// Settings (environment variables):
///   ENABLE_FRAUD_DETECTION  "true" to score trades. Anything else turns scoring off.
///   TRITON_FRAUD_URL        Inference URL, e.g.
///                           http://svc-triton-accelerated:8000/v2/models/fraud_ensemble/infer
///   FRAUD_PREPROCESSING     "triton" (default): send raw features to the fraud_ensemble,
///                           which scales them on the server. "broker": scale them here and
///                           send them to the fraud_model directly.
/// </summary>
public class FraudDetectionClient(
    IConfiguration configuration,
    IHttpClientFactory httpClientFactory,
    ILogger<FraudDetectionClient> logger
) : IFraudDetectionClient
{
    public const string HttpClientName = "fraud-detection";
    private static readonly TimeSpan RequestTimeout = TimeSpan.FromSeconds(2);

    private readonly IConfiguration _configuration = configuration;
    private readonly IHttpClientFactory _httpClientFactory = httpClientFactory;
    private readonly ILogger _logger = logger;

    private bool Enabled =>
        string.Equals(
            _configuration[Constants.EnableFraudDetection],
            "true",
            StringComparison.OrdinalIgnoreCase
        );

    private bool PreprocessInBroker =>
        string.Equals(
            _configuration[Constants.FraudPreprocessing],
            "broker",
            StringComparison.OrdinalIgnoreCase
        );

    public async Task<float?> ScoreTradeAsync(FraudFeatures features)
    {
        if (!Enabled)
        {
            return null;
        }

        var url = _configuration[Constants.TritonFraudUrl];
        if (string.IsNullOrWhiteSpace(url))
        {
            _logger.LogWarning(
                "Fraud detection is enabled but {setting} is not set; skipping scoring",
                Constants.TritonFraudUrl
            );
            return null;
        }

        var payload = BuildPayload(features, PreprocessInBroker);
        _logger.LogInformation(
            "Sending payload to Triton at {url}: {payload}",
            url,
            JsonSerializer.Serialize(payload)
        );

        try
        {
            var client = _httpClientFactory.CreateClient(HttpClientName);
            client.Timeout = RequestTimeout;
            using var response = await client.PostAsJsonAsync(url, payload);
            response.EnsureSuccessStatusCode();

            var result = await response.Content.ReadFromJsonAsync<JsonElement>();
            return result.GetProperty("outputs")[0].GetProperty("data")[0].GetSingle();
        }
        catch (Exception ex)
            when (ex is HttpRequestException
                or TaskCanceledException
                or JsonException
                or KeyNotFoundException
                or InvalidOperationException
                or IndexOutOfRangeException
                or FormatException
            )
        {
            _logger.LogWarning(
                ex,
                "Fraud scoring failed, continuing without a score: {message}",
                ex.Message
            );
            return null;
        }
    }

    /// <summary>
    /// Builds a KServe v2 inference request. The fraud_ensemble takes the raw features as
    /// "raw_input"; the fraud_model takes already-scaled features as "input".
    /// </summary>
    public static object BuildPayload(FraudFeatures features, bool preprocessInBroker) =>
        new
        {
            inputs = new[]
            {
                new
                {
                    name = preprocessInBroker ? "input" : "raw_input",
                    shape = new[] { 1, 9 },
                    datatype = "FP32",
                    data = preprocessInBroker
                        ? FraudPreprocessor.Transform(features)
                        : features.ToArray(),
                },
            },
        };
}
